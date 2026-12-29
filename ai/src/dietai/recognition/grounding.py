"""數值替換與資料庫營養素計算（模組四 Phase 4）。

不可違反的規則 1（數字由程式決定）：
- 營養素與熱量一律依模組三資料庫 ``FoodItem.per_100`` 與克數由確定性 ``Decimal`` 算式產生，
  絕不採用 LLM 輸出的營養數值。
- 資料庫中的 ``None`` 代表缺值、**不是 0**，計算結果亦維持 ``None`` 並發出
  ``MISSING_NUTRIENTS`` 警告。
"""

from __future__ import annotations

from collections.abc import Sequence
from dataclasses import dataclass
from decimal import ROUND_HALF_UP, Decimal
from typing import Literal

from dietai.domain.food import NUTRIENT_FIELDS, FoodItem, Per100Nutrients
from dietai.domain.recognition import RecognitionWarning, VlmDetectedItem
from dietai.recognition.calibration import CalibrationFactor, PortionCalibrator
from dietai.recognition.config import RagConfig
from dietai.recognition.consistency import ConsistentItem
from dietai.recognition.rag import FoodCandidate, FoodRetriever, MatchReason, match_detected_item

_HUNDRED = Decimal("100")
_CENTI = Decimal("0.01")
_TENTH = Decimal("0.1")
_NO_CALIBRATION = CalibrationFactor(factor=Decimal("1"), level="none", sample_count=0)


@dataclass(frozen=True)
class ComputedNutrients:
    """依資料庫每 100 含量與實際克數換算出的八項營養素（單位：熱量 kcal、鈉 mg、其餘 g）。"""

    energy_kcal: Decimal | None = None
    protein_g: Decimal | None = None
    fat_g: Decimal | None = None
    saturated_fat_g: Decimal | None = None
    trans_fat_g: Decimal | None = None
    carbohydrate_g: Decimal | None = None
    sugar_g: Decimal | None = None
    sodium_mg: Decimal | None = None

    @property
    def missing_fields(self) -> tuple[str, ...]:
        """缺值（為 ``None``）的欄位名稱，依 ``NUTRIENT_FIELDS`` 順序。"""
        return tuple(f for f in NUTRIENT_FIELDS if getattr(self, f) is None)


@dataclass(frozen=True)
class GroundedFoodItem:
    """完成資料庫對齊、份量統計校正與確定性數值替換後的單一食物結果。"""

    detected_name: str
    matched_item: FoodItem | None
    match_reason: MatchReason | None
    match_score: float | None
    raw_estimated_grams: Decimal | None
    calibrated_grams: Decimal | None
    calibration: CalibrationFactor
    nutrients: ComputedNutrients | None
    agreement_ratio: float
    combined_confidence: float
    warnings: tuple[RecognitionWarning, ...]
    notes: str | None = None

    @property
    def unit(self) -> Literal["g", "ml"]:
        """對齊品項的基準單位（``g`` 或 ``ml``）；未對齊時預設為 ``g``。"""
        return self.matched_item.unit if self.matched_item is not None else "g"


def edible_grams_from_gross(gross_grams: Decimal, refuse_rate: Decimal | None) -> Decimal:
    """純函式：依食藥署廢棄率（0–100%）將含皮／含骨毛重換算成可食重量（0.1g 進位）。

    ``refuse_rate`` 為 ``None`` 或 0 時原樣回傳；大於等於 100 或小於 0 時丟出 ``ValueError``。
    """
    if not gross_grams.is_finite() or gross_grams <= 0:
        raise ValueError(f"gross_grams 必須為正有限數值，收到 {gross_grams}")
    if refuse_rate is None or refuse_rate == 0:
        return gross_grams
    if not refuse_rate.is_finite() or refuse_rate < 0 or refuse_rate >= _HUNDRED:
        raise ValueError(f"refuse_rate 必須介於 [0, 100)，收到 {refuse_rate}")
    edible = (gross_grams * (_HUNDRED - refuse_rate) / _HUNDRED).quantize(
        _TENTH, rounding=ROUND_HALF_UP
    )
    return max(_TENTH, edible)


def compute_nutrients_from_per_100(per_100: Per100Nutrients, grams: Decimal) -> ComputedNutrients:
    """純函式：以 ``Decimal`` 依 ``per_100 * grams / 100`` 計算八項營養素。

    ``grams`` 不可為負數；為 ``None`` 的欄位維持 ``None``（不補 0）。
    """
    if grams < 0:
        raise ValueError(f"grams 不可為負數，收到 {grams}")

    def _scale(val: Decimal | None) -> Decimal | None:
        if val is None:
            return None
        return (val * grams / _HUNDRED).quantize(_CENTI, rounding=ROUND_HALF_UP)

    return ComputedNutrients(
        energy_kcal=_scale(per_100.energy_kcal),
        protein_g=_scale(per_100.protein_g),
        fat_g=_scale(per_100.fat_g),
        saturated_fat_g=_scale(per_100.saturated_fat_g),
        trans_fat_g=_scale(per_100.trans_fat_g),
        carbohydrate_g=_scale(per_100.carbohydrate_g),
        sugar_g=_scale(per_100.sugar_g),
        sodium_mg=_scale(per_100.sodium_mg),
    )


def ground_item(
    item: ConsistentItem,
    candidates: Sequence[FoodCandidate],
    retriever: FoodRetriever,
    *,
    calibrator: PortionCalibrator | None = None,
    rag_cfg: RagConfig = RagConfig(),
) -> GroundedFoodItem:
    """對單一自我一致性項目執行「資料庫對齊 → 份量統計校正 → 數值替換」。"""
    probe = VlmDetectedItem(
        name=item.name,
        estimated_grams=item.estimated_grams,
        confidence=item.mean_confidence,
        matched_candidate_index=item.matched_candidate_index,
        notes=item.notes,
    )
    matched = match_detected_item(probe, candidates, retriever, rag_cfg)

    warnings: list[RecognitionWarning] = list(item.warnings)
    matched_item = matched.item if matched is not None else None
    if matched_item is None:
        _append_unique(warnings, RecognitionWarning.UNMATCHED_FOOD)

    if calibrator is not None:
        item_key = (matched_item.kind, matched_item.id) if matched_item is not None else None
        category = matched_item.category if matched_item is not None else None
        calibrated_grams, cal_factor = calibrator.calibrate(
            item.estimated_grams, item_key=item_key, category=category
        )
    else:
        calibrated_grams, cal_factor = item.estimated_grams, _NO_CALIBRATION

    nutrients: ComputedNutrients | None = None
    if matched_item is not None:
        if matched_item.per_100_source is None:
            _append_unique(warnings, RecognitionWarning.MISSING_NUTRIENTS)
        elif calibrated_grams is not None:
            nutrients = compute_nutrients_from_per_100(matched_item.per_100, calibrated_grams)
            if nutrients.missing_fields:
                _append_unique(warnings, RecognitionWarning.MISSING_NUTRIENTS)

    return GroundedFoodItem(
        detected_name=item.name,
        matched_item=matched_item,
        match_reason=matched.match_reason if matched is not None else None,
        match_score=matched.score if matched is not None else None,
        raw_estimated_grams=item.estimated_grams,
        calibrated_grams=calibrated_grams,
        calibration=cal_factor,
        nutrients=nutrients,
        agreement_ratio=item.agreement_ratio,
        combined_confidence=item.combined_confidence,
        warnings=tuple(warnings),
        notes=item.notes,
    )


def _append_unique(warnings: list[RecognitionWarning], warning: RecognitionWarning) -> None:
    if warning not in warnings:
        warnings.append(warning)
