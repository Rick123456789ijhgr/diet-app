"""``RecognitionService``：食物辨識與校正（Go → Python，模組四）。

只做 proto ↔ domain 轉換與快取管理，核心流程在 ``dietai.preprocess.food.preprocess_food`` 與
``dietai.recognition.recognize_food``。VLM 客戶端、唯讀食物清單與份量校正觀測來源由 ``__main__``
在啟動時注入；未設定 VLM 或食物清單時服務仍照常啟動，只有本 RPC 回傳 ``FAILED_PRECONDITION``。
"""

from __future__ import annotations

import logging
import threading
import time
from collections.abc import Callable, Sequence
from concurrent.futures import ThreadPoolExecutor
from decimal import Decimal
from uuid import UUID

import grpc

from dietai.devtools.configs import config_from_override
from dietai.devtools.store import ImageStore
from dietai.domain.food import FoodCatalog, FoodItem, ItemKind
from dietai.domain.recognition import VlmClient
from dietai.preprocess.food import preprocess_food
from dietai.recognition import (
    CalibrationConfig,
    CatalogRetriever,
    PortionCalibrator,
    PortionObservation,
    PortionObservationStore,
    RagConfig,
    RecognitionConfig,
    RecognitionResult,
    format_plate_context,
    merge_crop_results,
    recognize_food,
)
from dietai.server.images import ImageServicer
from dietai.server.rpc import RpcError, unary_on
from dietai.v1 import recognition_pb2, recognition_pb2_grpc

logger = logging.getLogger("dietai.server.recognition")

# VLM 呼叫屬網路 I/O，獨立於 OCR 與影像前處理的執行緒池
LLM_EXECUTOR = ThreadPoolExecutor(max_workers=4, thread_name_prefix="llm-rpc")

# 食物清單與份量觀測值的記憶體快取有效秒數，避免每次辨識都全表掃描 PostgreSQL
DEFAULT_CACHE_TTL_SECONDS = 300.0


def _dec_str(value: Decimal | None) -> str:
    return "" if value is None else str(value)


class _SnapshotCatalog:
    """快取後的不可變食物清單快照，避免重建 ``CatalogRetriever`` 時重複查詢資料庫。"""

    def __init__(self, items: Sequence[FoodItem]) -> None:
        self._items = tuple(items)
        self._by_key = {(it.kind, it.id): it for it in self._items}

    def items(self) -> tuple[FoodItem, ...]:
        return self._items

    def get(self, kind: ItemKind, id: UUID) -> FoodItem | None:
        return self._by_key.get((kind, id))


