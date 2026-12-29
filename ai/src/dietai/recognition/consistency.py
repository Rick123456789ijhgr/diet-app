"""自我一致性（Self-Consistency）多次取樣與彙整（模組四 Phase 3）。

透過對同一張影像進行多次 VLM 取樣（可指定確定性 ``seed`` 以便重現與命中快取），
對辨識出的食物品項做多數決過濾幻覺、對克數估計取中位數以抗離群值，並以投票一致度與
份量變異係數（CV）標記需要使用者確認的低信心項目。
"""

from __future__ import annotations

import math
from collections import Counter
from collections.abc import Sequence
from dataclasses import dataclass
from decimal import Decimal

from dietai.domain.food import normalize_alias
from dietai.domain.recognition import (
    RecognitionWarning,
    VlmClient,
    VlmDetectedItem,
    VlmRequest,
    VlmResponse,
)
from dietai.recognition.config import ConsistencyConfig


@dataclass(frozen=True)
class ConsistentItem:
    """自我一致性彙整後的單一食物項目。"""

    name: str
    matched_candidate_index: int | None
    estimated_grams: Decimal | None
    grams_samples: tuple[Decimal, ...]
    grams_cv: float | None
    vote_count: int
    total_samples: int
    agreement_ratio: float
    mean_confidence: float
    combined_confidence: float
    warnings: tuple[RecognitionWarning, ...]
    notes: str | None = None


@dataclass(frozen=True)
class ConsistencyResult:
    """自我一致性流程的完整結果（保留各次原始回應供稽核）。"""

    items: tuple[ConsistentItem, ...]
    responses: tuple[VlmResponse, ...]
    warnings: tuple[RecognitionWarning, ...]


def run_self_consistency(
    client: VlmClient,
    image_jpeg: bytes,
    prompt: str,
    *,
    prompt_version: str,
    system_prompt: str | None = None,
    num_candidates: int = 0,
    seed: int | None = 0,
    cfg: ConsistencyConfig = ConsistencyConfig(),
) -> ConsistencyResult:
    """呼叫 ``client.recognize`` 共 ``cfg.num_samples`` 次並彙整結果。

    ``seed`` 不為 ``None`` 時，第 ``i`` 次呼叫使用 ``seed + i``，確保隨機性可重現且能命中
    ``CachedVlmClient``。``cfg.num_samples == 1`` 時使用 ``cfg.single_sample_temperature``。
    """
    temp = cfg.single_sample_temperature if cfg.num_samples == 1 else cfg.temperature
    responses: list[VlmResponse] = []
    for i in range(cfg.num_samples):
        sample_seed = None if seed is None else seed + i
        req = VlmRequest(
            image_jpeg=image_jpeg,
            prompt=prompt,
            prompt_version=prompt_version,
            system_prompt=system_prompt,
            temperature=temp,
            seed=sample_seed,
            max_tokens=cfg.max_tokens,
        )
        responses.append(client.recognize(req))
    return aggregate_responses(responses, num_candidates=num_candidates, cfg=cfg)


