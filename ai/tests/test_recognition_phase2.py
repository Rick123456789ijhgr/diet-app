"""模組四 Phase 2 單元測試：RAG 食物檢索、候選約束提示與辨識對齊。"""

from __future__ import annotations

from decimal import Decimal
from uuid import UUID

import pytest

from dietai.adapters.db.memory import InMemoryCatalog
from dietai.domain.food import FoodItem, Per100Nutrients
from dietai.domain.recognition import VlmDetectedItem
from dietai.recognition import (
    CatalogRetriever,
    FoodCandidate,
    FoodRetriever,
    RagConfig,
    build_rag_prompt,
    match_detected_item,
)


def _make_catalog() -> InMemoryCatalog:
    """建立含產品與食藥署食物的測試清單（使用專案內建 sample_catalog.json）。"""
    return InMemoryCatalog.sample()


def test_catalog_retriever_exact_name_and_alias_normalization() -> None:
    retriever = CatalogRetriever(_make_catalog())
    assert isinstance(retriever, FoodRetriever)

    # 精準品名
    hits = retriever.retrieve("白飯")
    assert hits
    assert hits[0].item.name == "白飯"
    assert hits[0].match_reason == "exact_name"
    assert hits[0].score == 1.0

    # 別名正規化：全形英數、空白、大小寫
    alias_hits = retriever.retrieve("  ＴＵＮＡ　罐頭 ")
    assert alias_hits
    assert alias_hits[0].item.name == "水煮鮪魚罐頭"
    assert alias_hits[0].match_reason == "exact_alias"

    # 英文名精準比對
    en_hits = retriever.retrieve("white   rice")
    assert en_hits
    assert en_hits[0].item.name == "白飯"
    assert en_hits[0].match_reason == "exact_name_en"

    # 品牌 + 品名
    brand_hits = retriever.retrieve("示範牌 無糖綠茶")
    assert brand_hits
    assert brand_hits[0].item.name == "無糖綠茶"
    assert brand_hits[0].match_reason == "exact_brand_name"


def test_catalog_retriever_substring_and_fuzzy_chinese() -> None:
    items = (
        FoodItem(
            kind="food",
            id=UUID("00000000-0000-4000-9000-000000000101"),
            name="滷肉飯",
            category="飯麵類",
            unit="g",
            per_100=Per100Nutrients(energy_kcal=Decimal("220")),
            per_100_source="fda_tw",
        ),
        FoodItem(
            kind="food",
            id=UUID("00000000-0000-4000-9000-000000000102"),
            name="清炒地瓜葉",
            category="蔬菜類",
            unit="g",
            per_100=Per100Nutrients(energy_kcal=Decimal("45")),
            per_100_source="fda_tw",
        ),
    )
    retriever = CatalogRetriever(InMemoryCatalog(items))

    # 常見異體字「魯肉飯」模糊對齊到「滷肉飯」
    fuzzy_hits = retriever.retrieve("魯肉飯")
    assert fuzzy_hits
    assert fuzzy_hits[0].item.name == "滷肉飯"
    assert fuzzy_hits[0].match_reason == "fuzzy"
    assert fuzzy_hits[0].score >= 0.5

    # 子字串查詢「地瓜葉」對齊到「清炒地瓜葉」
    sub_hits = retriever.retrieve("地瓜葉")
    assert sub_hits
    assert sub_hits[0].item.name == "清炒地瓜葉"
    assert sub_hits[0].match_reason == "substring"


def test_catalog_retriever_edge_cases() -> None:
    retriever = CatalogRetriever(_make_catalog(), RagConfig(top_k=3, min_score=0.4))
    assert retriever.retrieve("   ") == ()
    assert len(retriever.retrieve("飯")) <= 3
    # 完全無關的查詢不回傳低於門檻的噪音
    assert retriever.retrieve("zzzzz不可能存在的食物名稱99999") == ()

    with pytest.raises(ValueError):
        retriever.retrieve("白飯", top_k=0)


def test_build_rag_prompt_forbids_nutrition_and_lists_candidates() -> None:
    retriever = CatalogRetriever(_make_catalog())
    cands = retriever.retrieve("飯", top_k=2)

    sys_prompt, user_prompt = build_rag_prompt(cands, hint="午餐便當")
    assert "禁止估計或輸出任何熱量" in sys_prompt
    assert "午餐便當" in user_prompt
    assert "[0] " in user_prompt
    assert cands[0].item.name in user_prompt

    # 無候選時仍能正常組裝
    _, empty_user = build_rag_prompt(())
    assert "matched_candidate_index 設為 null" in empty_user


def test_match_detected_item_prefers_valid_vlm_index_and_falls_back() -> None:
    retriever = CatalogRetriever(_make_catalog())
    cands = retriever.retrieve("白飯", top_k=3)

    # 1. 合法的 matched_candidate_index 直接採用對應候選
    detected_idx = VlmDetectedItem(
        name="一碗飯",
        estimated_grams=Decimal("200"),
        confidence=0.9,
        matched_candidate_index=0,
    )
    matched = match_detected_item(detected_idx, cands, retriever)
    assert matched is not None
    assert matched.item.id == cands[0].item.id
    assert matched.match_reason == "vlm_index"

    # 2. 索引超界時 fallback 到 retriever
    detected_oob = VlmDetectedItem(
        name="優酪乳",
        estimated_grams=Decimal("200"),
        confidence=0.85,
        matched_candidate_index=99,
    )
    matched_fb = match_detected_item(detected_oob, cands, retriever)
    assert matched_fb is not None
    assert matched_fb.item.name == "原味優酪乳"
    assert matched_fb.match_reason == "exact_alias"

    # 3. 查無對齊時回傳 None
    detected_unknown = VlmDetectedItem(
        name="火星秘製料理XYZ",
        estimated_grams=Decimal("100"),
        confidence=0.4,
    )
    assert match_detected_item(detected_unknown, (), retriever) is None


def test_food_candidate_is_frozen() -> None:
    retriever = CatalogRetriever(_make_catalog())
    cand = retriever.retrieve("白飯", top_k=1)[0]
    assert isinstance(cand, FoodCandidate)
    with pytest.raises(AttributeError):
        cand.score = 0.1  # type: ignore[misc]
