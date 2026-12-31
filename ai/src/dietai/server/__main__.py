"""gRPC 服務進入點：``python -m dietai.server``。

環境變數：
- ``AI_GRPC_LISTEN``：監聽位址，預設 ``127.0.0.1:50051``（容器內設為 ``0.0.0.0:50051``）。
- ``WORKBENCH_DEV_TOOLS=1``：註冊開發工作台服務（會讀取本機檔案，只在本機開發時開啟）。
- ``AI_OCR_ENGINE``：營養標示讀取（``LabelService``）的 OCR 引擎，格式同
  ``adapters.ocr.make_engine``；預設 ``paddle:mobile``（任務書 10 節），例如改用
  ``tesseract``。設為 ``off`` 不建立引擎。建立失敗時服務照常啟動，只有 ``ParseLabel``
  回傳 ``OCR_UNAVAILABLE``。
- ``AI_OCR_CACHE_DIR``：OCR 結果快取的資料夾，預設為系統暫存資料夾下的 ``dietai-ocr``。
- ``AI_OCR_TIMEOUT``：每張影像 OCR 的秒數上限，預設 30。逾時的請求回 ``UNAVAILABLE``／
  ``OCR_UNAVAILABLE``；PaddleOCR 的工作行程會被終止，下一次請求再重新啟動。
- ``AI_OCR_START_TIMEOUT``：PaddleOCR 工作行程啟動（載入模型，首次還要下載）的秒數上限，預設 300。
- ``WORKBENCH_TEST_SPLIT_ROOTS``：開發模式下，工作台上傳的影像會與這些資料夾中 ``splits/test``
  的照片比對 SHA-256，相同時回 ``SPLIT_LOCKED``（規則 7）。預設只掃 ``research/data``；
  照片放在專案外時以 ``os.pathsep``（Windows 為 ``;``）分隔追加。
"""

from __future__ import annotations

import asyncio
import contextlib
import importlib.util
import logging
import math
import os
import tempfile
from collections.abc import Mapping
from dataclasses import dataclass
from pathlib import Path

from dietai.adapters.cache import FileCache
from dietai.adapters.db import PostgresCatalog, PostgresPortionStore
from dietai.adapters.llm import vlm_from_env
from dietai.adapters.ocr import CachedOcr, LockedOcr, make_engine
from dietai.devtools.split_guard import roots_from_env
from dietai.domain.food import FoodCatalog
from dietai.domain.recognition import VlmClient
from dietai.label_parsing.ocr import OcrEngine
from dietai.recognition import PortionObservationStore
from dietai.server.app import create_server
from dietai.server.recognition import LLM_EXECUTOR

logger = logging.getLogger("dietai.server")


DEFAULT_OCR_ENGINE = "paddle:mobile"
DEFAULT_OCR_TIMEOUT = 30.0
DEFAULT_OCR_START_TIMEOUT = 300.0


def _seconds(env: Mapping[str, str], key: str, default: float) -> float:
    """讀取正數秒數；未設定時用 ``default``，格式不對時記警告後用 ``default``（不丟例外）。"""
    raw = env.get(key, "").strip()
    if not raw:
        return default
    try:
        value = float(raw)
    except ValueError:
        value = float("nan")
    if not (math.isfinite(value) and value > 0):
        logger.warning("%s=%r 不是正數秒數，改用預設 %g", key, raw, default)
        return default
    return value


@dataclass
class OcrSetup:
    """服務啟動時建立的 OCR 引擎。

    ``engine`` 為給 ``LabelService`` 用的（快取＋互斥鎖）；``raw`` 為最內層的引擎，結束時關閉
    （``PaddleEngine`` 有子行程）。建立失敗或關閉時兩者為 ``None``，``error`` 說明原因。
    """

    engine: OcrEngine | None
    raw: OcrEngine | None
    error: str

    def close(self) -> None:
        # 優先經由外層鎖（LockedOcr）關閉，避免與進行中的 OCR 請求競態
        inner = getattr(self.engine, "engine", None)
        target = inner if callable(getattr(inner, "close", None)) else self.raw
        close = getattr(target, "close", None)
        if callable(close):
            close()


def ocr_from_env(env: Mapping[str, str]) -> OcrSetup:
    """依 ``AI_OCR_*`` 環境變數建立引擎（見模組說明）；不丟例外。"""
    spec = env.get("AI_OCR_ENGINE", DEFAULT_OCR_ENGINE).strip() or DEFAULT_OCR_ENGINE
    if spec == "off":
        return OcrSetup(None, None, "OCR 引擎已關閉（AI_OCR_ENGINE=off）")
    cache_dir = env.get("AI_OCR_CACHE_DIR") or str(Path(tempfile.gettempdir()) / "dietai-ocr")
    try:
        raw = make_engine(
            spec,
            timeout=_seconds(env, "AI_OCR_TIMEOUT", DEFAULT_OCR_TIMEOUT),
            start_timeout=_seconds(env, "AI_OCR_START_TIMEOUT", DEFAULT_OCR_START_TIMEOUT),
        )
    # 引擎沒有安裝、模型下載失敗、描述格式錯誤等都只影響營養標示讀取，不讓整個服務起不來
    except Exception as exc:
        logger.warning("無法建立 OCR 引擎 %s：%s", spec, exc)
        return OcrSetup(None, None, f"無法建立 OCR 引擎 {spec}：{exc}")
    logger.info("OCR 引擎：%s（快取 %s）", raw.name, cache_dir)
    # 鎖包在實際引擎外、快取放在最外層：快取命中的請求不必等待正在執行中的 PaddleOCR 子行程
    return OcrSetup(CachedOcr(LockedOcr(raw), FileCache(cache_dir)), raw, "")