def aggregate_responses(
    responses: Sequence[VlmResponse],
    *,
    num_candidates: int = 0,
    cfg: ConsistencyConfig = ConsistencyConfig(),
) -> ConsistencyResult:
    """純函式：將多次 ``VlmResponse`` 彙整為 ``ConsistencyResult``。

    分群規則：
    - 若 ``matched_candidate_index`` 合法落在 ``[0, num_candidates)``，以候選索引分群；
      否則以 ``normalize_alias(name)`` 分群。
    - 同一次回應中若出現同群多筆項目，只計一票（取信心最高者），避免單次取樣灌票。
    - 投票比例（``vote_count / total_samples``）低於 ``cfg.min_vote_ratio`` 的項目視為
      偶發幻覺並剔除。
    - 份量估計取有效正克數的中位數；若樣本數 ≥ 2 且變異係數超過 ``cfg.portion_cv_threshold``，
      加上 ``PORTION_UNCERTAIN`` 警告。
    """
    if not responses:
        return ConsistencyResult(
            items=(),
            responses=(),
            warnings=(RecognitionWarning.NO_FOOD_DETECTED,),
        )

    total = len(responses)
    groups: dict[tuple[str, str], list[VlmDetectedItem]] = {}

    for resp in responses:
        # 單次取樣內先依分群鍵去重（保留信心較高者）
        per_sample: dict[tuple[str, str], VlmDetectedItem] = {}
        for item in resp.items:
            key = _group_key(item, num_candidates)
            prev = per_sample.get(key)
            if prev is None or item.confidence > prev.confidence:
                per_sample[key] = item
        for key, item in per_sample.items():
            groups.setdefault(key, []).append(item)

    consistent_items: list[ConsistentItem] = []
    overall_warnings: list[RecognitionWarning] = []

    for members in groups.values():
        vote_count = len(members)
        agreement = vote_count / total
        if agreement < cfg.min_vote_ratio:
            continue

        rep_name = _most_common_name(members)
        rep_idx = _most_common_valid_index(members, num_candidates)
        grams_list = tuple(m.estimated_grams for m in members if m.estimated_grams is not None)
        median_grams = _decimal_median(grams_list)
        cv = _grams_cv(grams_list)
        mean_conf = sum(m.confidence for m in members) / vote_count
        combined_conf = agreement * mean_conf

        item_warnings: list[RecognitionWarning] = []
        if combined_conf < cfg.low_confidence_threshold:
            item_warnings.append(RecognitionWarning.LOW_CONFIDENCE)
        if median_grams is None or (cv is not None and cv > cfg.portion_cv_threshold):
            item_warnings.append(RecognitionWarning.PORTION_UNCERTAIN)

        for w in item_warnings:
            if w not in overall_warnings:
                overall_warnings.append(w)

        notes = next((m.notes for m in members if m.notes), None)
        consistent_items.append(
            ConsistentItem(
                name=rep_name,
                matched_candidate_index=rep_idx,
                estimated_grams=median_grams,
                grams_samples=grams_list,
                grams_cv=cv,
                vote_count=vote_count,
                total_samples=total,
                agreement_ratio=agreement,
                mean_confidence=mean_conf,
                combined_confidence=combined_conf,
                warnings=tuple(item_warnings),
                notes=notes,
            )
        )

    # 依結合信心由高到低、票數由高到低、品名排序，確保輸出確定性
    consistent_items.sort(
        key=lambda x: (-x.combined_confidence, -x.vote_count, normalize_alias(x.name))
    )

    if not consistent_items:
        overall_warnings.append(RecognitionWarning.NO_FOOD_DETECTED)

    return ConsistencyResult(
        items=tuple(consistent_items),
        responses=tuple(responses),
        warnings=tuple(overall_warnings),
    )


# ---------------------------------------------------------------- 內部輔助函式


def _group_key(item: VlmDetectedItem, num_candidates: int) -> tuple[str, str]:
    idx = item.matched_candidate_index
    if idx is not None and 0 <= idx < num_candidates:
        return ("idx", str(idx))
    norm = normalize_alias(item.name)
    return ("name", norm if norm else item.name.strip())


def _most_common_name(members: Sequence[VlmDetectedItem]) -> str:
    counts = Counter(m.name for m in members)
    # 票數高優先，同票數時依字典序確定性打破平手
    return min(counts.keys(), key=lambda name: (-counts[name], name))


def _most_common_valid_index(members: Sequence[VlmDetectedItem], num_candidates: int) -> int | None:
    valid = [
        m.matched_candidate_index
        for m in members
        if m.matched_candidate_index is not None and 0 <= m.matched_candidate_index < num_candidates
    ]
    if not valid:
        return None
    counts = Counter(valid)
    return min(counts.keys(), key=lambda idx: (-counts[idx], idx))


def _decimal_median(values: Sequence[Decimal]) -> Decimal | None:
    if not values:
        return None
    ordered = sorted(values)
    mid = len(ordered) // 2
    if len(ordered) % 2 == 1:
        return ordered[mid]
    return (ordered[mid - 1] + ordered[mid]) / Decimal("2")


def _grams_cv(values: Sequence[Decimal]) -> float | None:
    """計算份量估計的母體變異係數（標準差 ÷ 平均數）；樣本不足 2 筆回傳 None。"""
    if len(values) < 2:
        return None
    floats = [float(v) for v in values]
    mean = sum(floats) / len(floats)
    if mean <= 0:
        return None
    var = sum((x - mean) ** 2 for x in floats) / len(floats)
    return math.sqrt(var) / mean
