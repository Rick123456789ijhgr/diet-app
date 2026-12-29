"""LLM／VLM 外部轉接器（LiteLLM 實作、快取包裝、環境變數工廠、測試用 Fake）。"""

from dietai.adapters.llm.cache import CACHE_VERSION, CachedVlmClient, build_vlm_cache_key
from dietai.adapters.llm.factory import DEFAULT_LLM_TIMEOUT, vlm_from_env
from dietai.adapters.llm.fake import FakeVlmClient
from dietai.adapters.llm.litellm_client import LiteLlmVlmClient, VlmError

__all__ = [
    "CACHE_VERSION",
    "DEFAULT_LLM_TIMEOUT",
    "CachedVlmClient",
    "FakeVlmClient",
    "LiteLlmVlmClient",
    "VlmError",
    "build_vlm_cache_key",
    "vlm_from_env",
]
