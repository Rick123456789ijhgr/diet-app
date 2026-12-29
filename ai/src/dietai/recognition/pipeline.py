"""模組四端到端食物辨識與校正管線（RAG → 自我一致性 → 對齊 → 統計校正 → 數值替換）。

本模組只依賴 ``VlmClient`` 與 ``FoodRetriever`` 介面，不 import 任何外部廠商或資料庫實作；
所有階段皆可透過 ``RecognitionConfig.enable_*`` 獨立開關，方便進行模組四消融實驗。
"""

from __future__ import annotations

import math
from collections.abc import Sequence
from dataclasses import dataclass, replace

from dietai.domain.recognition import RecognitionWarning, VlmClient, VlmRequest, VlmResponse
from dietai.preprocess.types import Ellipse
from dietai.recognition.calibration import PortionCalibrator
from dietai.recognition.config import RecognitionConfig
from dietai.recognition.consistency import (
    ConsistencyResult,
    ConsistentItem,
    run_self_consistency,
)
from dietai.recognition.grounding import GroundedFoodItem, ground_item
from dietai.recognition.rag import (
    COARSE_PROMPT_VERSION,
    RAG_PROMPT_VERSION,
    FoodCandidate,
    FoodRetriever,
    build_coarse_prompt,
    build_rag_prompt,
    retrieve_for_queries,
)

# 兩階段 RAG 的主辨識 seed 偏移量，避免粗辨識與約束辨識使用相同 seed
_STAGE2_SEED_OFFSET = 1000


@dataclass(frozen=True)
class RecognitionResult:
    """``recognize_food`` 的完整輸出（包含校正後項目、RAG 候選、多次取樣紀錄與警告）。"""

    items: tuple[GroundedFoodItem, ...]
    candidates: tuple[FoodCandidate, ...]
    consistency: ConsistencyResult
    warnings: tuple[RecognitionWarning, ...]
    prompt_version: str
    coarse_response: VlmResponse | None = None


def format_plate_context(
    plates: Sequence[Ellipse] | None,
    image_shape: tuple[int, int],
) -> str | None:
    """將模組一偵測到的盤緣橢圓整理成純幾何比例線索（不猜測實體公分數）。"""
    if not plates:
        return None
    h, w = image_shape[:2]
    if h <= 0 or w <= 0:
        return None
    img_area = float(h * w)
    short_side = float(min(h, w))
    parts: list[str] = []
    for idx, plate in enumerate(plates[:3], start=1):
        ellipse_area = math.pi * (plate.major / 2.0) * (plate.minor / 2.0)
        area_pct = min(100.0, (ellipse_area / img_area) * 100.0)
        major_ratio = min(1.0, plate.major / short_side)
        parts.append(f"容器{idx}約占畫面{area_pct:.0f}%、長軸約為短邊{major_ratio:.2f}倍")
    return f"偵測到 {len(plates)} 個圓形餐盤（{'；'.join(parts)}），可作為份量相對大小參考。"


