"""模組四 Phase 3 單元測試：自我一致性多次取樣與彙整。"""

from __future__ import annotations

from decimal import Decimal

import pytest

from dietai.adapters.llm import FakeVlmClient
from dietai.domain.recognition import RecognitionWarning, VlmDetectedItem, VlmResponse
from dietai.recognition import (
    ConsistencyConfig,
    aggregate_responses,
    run_self_consistency,
)


def _resp(*items: VlmDetectedItem) -> VlmResponse:
    return VlmResponse(items=items, model="fake/v1", prompt_version="food-rag-v1")


def test_self_consistency_filters_hallucination_and_uses_median_grams() -> None:
    """3 次取樣中只出現 1 次的幻覺品項應被濾除，克數取中位數抗離群值。"""
    responses = [
        _resp(
            VlmDetectedItem(name="白飯", estimated_grams=Decimal("180"), confidence=0.9),
            VlmDetectedItem(name="牛排", estimated_grams=Decimal("300"), confidence=0.8),
        ),
        _resp(
            VlmDetectedItem(name="白飯", estimated_grams=Decimal("200"), confidence=0.85),
        ),
        _resp(
            VlmDetectedItem(name="白飯", estimated_grams=Decimal("500"), confidence=0.95),
        ),
    ]
    fake = FakeVlmClient(responses=responses)
    res = run_self_consistency(
        fake,
        b"\xff\xd8\xff\xe0img",
        "請辨識食物",
        prompt_version="food-rag-v1",
        seed=10,
        cfg=ConsistencyConfig(num_samples=3, min_vote_ratio=0.5, portion_cv_threshold=0.35),
    )

    assert len(fake.calls) == 3
    assert [c.seed for c in fake.calls] == [10, 11, 12]
    assert len(res.items) == 1
    rice = res.items[0]
    assert rice.name == "白飯"
    assert rice.vote_count == 3
    assert rice.agreement_ratio == pytest.approx(1.0)
    assert rice.estimated_grams == Decimal("200")
    assert rice.grams_cv is not None and rice.grams_cv > 0.35
    assert RecognitionWarning.PORTION_UNCERTAIN in rice.warnings
    assert RecognitionWarning.PORTION_UNCERTAIN in res.warnings


def test_aggregate_groups_by_valid_candidate_index() -> None:
    """不同字面但指向同一個合法候選索引時，應歸為同一品項。"""
    responses = [
        _resp(
            VlmDetectedItem(
                name="白飯",
                estimated_grams=Decimal("180"),
                confidence=0.9,
                matched_candidate_index=0,
            )
        ),
        _resp(
            VlmDetectedItem(
                name="白米飯",
                estimated_grams=Decimal("200"),
                confidence=0.8,
                matched_candidate_index=0,
            )
        ),
    ]
    res = aggregate_responses(responses, num_candidates=5)
    assert len(res.items) == 1
    item = res.items[0]
    assert item.vote_count == 2
    assert item.matched_candidate_index == 0
    assert item.estimated_grams == Decimal("190")


def test_aggregate_deduplicates_within_single_sample() -> None:
    """同一次取樣內重複回傳同品名不得灌票。"""
    responses = [
        _resp(
            VlmDetectedItem(name="豆漿", estimated_grams=Decimal("250"), confidence=0.6),
            VlmDetectedItem(name="豆漿", estimated_grams=Decimal("300"), confidence=0.9),
        ),
        _resp(),
        _resp(),
    ]
    res = aggregate_responses(responses, cfg=ConsistencyConfig(min_vote_ratio=0.5))
    # 只在 1/3 次取樣中出現，不應通過 0.5 門檻
    assert res.items == ()
    assert RecognitionWarning.NO_FOOD_DETECTED in res.warnings


def test_low_confidence_warning_and_single_sample_mode() -> None:
    fake = FakeVlmClient(
        items=[VlmDetectedItem(name="疑似蔬菜湯", estimated_grams=Decimal("150"), confidence=0.4)]
    )
    res = run_self_consistency(
        fake,
        b"\xff\xd8\xff\xe0img",
        "請辨識食物",
        prompt_version="food-rag-v1",
        cfg=ConsistencyConfig(
            num_samples=1,
            single_sample_temperature=0.0,
            low_confidence_threshold=0.6,
        ),
    )
    assert fake.calls[0].temperature == 0.0
    assert len(res.items) == 1
    assert RecognitionWarning.LOW_CONFIDENCE in res.items[0].warnings
    assert RecognitionWarning.LOW_CONFIDENCE in res.warnings


def test_empty_responses_emits_no_food_detected() -> None:
    res = aggregate_responses(())
    assert res.items == ()
    assert res.warnings == (RecognitionWarning.NO_FOOD_DETECTED,)