def catalog_from_env(env: Mapping[str, str]) -> tuple[FoodCatalog | None, str]:
    """依 ``DATABASE_URL`` 建立唯讀食物清單；未設定或缺少 ``psycopg`` 時回傳原因，不阻擋啟動。"""
    dsn = env.get("DATABASE_URL", "").strip()
    if not dsn:
        return None, "Python 服務未設定唯讀資料庫（DATABASE_URL）"
    if importlib.util.find_spec("psycopg") is None:
        return None, "Python 服務未安裝 psycopg（請安裝 .[db]）"
    return PostgresCatalog(dsn), ""


def portion_store_from_env(env: Mapping[str, str]) -> PortionObservationStore | None:
    """依 ``DATABASE_URL`` 建立唯讀份量修正觀測來源；未設定或缺少 ``psycopg`` 時回傳 ``None``。"""
    dsn = env.get("DATABASE_URL", "").strip()
    if not dsn or importlib.util.find_spec("psycopg") is None:
        return None
    return PostgresPortionStore(dsn)


async def serve(
    listen: str,
    dev_tools: bool,
    ocr: OcrSetup,
    catalog: FoodCatalog | None = None,
    catalog_error: str = "Python 服務未設定唯讀資料庫（DATABASE_URL）",
    vlm: VlmClient | None = None,
    vlm_error: str = "未設定 LLM_MODEL 或 LLM_API_KEY",
    portion_store: PortionObservationStore | None = None,
) -> None:
    """建立並啟動伺服器，阻塞到伺服器終止為止。

    ``listen`` 為 ``host:port``；``dev_tools`` 為真時另註冊 ``WorkbenchService``
    （見 ``create_server``）；``ocr`` 由 ``ocr_from_env`` 建立。
    """
    server = await create_server(
        dev_tools,
        ocr=ocr.engine,
        ocr_error=ocr.error,
        test_split_roots=roots_from_env(os.environ),
        catalog=catalog,
        catalog_error=catalog_error,
        vlm=vlm,
        vlm_error=vlm_error,
        portion_store=portion_store,
    )
    # 不使用 TLS；預設只監聽本機回送位址，呼叫端為 Go 主伺服器（ADR 0003）
    server.add_insecure_port(listen)
    await server.start()
    logger.info("gRPC 服務已啟動 %s（開發工具：%s）", listen, "開" if dev_tools else "關")
    try:
        await server.wait_for_termination()
    # 正常終止或協程被取消（Ctrl+C 時 asyncio.run 會取消此協程）都會先停止伺服器，
    # 進行中的 RPC 最多再給 2 秒收尾，之後強制結束
    finally:
        await server.stop(grace=2)


def _is_loopback_listen(listen: str) -> bool:
    """回報 ``host:port`` 的主機部分是否為本機回送位址（127.0.0.1、localhost、::1）。"""
    host = listen.strip()
    if host.startswith("["):
        end = host.find("]")
        host = host[1:end] if end != -1 else host
    elif ":" in host:
        host = host.rsplit(":", 1)[0]
    return host.lower() in {"127.0.0.1", "localhost", "::1"}


def main() -> None:
    """讀取環境變數（見模組說明）並啟動服務；Ctrl+C 時安靜結束，不印 traceback。"""
    logging.basicConfig(level=logging.INFO, format="%(asctime)s %(levelname)s %(name)s %(message)s")
    listen = os.environ.get("AI_GRPC_LISTEN", "127.0.0.1:50051")
    # 必須明確等於 "1" 才開啟（"true" 等其他值都視為關閉）：開發工具會讀取本機檔案，
    # 寧可漏開也不要誤開
    dev_tools = os.environ.get("WORKBENCH_DEV_TOOLS") == "1"
    if (
        dev_tools
        and not _is_loopback_listen(listen)
        and os.environ.get("WORKBENCH_ALLOW_REMOTE_DEV") != "1"
    ):
        raise SystemExit(
            f"拒絕啟動：WORKBENCH_DEV_TOOLS=1 不可監聽非本機位址（{listen}）；"
            "請改用 127.0.0.1，或在確認環境安全時另設 WORKBENCH_ALLOW_REMOTE_DEV=1"
        )
    ocr = ocr_from_env(os.environ)
    catalog, catalog_error = catalog_from_env(os.environ)
    portion_store = portion_store_from_env(os.environ)
    vlm, vlm_error = vlm_from_env(os.environ)
    if vlm is None:
        logger.info("VLM 辨識未啟用：%s", vlm_error)
    try:
        with contextlib.suppress(KeyboardInterrupt):
            asyncio.run(
                serve(
                    listen,
                    dev_tools,
                    ocr,
                    catalog,
                    catalog_error,
                    vlm,
                    vlm_error,
                    portion_store=portion_store,
                )
            )
    finally:
        ocr.close()
        from dietai.server.label import OCR_EXECUTOR

        OCR_EXECUTOR.shutdown(wait=False)
        LLM_EXECUTOR.shutdown(wait=False)


if __name__ == "__main__":
    main()
