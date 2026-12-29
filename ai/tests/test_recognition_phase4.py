"""模組四 Phase 4 單元測試：數值替換、統計份量校正與端到端辨識管線。"""

from __future__ import annotations

from decimal import Decimal
from uuid import UUID

import pytest

from dietai.adapters.db.memory import InMemoryCatalog
from dietai.adapters.llm import FakeVlmClient
from dietai.domain.food import Per100Nutrients
from dietai.domain.recognition import RecognitionWarning, VlmDetectedItem, VlmResponse
from dietai.recognition import (
    CalibrationConfig,
    CatalogRetriever,
    ConsistencyConfig,
    PortionCalibrator,
    PortionObservation,
    RecognitionConfig,
    compute_nutrients_from_per_100,
    recognize_food,
)

RICE_ID = UUID("00000000-0000-4000-9000-000000000001")
BROWN_RICE_ID = UUID("00000000-0000-4000-9000-000000000002")
NO_LABEL_PRODUCT_ID = UUID("00000000-0000-4000-8000-000000000007")


# ---------------------------------------------------------------- 數值替換


def test_compute_nutrients_from_per_100_preserves_none_and_uses_decimal() -> None:
    """None 表示缺值而非 0；所有計算使用 Decimal 四捨五入到小數點後 2 位。"""
    per_100 = Per100Nutrients(
        energy_kcal=Decimal("176"),
        protein_g=Decimal("3.8"),
        fat_g=Decimal("1.2"),
        saturated_fat_g=Decimal("0.3"),
        trans_fat_g=None,  # 缺值
        carbohydrate_g=Decimal("37.2"),
        sugar_g=Decimal("0.4"),
        sodium_mg=Decimal("3"),
    )
    computed = compute_nutrients_from_per_100(per_100, Decimal("150"))
    assert computed.energy_kcal == Decimal("264.00")
    assert computed.protein_g == Decimal("5.70")
    assert computed.fat_g == Decimal("1.80")
    assert computed.trans_fat_g is None
    assert computed.missing_fields == ("trans_fat_g",)

    with pytest.raises(ValueError):
        compute_nutrients_from_per_100(per_100, Decimal("-1"))


# ---------------------------------------------------------------- 份量統計校正


def test_portion_calibrator_hierarchy_shrinkage_and_clamping() -> None:
    """驗證 item → category → global → none 階層回退、中位數抗離群、收縮平滑與上下界夾緊。"""
    obs = [
        # 白飯（item 層，3 筆，實際皆約為估計的 1.2 倍；加一筆離群 5.0 應被中位數擋下）
        PortionObservation(
            predicted_grams=Decimal("100"),
            actual_grams=Decimal("120"),
            item_key=("food", RICE_ID),
            category="穀物類",
        ),
        PortionObservation(
            predicted_grams=Decimal("200"),
            actual_grams=Decimal("240"),
            item_key=("food", RICE_ID),
            category="穀物類",
        ),
        PortionObservation(
            predicted_grams=Decimal("100"),
            actual_grams=Decimal("500"),
            item_key=("food", RICE_ID),
            category="穀物類",
        ),
        # 同分類其他食物（補到 category 層共 5 筆，比例偏低約 0.8）
        PortionObservation(
            predicted_grams=Decimal("100"),
            actual_grams=Decimal("80"),
            item_key=("food", BROWN_RICE_ID),
            category="穀物類",
        ),
        PortionObservation(
            predicted_grams=Decimal("100"),
            actual_grams=Decimal("80"),
            item_key=("food", BROWN_RICE_ID),
            category="穀物類",
        ),
    ]
    cal = PortionCalibrator.fit(
        obs,
        CalibrationConfig(
            min_samples_item=3,
            min_samples_category=5,
            min_samples_global=5,
            shrinkage_k=2.0,
            min_factor=0.5,
            max_factor=2.0,
        ),
    )

    # 1. 白飯命中 item 層：ratios = [1.2, 1.2, 5.0] → median=1.2 → shrunk=(3*1.2+2*1)/5=1.12
    grams_rice, cf_rice = cal.calibrate(
        Decimal("200"), item_key=("food", RICE_ID), category="穀物類"
    )
    assert cf_rice.level == "item"
    assert cf_rice.factor == Decimal("1.1200")
    assert grams_rice == Decimal("224.0")

    # 2. 糙米飯只有 2 筆不足 item 門檻，回退到 category 層（5 筆）
    _, cf_brown = cal.calibrate(Decimal("200"), item_key=("food", BROWN_RICE_ID), category="穀物類")
    assert cf_brown.level == "category"

    # 3. 未知分類回退到 global 層
    _, cf_other = cal.calibrate(Decimal("200"), category="蔬菜類")
    assert cf_other.level == "global"

    # 4. 無資料校正器回傳 none 且克數原樣保留
    empty_cal = PortionCalibrator.fit(())
    grams_raw, cf_none = empty_cal.calibrate(Decimal("150"))
    assert cf_none.level == "none"
    assert grams_raw == Decimal("150")


# ---------------------------------------------------------------- 端到端管線與消融


