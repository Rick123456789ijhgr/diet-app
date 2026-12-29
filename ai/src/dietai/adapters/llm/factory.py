"""由環境變數（``.env``）組裝 VLM 客戶端與快取層。

環境變數（只由 ``ai`` 服務讀取，見根目錄 ``.env.example`` 與規則 6）：
- ``LLM_MODEL``：LiteLLM 模型名稱（如 ``gemini/gemini-2.5-flash``、``openai/gpt-4o-mini``）；
  設為空或 ``off`` 時停用。
- ``LLM_API_KEY``：對應供應商的 API 金鑰（可選；若改設 ``GEMINI_API_KEY``／``OPENAI_API_KEY``
  或自建 ``LLM_API_BASE`` 亦可）。
- ``LLM_API_BASE``：選用，自訂 OpenAI 相容端點（例如本地 vLLM／Ollama）。
- ``AI_LLM_TIMEOUT``：單次 VLM 呼叫逾時秒數，預設 30。
- ``AI_LLM_CACHE_DIR``：VLM 快取資料夾，預設為系統暫存資料夾下的 ``dietai-vlm``。
"""

from __future__ import annotations

import logging
import math
import tempfile
from collections.abc import Mapping
from pathlib import Path

from dietai.adapters.cache import FileCache
from dietai.adapters.llm.cache import CachedVlmClient
from dietai.adapters.llm.litellm_client import LiteLlmVlmClient
from dietai.domain.recognition import VlmClient

logger = logging.getLogger(__name__)

DEFAULT_LLM_TIMEOUT = 30.0
_PROVIDER_KEY_ENVS = ("OPENAI_API_KEY", "GEMINI_API_KEY", "ANTHROPIC_API_KEY")


def _positive_seconds(env: Mapping[str, str], key: str, default: float) -> float:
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


def vlm_from_env(env: Mapping[str, str]) -> tuple[VlmClient | None, str]:
    """依環境變數建立帶 ``FileCache`` 的 ``VlmClient``；未設定時回傳 ``(None, 原因)``。"""
    model = env.get("LLM_MODEL", "").strip()
    if not model or model.lower() == "off":
        return None, "未設定 LLM_MODEL（請於 .env 填入模型名稱，例如 gemini/gemini-2.5-flash）"

    api_key = env.get("LLM_API_KEY", "").strip() or None
    api_base = env.get("LLM_API_BASE", "").strip() or None
    has_provider_key = any(env.get(k, "").strip() for k in _PROVIDER_KEY_ENVS)
    if api_key is None and api_base is None and not has_provider_key:
        return None, "未設定 LLM_API_KEY（請於 .env 填入 API 金鑰）"

    timeout = _positive_seconds(env, "AI_LLM_TIMEOUT", DEFAULT_LLM_TIMEOUT)
    cache_dir = env.get("AI_LLM_CACHE_DIR", "").strip() or str(
        Path(tempfile.gettempdir()) / "dietai-vlm"
    )
    raw = LiteLlmVlmClient(
        model,
        api_key=api_key,
        api_base=api_base,
        timeout_seconds=timeout,
    )
    logger.info("VLM 客戶端：%s（快取 %s）", raw.model_name, cache_dir)
    return CachedVlmClient(raw, FileCache(cache_dir)), ""