class RecognitionServicer(ImageServicer, recognition_pb2_grpc.RecognitionServiceServicer):
    """``RecognitionService`` 的實作。"""

    def __init__(
        self,
        vlm: VlmClient | None,
        catalog: FoodCatalog | None,
        *,
        calibrator: PortionCalibrator | None = None,
        portion_store: PortionObservationStore | None = None,
        store: ImageStore | None = None,
        vlm_error: str = "未設定 LLM_MODEL 或 LLM_API_KEY",
        catalog_error: str = "Python 服務未設定唯讀資料庫（DATABASE_URL）",
        cache_ttl_seconds: float = DEFAULT_CACHE_TTL_SECONDS,
        clock: Callable[[], float] = time.monotonic,
    ) -> None:
        super().__init__(store)
        self._vlm = vlm
        self._catalog = catalog
        self._static_calibrator = calibrator
        self._portion_store = portion_store
        self._vlm_error = vlm_error
        self._catalog_error = catalog_error
        self._cache_ttl = max(0.0, cache_ttl_seconds)
        self._clock = clock

        self._lock = threading.Lock()
        self._catalog_snapshot: _SnapshotCatalog | None = None
        self._catalog_loaded_at = -1.0
        self._retrievers: dict[RagConfig, CatalogRetriever] = {}
        self._observations: tuple[PortionObservation, ...] | None = None
        self._observations_loaded_at = -1.0
        self._calibrators: dict[CalibrationConfig, PortionCalibrator] = {}

    def _get_retriever(self, rag_cfg: RagConfig) -> CatalogRetriever:
        assert self._catalog is not None
        now = self._clock()
        with self._lock:
            expired = (
                self._catalog_snapshot is None
                or self._cache_ttl == 0.0
                or (now - self._catalog_loaded_at) >= self._cache_ttl
            )
            if not expired:
                cached = self._retrievers.get(rag_cfg)
                if cached is not None:
                    return cached

        # 資料庫查詢放在鎖外，避免阻塞並行請求
        if expired:
            try:
                loaded_items = tuple(self._catalog.items())
            except Exception as exc:
                with self._lock:
                    fallback_snapshot = self._catalog_snapshot
                    if fallback_snapshot is not None and self._cache_ttl > 0.0:
                        # 失敗沿用舊快取時延後重試，避免每筆請求重複衝擊故障中的 DB
                        backoff = min(self._cache_ttl, 30.0)
                        self._catalog_loaded_at = self._clock() - self._cache_ttl + backoff
                if fallback_snapshot is None:
                    logger.warning("首次載入食物清單失敗：%s", exc)
                    raise RpcError(
                        grpc.StatusCode.UNAVAILABLE,
                        "CATALOG_UNAVAILABLE",
                        "無法讀取食物清單，請稍後再試",
                    ) from exc
                logger.warning("重新載入食物清單失敗，沿用舊快取：%s", exc)
            else:
                snapshot = _SnapshotCatalog(loaded_items)
                with self._lock:
                    self._catalog_snapshot = snapshot
                    self._catalog_loaded_at = self._clock()
                    self._retrievers.clear()

        with self._lock:
            snapshot_for_build = self._catalog_snapshot
            cached = self._retrievers.get(rag_cfg)
            if cached is not None:
                return cached
        if snapshot_for_build is None:
            raise RpcError(
                grpc.StatusCode.UNAVAILABLE,
                "CATALOG_UNAVAILABLE",
                "無法讀取食物清單，請稍後再試",
            )
        # 在鎖外建立檢索索引，避免 CPU 密集操作阻塞其他辨識執行緒
        built = CatalogRetriever(snapshot_for_build, rag_cfg)
        with self._lock:
            if self._catalog_snapshot is snapshot_for_build:
                existing = self._retrievers.get(rag_cfg)
                if existing is not None:
                    return existing
                if len(self._retrievers) >= 16:
                    self._retrievers.clear()
                self._retrievers[rag_cfg] = built
            return built

    def _get_calibrator(self, cal_cfg: CalibrationConfig) -> PortionCalibrator | None:
        if self._static_calibrator is not None:
            return self._static_calibrator
        if self._portion_store is None:
            return None

        now = self._clock()
        with self._lock:
            expired = (
                self._observations is None
                or self._cache_ttl == 0.0
                or (now - self._observations_loaded_at) >= self._cache_ttl
            )
            if not expired:
                cached = self._calibrators.get(cal_cfg)
                if cached is not None:
                    return cached

        if expired:
            try:
                obs = tuple(self._portion_store.observations())
            except Exception as exc:
                logger.warning("讀取歷史份量修正觀測值失敗，略過更新：%s", exc)
                with self._lock:
                    if self._observations is None:
                        return None
                    if self._cache_ttl > 0.0:
                        backoff = min(self._cache_ttl, 30.0)
                        self._observations_loaded_at = self._clock() - self._cache_ttl + backoff
            else:
                with self._lock:
                    self._observations = obs
                    self._observations_loaded_at = self._clock()
                    self._calibrators.clear()

        with self._lock:
            obs_for_fit = self._observations
            if obs_for_fit is None:
                return None
            cached = self._calibrators.get(cal_cfg)
            if cached is not None:
                return cached
        # 在鎖外擬合階層校正模型，避免阻塞並行請求
        built = PortionCalibrator.fit(obs_for_fit, cal_cfg)
        with self._lock:
            if self._observations is obs_for_fit:
                existing = self._calibrators.get(cal_cfg)
                if existing is not None:
                    return existing
                if len(self._calibrators) >= 16:
                    self._calibrators.clear()
                self._calibrators[cal_cfg] = built
            return built

    @unary_on(LLM_EXECUTOR)
    def RecognizeFood(
        self, request: recognition_pb2.RecognizeFoodRequest
    ) -> recognition_pb2.RecognizeFoodResponse:
        """對食物照片執行模組四完整辨識與校正流程，回傳候選食物清單。"""
        cfg = config_from_override(RecognitionConfig, request.config.json)
        if self._vlm is None:
            raise RpcError(grpc.StatusCode.FAILED_PRECONDITION, "VLM_UNAVAILABLE", self._vlm_error)
        if self._catalog is None:
            raise RpcError(
                grpc.StatusCode.FAILED_PRECONDITION, "CATALOG_UNAVAILABLE", self._catalog_error
            )

        img = self._image(request.image)
        prep = preprocess_food(img, cfg.food)
        retriever = self._get_retriever(cfg.rag)
        calibrator = self._get_calibrator(cfg.calibration) if cfg.enable_calibration else None
        seed = request.seed if request.HasField("seed") else 0
        hint = request.hint.strip() or None
        plate_context = format_plate_context(prep.plates, (img.shape[0], img.shape[1]))

        if cfg.food.enable_crop and prep.crops:
            crop_results = [
                recognize_food(
                    crop.jpeg,
                    self._vlm,
                    retriever,
                    hint=hint,
                    plate_context=plate_context,
                    calibrator=calibrator,
                    seed=None if seed is None else seed + idx * 100,
                    cfg=cfg,
                )
                for idx, crop in enumerate(prep.crops)
            ]
            result = merge_crop_results(crop_results)
        else:
            result = recognize_food(
                prep.whole.jpeg,
                self._vlm,
                retriever,
                hint=hint,
                plate_context=plate_context,
                calibrator=calibrator,
                seed=seed,
                cfg=cfg,
            )
        return _to_proto(result, self._vlm.model_name)