def recognize_food(
    image_jpeg: bytes,
    client: VlmClient,
    retriever: FoodRetriever,
    *,
    hint: str | None = None,
    plate_context: str | None = None,
    calibrator: PortionCalibrator | None = None,
    seed: int | None = 0,
    cfg: RecognitionConfig = RecognitionConfig(),
) -> RecognitionResult:
    """執行模組四完整辨識與校正管線。

    流程：
    1. **RAG 候選檢索**：
       - 若 ``cfg.enable_rag`` 且提供 ``hint``，直接以 ``hint`` 檢索候選清單。
       - 若 ``cfg.enable_rag`` 且未提供 ``hint``，且 ``cfg.enable_two_stage_rag`` 為 True，
         先執行一次輕量粗辨識取得初步品名，再從資料庫檢索並合併候選清單注入主辨識。
    2. **提示詞組裝**：呼叫 ``build_rag_prompt``（明確禁止 VLM 輸出熱量與營養素數字）。
    3. **自我一致性取樣**：若 ``cfg.enable_self_consistency`` 為 False，
       自動以 ``num_samples=1`` 執行。
    4. **對齊、統計校正與數值替換**：逐項對齊至模組三資料庫，套用份量統計校正（若啟用），
       並以確定性 ``Decimal`` 計算八項營養素。
    """
    candidates: tuple[FoodCandidate, ...] = ()
    coarse_response: VlmResponse | None = None
    main_seed = seed

    if cfg.enable_rag:
        if hint and hint.strip():
            candidates = retriever.retrieve(hint, top_k=cfg.rag.top_k)
        elif cfg.enable_two_stage_rag:
            coarse_sys, coarse_user = build_coarse_prompt(plate_context=plate_context)
            coarse_req = VlmRequest(
                image_jpeg=image_jpeg,
                prompt=coarse_user,
                prompt_version=COARSE_PROMPT_VERSION,
                system_prompt=coarse_sys,
                temperature=cfg.consistency.single_sample_temperature,
                seed=seed,
                max_tokens=cfg.consistency.max_tokens,
            )
            coarse_response = client.recognize(coarse_req)
            coarse_names = [it.name for it in coarse_response.items]
            if coarse_names:
                candidates = retrieve_for_queries(retriever, coarse_names, top_k=cfg.rag.top_k)
            if seed is not None:
                main_seed = seed + _STAGE2_SEED_OFFSET

    system_prompt, user_prompt = build_rag_prompt(
        candidates,
        hint=hint,
        plate_context=plate_context,
    )

    consistency_cfg = (
        cfg.consistency if cfg.enable_self_consistency else replace(cfg.consistency, num_samples=1)
    )
    consistency = run_self_consistency(
        client,
        image_jpeg,
        user_prompt,
        prompt_version=RAG_PROMPT_VERSION,
        system_prompt=system_prompt,
        num_candidates=len(candidates),
        seed=main_seed,
        cfg=consistency_cfg,
    )

    active_calibrator = calibrator if cfg.enable_calibration else None
    grounded_items = tuple(
        ground_item(
            item,
            candidates,
            retriever,
            calibrator=active_calibrator,
            rag_cfg=cfg.rag,
        )
        for item in consistency.items
    )

    warnings: list[RecognitionWarning] = list(consistency.warnings)
    for gi in grounded_items:
        for w in gi.warnings:
            if w not in warnings:
                warnings.append(w)

    return RecognitionResult(
        items=grounded_items,
        candidates=candidates,
        consistency=consistency,
        warnings=tuple(warnings),
        prompt_version=RAG_PROMPT_VERSION,
        coarse_response=coarse_response,
    )


def merge_crop_results(results: Sequence[RecognitionResult]) -> RecognitionResult:
    """合併多張裁切菜色（``FoodResult.crops``）的 ``RecognitionResult``。

    每個裁切代表一道獨立菜色，保留所有辨識出的項目與候選清單（候選依品項去重）；
    若任一裁切有辨識出食物，總體警告中移除單一空白裁切產生的 ``NO_FOOD_DETECTED``。
    """
    if not results:
        return RecognitionResult(
            items=(),
            candidates=(),
            consistency=ConsistencyResult(
                items=(),
                responses=(),
                warnings=(RecognitionWarning.NO_FOOD_DETECTED,),
            ),
            warnings=(RecognitionWarning.NO_FOOD_DETECTED,),
            prompt_version=RAG_PROMPT_VERSION,
        )
    if len(results) == 1:
        return results[0]

    all_items: list[GroundedFoodItem] = []
    all_consistent: list[ConsistentItem] = []
    all_responses: list[VlmResponse] = []
    best_candidates: dict[tuple[str, str], FoodCandidate] = {}
    warnings: list[RecognitionWarning] = []

    for res in results:
        all_items.extend(res.items)
        all_consistent.extend(res.consistency.items)
        all_responses.extend(res.consistency.responses)
        for cand in res.candidates:
            key = (cand.item.kind, str(cand.item.id))
            prev = best_candidates.get(key)
            if prev is None or cand.score > prev.score:
                best_candidates[key] = cand
        for w in res.warnings:
            if w not in warnings:
                warnings.append(w)

    if all_items and RecognitionWarning.NO_FOOD_DETECTED in warnings:
        warnings.remove(RecognitionWarning.NO_FOOD_DETECTED)
    elif not all_items and RecognitionWarning.NO_FOOD_DETECTED not in warnings:
        warnings.append(RecognitionWarning.NO_FOOD_DETECTED)

    merged_candidates = tuple(
        sorted(best_candidates.values(), key=lambda c: (-c.score, c.item.kind, str(c.item.id)))
    )
    return RecognitionResult(
        items=tuple(all_items),
        candidates=merged_candidates,
        consistency=ConsistencyResult(
            items=tuple(all_consistent),
            responses=tuple(all_responses),
            warnings=tuple(warnings),
        ),
        warnings=tuple(warnings),
        prompt_version=results[0].prompt_version,
        coarse_response=results[0].coarse_response,
    )