def test_recognize_food_end_to_end_with_calibration_and_grounding() -> None:
    """完整跑過 RAG → 自我一致性 → 對齊 → 統計校正 → 確定性數值替換。"""
    catalog = InMemoryCatalog.sample()
    retriever = CatalogRetriever(catalog)

    # 模擬 3 次取樣：白飯穩定出現（180, 200, 220），幻覺「龍蝦」只出現 1 次
    responses = [
        VlmResponse(
            items=(
                VlmDetectedItem(
                    name="白飯",
                    estimated_grams=Decimal("180"),
                    confidence=0.9,
                    matched_candidate_index=0,
                ),
                VlmDetectedItem(name="龍蝦", estimated_grams=Decimal("400"), confidence=0.7),
            ),
            model="fake/v1",
            prompt_version="food-rag-v1",
        ),
        VlmResponse(
            items=(
                VlmDetectedItem(
                    name="白飯",
                    estimated_grams=Decimal("200"),
                    confidence=0.95,
                    matched_candidate_index=0,
                ),
            ),
            model="fake/v1",
            prompt_version="food-rag-v1",
        ),
        VlmResponse(
            items=(
                VlmDetectedItem(
                    name="白米飯",
                    estimated_grams=Decimal("220"),
                    confidence=0.85,
                    matched_candidate_index=0,
                ),
            ),
            model="fake/v1",
            prompt_version="food-rag-v1",
        ),
    ]
    fake = FakeVlmClient(responses=responses)

    # 擬合一個讓白飯倍率 = 1.1 的校正器（shrinkage_k=0 方便精確驗證）
    cal = PortionCalibrator.fit(
        [
            PortionObservation(
                predicted_grams=Decimal("100"),
                actual_grams=Decimal("110"),
                item_key=("food", RICE_ID),
            )
        ],
        CalibrationConfig(min_samples_item=1, shrinkage_k=0.0),
    )

    result = recognize_food(
        b"\xff\xd8\xff\xe0meal",
        fake,
        retriever,
        hint="白飯",
        calibrator=cal,
        seed=7,
        cfg=RecognitionConfig(consistency=ConsistencyConfig(num_samples=3)),
    )

    assert len(result.candidates) >= 1
    assert result.candidates[0].item.id == RICE_ID
    assert len(result.items) == 1

    rice = result.items[0]
    assert rice.matched_item is not None
    assert rice.matched_item.id == RICE_ID
    assert rice.raw_estimated_grams == Decimal("200")
    assert rice.calibrated_grams == Decimal("220.0")
    assert rice.calibration.level == "item"
    # sample_catalog.json 白飯每 100g 熱量 183 kcal → 220g = 402.60 kcal
    assert rice.nutrients is not None
    assert rice.nutrients.energy_kcal == Decimal("402.60")
    assert rice.nutrients.protein_g == Decimal("6.82")


def test_recognize_food_ablation_switches_and_missing_nutrients_warnings() -> None:
    """驗證消融開關（關閉自我一致性與校正）以及無標示產品／未對齊食物警告。"""
    catalog = InMemoryCatalog.sample()
    retriever = CatalogRetriever(catalog)

    fake = FakeVlmClient(
        items=[
            VlmDetectedItem(name="新品氣泡果汁", estimated_grams=Decimal("300"), confidence=0.9),
            VlmDetectedItem(name="火星秘製料理XYZ", estimated_grams=Decimal("100"), confidence=0.8),
        ]
    )
    cal = PortionCalibrator.fit(
        [
            PortionObservation(
                predicted_grams=Decimal("100"),
                actual_grams=Decimal("150"),
            )
        ],
        CalibrationConfig(min_samples_global=1, shrinkage_k=0.0),
    )

    result = recognize_food(
        b"\xff\xd8\xff\xe0meal",
        fake,
        retriever,
        calibrator=cal,
        cfg=RecognitionConfig(
            enable_rag=False,
            enable_self_consistency=False,
            enable_calibration=False,
            consistency=ConsistencyConfig(num_samples=5),
        ),
    )

    # enable_self_consistency=False 時即使 num_samples=5 也只呼叫 1 次
    assert len(fake.calls) == 1
    assert result.candidates == ()
    assert len(result.items) == 2

    by_name = {item.detected_name: item for item in result.items}
    # 新品氣泡果汁在 sample_catalog.json 中 per_100_source 為 null → MISSING_NUTRIENTS
    juice = by_name["新品氣泡果汁"]
    assert juice.matched_item is not None
    assert juice.matched_item.id == NO_LABEL_PRODUCT_ID
    assert juice.nutrients is None
    assert juice.calibrated_grams == Decimal("300")  # enable_calibration=False 未校正
    assert RecognitionWarning.MISSING_NUTRIENTS in juice.warnings

    # 火星秘製料理XYZ 對齊不到 → UNMATCHED_FOOD
    unknown = by_name["火星秘製料理XYZ"]
    assert unknown.matched_item is None
    assert unknown.nutrients is None
    assert RecognitionWarning.UNMATCHED_FOOD in unknown.warnings

    assert RecognitionWarning.MISSING_NUTRIENTS in result.warnings
    assert RecognitionWarning.UNMATCHED_FOOD in result.warnings


