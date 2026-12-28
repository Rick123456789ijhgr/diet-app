"""OCR 結果快取：同一引擎（名稱含版本與設定）對同一張影像只辨識一次。"""

from __future__ import annotations

import hashlib
import inspect
import json
import logging
import threading
from collections.abc import Iterable
from dataclasses import asdict
from pathlib import Path
from typing import Any

import numpy as np

from dietai.adapters import Cache
from dietai.label_parsing.ocr import OcrBox, OcrEngine
from dietai.preprocess.types import Image

logger = logging.getLogger(__name__)
CACHE_VERSION = "ocr-v1"  # 快取內容格式改變時更新，舊的快取自動失效


def image_digest(img: Image) -> str:
    """影像內容的 sha256（含形狀與型別，同樣的像素排成不同形狀不會撞鍵）。"""
    arr = np.ascontiguousarray(img)
    h = hashlib.sha256(f"{arr.shape}|{arr.dtype}|".encode())
    h.update(arr.tobytes())
    return h.hexdigest()


def _unwrap_engine(engine: OcrEngine) -> OcrEngine:
    """剝除 LockedOcr 等包裝層，取得最內層實際辨識引擎以計算轉接器程式碼雜湊。"""
    seen: set[int] = set()
    cur: Any = engine
    while hasattr(cur, "engine") and id(cur) not in seen:
        seen.add(id(cur))
        cur = cur.engine
    return cur  # type: ignore[no-any-return]


def code_digest(engine: OcrEngine) -> str:
    """轉接器程式碼的 sha256 前 12 碼：引擎類別所在的原始檔，加上引擎的 ``code_files``。

    改了轉接器的處理（例如文字框的分行、座標換算）時快取自動失效，不必記得更新
    ``CACHE_VERSION``。``code_files`` 給程式不在同一個檔案的引擎用（PaddleOCR 的子行程）。
    """
    inner = _unwrap_engine(engine)
    files: list[Path] = []
    source = inspect.getsourcefile(type(inner))
    if source is not None:
        files.append(Path(source))
    extra: Iterable[str | Path] = getattr(inner, "code_files", ())
    files.extend(Path(f) for f in extra)
    h = hashlib.sha256()
    for f in files:
        h.update(f.read_bytes())
    return h.hexdigest()[:12]


class CachedOcr:
    """在 ``engine`` 外包一層快取，本身也符合 ``OcrEngine`` 介面。

    快取鍵為（格式版本, ``engine.name``, 轉接器程式碼雜湊, 影像雜湊）；``engine.name`` 須含引擎、
    版本、模型與設定，換了任何一項就是不同的鍵。``hits``／``misses`` 記錄命中次數，供實驗紀錄。
    """

    def __init__(self, engine: OcrEngine, cache: Cache) -> None:
        self.engine = engine
        self.cache = cache
        self.name = engine.name
        self._prefix = f"{CACHE_VERSION}|{engine.name}|code={code_digest(engine)}"
        self._lock = threading.Lock()
        self.hits = 0
        self.misses = 0

    def __call__(self, img: Image) -> list[OcrBox]:
        key = f"{self._prefix}|{image_digest(img)}"
        raw = self.cache.get(key)
        if raw is not None:
            try:
                boxes = [OcrBox(**b) for b in json.loads(raw.decode("utf-8"))]
            except (UnicodeDecodeError, json.JSONDecodeError, TypeError, KeyError, ValueError):
                logger.warning("OCR 快取內容損毀，視為未命中並重新辨識（key=%s）", key[:32])
            else:
                with self._lock:
                    self.hits += 1
                return boxes
        with self._lock:
            self.misses += 1
        boxes = self.engine(img)
        data = json.dumps([asdict(b) for b in boxes], ensure_ascii=False)
        self.cache.set(key, data.encode("utf-8"))
        return boxes
