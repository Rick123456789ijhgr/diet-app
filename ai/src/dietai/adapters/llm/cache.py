"""VLM 呼叫快取：同一模型、提示版本、參數與影像只呼叫外部 LLM 一次。

符合 ai/CLAUDE.md 規定：
- 外部模型（VLM、OCR）一律透過 adapters 中的介面呼叫，並經過快取層。
- 快取鍵包含模型名稱、提示版本與影像雜湊（並納入提示本文與取樣參數，避免不同候選或
  不同 temperature／seed 撞鍵）。
"""

from __future__ import annotations

import hashlib
import logging
import threading

from dietai.adapters import Cache
from dietai.domain.recognition import VlmClient, VlmRequest, VlmResponse

logger = logging.getLogger(__name__)
CACHE_VERSION = "vlm-v1"


def build_vlm_cache_key(model_name: str, request: VlmRequest) -> str:
    """組合 VLM 請求的確定性快取鍵。"""
    prompt_hash = hashlib.sha256(
        f"{request.system_prompt or ''}\x00{request.prompt}".encode()
    ).hexdigest()
    seed_part = "none" if request.seed is None else str(request.seed)
    return (
        f"{CACHE_VERSION}|model={model_name}|pv={request.prompt_version}"
        f"|prompt={prompt_hash}|temp={request.temperature:.4f}"
        f"|seed={seed_part}|max={request.max_tokens}|img={request.image_sha256()}"
    )


class CachedVlmClient:
    """在 ``client`` 外包一層位元組快取，本身也符合 ``VlmClient`` 介面。"""

    def __init__(self, client: VlmClient, cache: Cache) -> None:
        self.client = client
        self.cache = cache
        self._lock = threading.Lock()
        self.hits = 0
        self.misses = 0

    @property
    def model_name(self) -> str:
        return self.client.model_name

    def recognize(self, request: VlmRequest) -> VlmResponse:
        key = build_vlm_cache_key(self.model_name, request)
        raw = self.cache.get(key)
        if raw is not None:
            try:
                response = VlmResponse.model_validate_json(raw.decode("utf-8"))
            except (UnicodeDecodeError, ValueError):
                logger.warning("VLM 快取內容損毀，視為未命中並重新呼叫（key=%s）", key[:48])
            else:
                with self._lock:
                    self.hits += 1
                return response

        with self._lock:
            self.misses += 1
        response = self.client.recognize(request)
        self.cache.set(key, response.model_dump_json().encode("utf-8"))
        return response
