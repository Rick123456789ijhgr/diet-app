"""LiteLLM 轉接實作：以統一介面呼叫各家 VLM（OpenAI、Gemini、Anthropic 等）。

API 金鑰只透過環境變數由 LiteLLM 讀取，本專案不將金鑰寫入程式碼或傳遞至 APP／Go。
"""

from __future__ import annotations

import base64
import logging
from typing import Any

from dietai.domain.recognition import (
    VlmRequest,
    VlmResponse,
    parse_vlm_items_json,
)

logger = logging.getLogger(__name__)


class VlmError(RuntimeError):
    """VLM 呼叫或回應解析失敗。``reason`` 為機器可讀錯誤代碼，供 gRPC 層轉譯。"""

    def __init__(self, message: str, *, reason: str = "VLM_CALL_FAILED") -> None:
        super().__init__(message)
        self.reason = reason


class LiteLlmVlmClient:
    """以 ``litellm.completion`` 實作的 ``VlmClient``。"""

    def __init__(
        self,
        model: str,
        *,
        api_key: str | None = None,
        api_base: str | None = None,
        timeout_seconds: float = 30.0,
        extra_kwargs: dict[str, Any] | None = None,
    ) -> None:
        if not model.strip():
            raise ValueError("model 不可為空")
        if timeout_seconds <= 0:
            raise ValueError("timeout_seconds 必須大於 0")
        self._model = model.strip()
        self._api_key = api_key.strip() if api_key and api_key.strip() else None
        self._api_base = api_base.strip() if api_base and api_base.strip() else None
        self._timeout_seconds = timeout_seconds
        self._extra_kwargs = dict(extra_kwargs) if extra_kwargs is not None else {}

    @property
    def model_name(self) -> str:
        return self._model

    def recognize(self, request: VlmRequest) -> VlmResponse:
        try:
            import litellm
        except ImportError as exc:  # pragma: no cover - 需未安裝 litellm 才觸發
            raise VlmError(
                "尚未安裝 litellm，請執行 pip install -e '.[llm]'",
                reason="VLM_DEPENDENCY_MISSING",
            ) from exc

        b64 = base64.b64encode(request.image_jpeg).decode("ascii")
        messages: list[dict[str, Any]] = []
        if request.system_prompt:
            messages.append({"role": "system", "content": request.system_prompt})
        messages.append(
            {
                "role": "user",
                "content": [
                    {"type": "text", "text": request.prompt},
                    {
                        "type": "image_url",
                        "image_url": {"url": f"data:image/jpeg;base64,{b64}"},
                    },
                ],
            }
        )

        kwargs: dict[str, Any] = {
            "model": self._model,
            "messages": messages,
            "temperature": request.temperature,
            "max_tokens": request.max_tokens,
            "timeout": self._timeout_seconds,
            "response_format": {"type": "json_object"},
            **self._extra_kwargs,
        }
        if self._api_key is not None:
            kwargs["api_key"] = self._api_key
        if self._api_base is not None:
            kwargs["api_base"] = self._api_base
        if request.seed is not None:
            kwargs["seed"] = request.seed

        try:
            raw_resp = litellm.completion(**kwargs)
        except Exception as exc:
            detail = str(exc)
            if self._api_key:
                detail = detail.replace(self._api_key, "***")
            logger.warning(
                "VLM 呼叫失敗（model=%s, err_type=%s）: %s",
                self._model,
                type(exc).__name__,
                detail,
            )
            raise VlmError(
                "呼叫外部辨識模型失敗，請稍後再試",
                reason="VLM_CALL_FAILED",
            ) from exc

        raw_text = _extract_message_content(raw_resp)
        try:
            items = parse_vlm_items_json(raw_text)
        except ValueError as exc:
            raise VlmError(f"解析 VLM 回應失敗：{exc}", reason="VLM_INVALID_RESPONSE") from exc

        prompt_tokens, completion_tokens = _extract_usage(raw_resp)
        return VlmResponse(
            items=items,
            model=self._model,
            prompt_version=request.prompt_version,
            raw_text=raw_text,
            usage_prompt_tokens=prompt_tokens,
            usage_completion_tokens=completion_tokens,
        )


def _extract_message_content(response: Any) -> str:
    """從 LiteLLM 回應物件取出 assistant 文字內容。"""
    choices = getattr(response, "choices", None)
    if not choices:
        raise VlmError("VLM 回應缺少 choices", reason="VLM_INVALID_RESPONSE")
    message = getattr(choices[0], "message", None)
    content = getattr(message, "content", None)
    if isinstance(content, str):
        return content
    if isinstance(content, list):
        parts = [
            p.get("text", "")
            for p in content
            if isinstance(p, dict) and isinstance(p.get("text"), str)
        ]
        return "".join(parts)
    raise VlmError("VLM 回應的 message.content 格式不支援", reason="VLM_INVALID_RESPONSE")


def _extract_usage(response: Any) -> tuple[int | None, int | None]:
    """取出 token 使用量；若供應商未提供則回傳 (None, None)。"""
    usage = getattr(response, "usage", None)
    if usage is None:
        return None, None
    pt = getattr(usage, "prompt_tokens", None)
    ct = getattr(usage, "completion_tokens", None)
    return (
        int(pt) if isinstance(pt, int) and pt >= 0 else None,
        int(ct) if isinstance(ct, int) and ct >= 0 else None,
    )
