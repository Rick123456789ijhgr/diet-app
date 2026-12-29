"""份量統計校正（模組四 Phase 4）：依歷史使用者修正紀錄校正 VLM 的系統性份量偏差。

遵守規則 5（不訓練、不微調神經網路）：只使用穩健統計（中位數比例＋向 1.0 收縮平滑＋
安全上下界夾緊），並依 ``item → category → global → none`` 階層查詢。
"""

from __future__ import annotations

from collections.abc import Sequence
from dataclasses import dataclass
from decimal import ROUND_HALF_UP, Decimal
from typing import Literal, Protocol, runtime_checkable
from uuid import UUID

from dietai.domain.food import ItemKind
from dietai.recognition.config import CalibrationConfig

CalibrationLevel = Literal["item", "category", "global", "none"]
_ONE = Decimal("1")
_TENTH = Decimal("0.1")


@dataclass(frozen=True)
class PortionObservation:
    """一筆歷史份量修正觀測值（VLM 估計克數 vs 使用者確認克數）。"""

    predicted_grams: Decimal
    actual_grams: Decimal
    item_key: tuple[ItemKind, UUID] | None = None
    category: str | None = None

    def __post_init__(self) -> None:
        if not self.predicted_grams.is_finite() or self.predicted_grams <= 0:
            raise ValueError(f"predicted_grams 必須為正有限數值，收到 {self.predicted_grams}")
        if not self.actual_grams.is_finite() or self.actual_grams <= 0:
            raise ValueError(f"actual_grams 必須為正有限數值，收到 {self.actual_grams}")


@runtime_checkable
class PortionObservationStore(Protocol):
    """歷史份量修正觀測值的唯讀查詢介面（例如 PostgreSQL ``ai_portion_observations_v1``）。"""

    def observations(self) -> Sequence[PortionObservation]:
        """回傳歷史份量修正觀測值序列。"""
        ...


@dataclass(frozen=True)
class CalibrationFactor:
    """單次查詢得到的校正倍率與其統計依據。"""

    factor: Decimal
    level: CalibrationLevel
    sample_count: int


_IDENTITY = CalibrationFactor(factor=_ONE, level="none", sample_count=0)


class PortionCalibrator:
    """階層式份量比例校正器。

    校正倍率公式（對每一層符合最小樣本數門檻的資料）：
    1. 計算每筆觀測值的比例 ``r_i = actual_grams / predicted_grams``。
    2. 取所有 ``r_i`` 的中位數 ``m``（抗偶發誤填的離群值）。
    3. 向 1.0 收縮：``shrunk = (n * m + k * 1.0) / (n + k)``。
    4. 夾緊於 ``[min_factor, max_factor]``。
    """

    def __init__(
        self,
        *,
        item_factors: dict[tuple[ItemKind, UUID], CalibrationFactor] | None = None,
        category_factors: dict[str, CalibrationFactor] | None = None,
        global_factor: CalibrationFactor | None = None,
    ) -> None:
        self._item_factors = dict(item_factors) if item_factors is not None else {}
        self._category_factors = dict(category_factors) if category_factors is not None else {}
        self._global_factor = global_factor

    @classmethod
    def fit(
        cls,
        observations: Sequence[PortionObservation],
        cfg: CalibrationConfig = CalibrationConfig(),
    ) -> PortionCalibrator:
        """從歷史修正紀錄擬合各層校正倍率。"""
        by_item: dict[tuple[ItemKind, UUID], list[Decimal]] = {}
        by_category: dict[str, list[Decimal]] = {}
        all_ratios: list[Decimal] = []

        for obs in observations:
            ratio = obs.actual_grams / obs.predicted_grams
            all_ratios.append(ratio)
            if obs.item_key is not None:
                by_item.setdefault(obs.item_key, []).append(ratio)
            if obs.category:
                by_category.setdefault(obs.category, []).append(ratio)

        item_factors = {
            k: _fit_group(ratios, "item", cfg)
            for k, ratios in by_item.items()
            if len(ratios) >= cfg.min_samples_item
        }
        category_factors = {
            cat: _fit_group(ratios, "category", cfg)
            for cat, ratios in by_category.items()
            if len(ratios) >= cfg.min_samples_category
        }
        global_factor = (
            _fit_group(all_ratios, "global", cfg)
            if len(all_ratios) >= cfg.min_samples_global
            else None
        )
        return cls(
            item_factors=item_factors,
            category_factors=category_factors,
            global_factor=global_factor,
        )

    def factor_for(
        self,
        *,
        item_key: tuple[ItemKind, UUID] | None = None,
        category: str | None = None,
    ) -> CalibrationFactor:
        """依 ``item → category → global → none`` 順序取得校正倍率。"""
        if item_key is not None and item_key in self._item_factors:
            return self._item_factors[item_key]
        if category and category in self._category_factors:
            return self._category_factors[category]
        if self._global_factor is not None:
            return self._global_factor
        return _IDENTITY

    def calibrate(
        self,
        grams: Decimal | None,
        *,
        item_key: tuple[ItemKind, UUID] | None = None,
        category: str | None = None,
    ) -> tuple[Decimal | None, CalibrationFactor]:
        """對估計克數套用校正倍率並四捨五入至 0.1 公克；克數為 ``None`` 時原樣回傳。"""
        cf = self.factor_for(item_key=item_key, category=category)
        if grams is None:
            return None, cf
        if cf.level == "none":
            return grams, cf
        adjusted = (grams * cf.factor).quantize(_TENTH, rounding=ROUND_HALF_UP)
        return max(_TENTH, adjusted), cf


def _fit_group(
    ratios: Sequence[Decimal], level: CalibrationLevel, cfg: CalibrationConfig
) -> CalibrationFactor:
    ordered = sorted(ratios)
    n = len(ordered)
    mid = n // 2
    median = ordered[mid] if n % 2 == 1 else (ordered[mid - 1] + ordered[mid]) / Decimal("2")

    k = Decimal(str(cfg.shrinkage_k))
    n_dec = Decimal(n)
    shrunk = (n_dec * median + k * _ONE) / (n_dec + k) if (n_dec + k) > 0 else median

    lo = Decimal(str(cfg.min_factor))
    hi = Decimal(str(cfg.max_factor))
    clamped = min(hi, max(lo, shrunk)).quantize(Decimal("0.0001"), rounding=ROUND_HALF_UP)
    return CalibrationFactor(factor=clamped, level=level, sample_count=n)