def _to_proto(result: RecognitionResult, model: str) -> recognition_pb2.RecognizeFoodResponse:
    items: list[recognition_pb2.GroundedFoodItem] = []
    for item in result.items:
        nutrients_pb: recognition_pb2.ComputedNutrients | None = None
        if item.nutrients is not None:
            n = item.nutrients
            nutrients_pb = recognition_pb2.ComputedNutrients(
                energy_kcal=_dec_str(n.energy_kcal),
                protein_g=_dec_str(n.protein_g),
                fat_g=_dec_str(n.fat_g),
                saturated_fat_g=_dec_str(n.saturated_fat_g),
                trans_fat_g=_dec_str(n.trans_fat_g),
                carbohydrate_g=_dec_str(n.carbohydrate_g),
                sugar_g=_dec_str(n.sugar_g),
                sodium_mg=_dec_str(n.sodium_mg),
                missing_fields=list(n.missing_fields),
            )
        items.append(
            recognition_pb2.GroundedFoodItem(
                detected_name=item.detected_name,
                matched_kind=item.matched_item.kind if item.matched_item is not None else "",
                matched_id=str(item.matched_item.id) if item.matched_item is not None else "",
                matched_name=item.matched_item.name if item.matched_item is not None else "",
                match_reason=item.match_reason or "",
                match_score=item.match_score or 0.0,
                raw_estimated_grams=_dec_str(item.raw_estimated_grams),
                calibrated_grams=_dec_str(item.calibrated_grams),
                calibration=recognition_pb2.CalibrationInfo(
                    factor=str(item.calibration.factor),
                    level=item.calibration.level,
                    sample_count=item.calibration.sample_count,
                ),
                nutrients=nutrients_pb,
                agreement_ratio=item.agreement_ratio,
                combined_confidence=item.combined_confidence,
                warnings=[w.value for w in item.warnings],
                notes=item.notes or "",
            )
        )
    return recognition_pb2.RecognizeFoodResponse(
        items=items,
        warnings=[w.value for w in result.warnings],
        prompt_version=result.prompt_version,
        model=model,
        sample_count=len(result.consistency.responses),
    )