def test_two_stage_rag_without_hint_retrieves_candidates_from_coarse_pass() -> None:
    """無使用者 hint 且啟用兩階段 RAG 時，先粗辨識取得品名，再以候選清單約束主辨識。"""
    catalog = InMemoryCatalog.sample()
    retriever = CatalogRetriever(catalog)

    seen_prompts: list[tuple[str, str]] = []

    def _handler(req):
        seen_prompts.append((req.prompt_version, req.prompt))
        if req.prompt_version == "food-coarse-v1":
            return VlmResponse(
                items=(
                    VlmDetectedItem(name="白飯", estimated_grams=Decimal("200"), confidence=0.8),
                ),
                model="fake/v1",
                prompt_version=req.prompt_version,
            )
        return VlmResponse(
            items=(
                VlmDetectedItem(
                    name="白飯",
                    estimated_grams=Decimal("180"),
                    confidence=0.95,
                    matched_candidate_index=0,
                ),
            ),
            model="fake/v1",
            prompt_version=req.prompt_version,
        )

    fake = FakeVlmClient(handler=_handler)
    result = recognize_food(
        b"\xff\xd8\xff\xe0meal",
        fake,
        retriever,
        hint=None,
        seed=5,
        cfg=RecognitionConfig(
            enable_rag=True,
            enable_two_stage_rag=True,
            enable_self_consistency=True,
            consistency=ConsistencyConfig(num_samples=2),
        ),
    )

    # 1 次粗辨識 + 2 次約束取樣 = 3 次呼叫
    assert len(seen_prompts) == 3
    assert seen_prompts[0][0] == "food-coarse-v1"
    assert seen_prompts[1][0] == "food-rag-v1"
    assert "[0]" in seen_prompts[1][1]
    assert result.coarse_response is not None
    assert len(result.candidates) >= 1
    assert result.items[0].matched_item is not None
    assert result.items[0].matched_item.id == RICE_ID
    assert result.items[0].match_reason == "vlm_index"


def test_refuse_rate_edible_conversion_plate_context_and_crop_merge() -> None:
    """驗證廢棄率換算、盤緣幾何線索、ml 單位屬性與多菜裁切結果合併。"""
    from dietai.domain.food import FoodItem
    from dietai.preprocess.types import Ellipse
    from dietai.recognition import (
        FoodCandidate,
        build_rag_prompt,
        edible_grams_from_gross,
        format_plate_context,
        merge_crop_results,
    )

    assert edible_grams_from_gross(Decimal("150"), Decimal("30")) == Decimal("105.0")
    assert edible_grams_from_gross(Decimal("150"), None) == Decimal("150")
    with pytest.raises(ValueError):
        edible_grams_from_gross(Decimal("150"), Decimal("100"))

    banana = FoodItem(
        kind="food",
        id=UUID("00000000-0000-4000-9000-000000000099"),
        name="香蕉",
        unit="g",
        refuse_rate=Decimal("35"),
        per_100=Per100Nutrients(energy_kcal=Decimal("85")),
        per_100_source="fda_tw",
    )
    cand = FoodCandidate(item=banana, score=1.0, match_reason="exact_name", matched_text="香蕉")
    plate_ctx = format_plate_context([Ellipse(300.0, 300.0, 200.0, 180.0, 0.0)], (600, 800))
    assert plate_ctx is not None
    assert "圓形餐盤" in plate_ctx
    _, user_prompt = build_rag_prompt([cand], plate_context=plate_ctx)
    assert "廢棄率:35%" in user_prompt
    assert "<plate_context>" in user_prompt

    catalog = InMemoryCatalog.sample()
    retriever = CatalogRetriever(catalog)
    r1 = recognize_food(
        b"\xff\xd8\xff\xe0crop1",
        FakeVlmClient(
            items=[VlmDetectedItem(name="白飯", estimated_grams=Decimal("150"), confidence=0.9)]
        ),
        retriever,
        hint="白飯",
        cfg=RecognitionConfig(enable_self_consistency=False, enable_calibration=False),
    )
    r2 = recognize_food(
        b"\xff\xd8\xff\xe0crop2",
        FakeVlmClient(items=[]),
        retriever,
        cfg=RecognitionConfig(
            enable_rag=False, enable_self_consistency=False, enable_calibration=False
        ),
    )
    merged = merge_crop_results([r1, r2])
    assert len(merged.items) == 1
    assert merged.items[0].unit == "g"
    assert RecognitionWarning.NO_FOOD_DETECTED not in merged.warnings


def test_recognition_configs_registered_in_devtools_schema() -> None:
    """驗證模組四設定類別與警告列舉皆已註冊至 devtools schema。"""
    from dietai.devtools.schema import config_schemas

    schemas = config_schemas()
    names = {c["name"] for c in schemas["classes"]}
    assert {"RagConfig", "ConsistencyConfig", "CalibrationConfig", "RecognitionConfig"} <= names
    assert "LOW_CONFIDENCE" in schemas["enums"]["RecognitionWarning"]
