"""測試與離線開發用的假 VLM 實作（不呼叫真實網路或 LLM）。"""

from __future__ import annotations

from collections.abc import Callable, Sequence

from dietai.domain.recognition import VlmDetectedItem, VlmRequest, VlmResponse


class FakeVlmClient:
    """可重現的假 ``VlmClient``。

    支援三種設定方式（擇一）：
    1. ``handler``：自訂函式 ``(VlmRequest) -> VlmResponse``。
    2. ``responses``：依序回傳的 ``VlmResponse`` 序列（超過長度時重複最後一筆，
       便於自我一致性測試）。
    3. ``items``：每次固定回傳同一組 ``VlmDetectedItem``。
    """

    def __init__(
        self,
        *,
        model_name: str = "fake/vlm-v1",
        items: Sequence[VlmDetectedItem] | None = None,
        responses: Sequence[VlmResponse] | None = None,
        handler: Callable[[VlmRequest], VlmResponse] | None = None,
    ) -> None:
        self._model_name = model_name
        self._items = tuple(items) if items is not None else ()
        self._responses = tuple(responses) if responses is not None else ()
        self._handler = handler
        self.calls: list[VlmRequest] = []

    @property
    def model_name(self) -> str:
        return self._model_name

    def recognize(self, request: VlmRequest) -> VlmResponse:
        call_index = len(self.calls)
        self.calls.append(request)

        if self._handler is not None:
            return self._handler(request)

        if self._responses:
            idx = min(call_index, len(self._responses) - 1)
            return self._responses[idx]

        return VlmResponse(
            items=self._items,
            model=self._model_name,
            prompt_version=request.prompt_version,
            raw_text="{}",
        )
