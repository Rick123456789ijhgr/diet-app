"""食物辨識（模組四）的資料契約與 VLM 轉接介面。

本檔只定義純資料模型與 ``VlmClient`` Protocol，不依賴任何外部 LLM 套件或網路。

不可違反的規則（見根目錄 CLAUDE.md）：
- **數字由程式決定**：``VlmDetectedItem`` 刻意不包含任何熱量或營養素欄位。
  即使外部 LLM 在 JSON 中回傳 ``calories`` 等欄位，``parse_vlm_items_json`` 也會明確剝離丟棄；
  營養數值一律由模組三資料庫與確定性程式計算。
"""

from __future__ import annotations

import hashlib
import json
import re
from decimal import Decimal, InvalidOperation
from enum import StrEnum
from typing import Any, Protocol, runtime_checkable

from pydantic import BaseModel, ConfigDict, Field


class RecognitionWarning(StrEnum):
    """模組四辨識與校正流程的警告代碼（維持英文大寫，與 PreprocessWarning 一致）。"""

    NO_FOOD_DETECTED = "NO_FOOD_DETECTED"
    LOW_CONFIDENCE = "LOW_CONFIDENCE"
    UNMATCHED_FOOD = "UNMATCHED_FOOD"
    MISSING_NUTRIENTS = "MISSING_NUTRIENTS"
    PORTION_UNCERTAIN = "PORTION_UNCERTAIN"
    VLM_PARSE_FALLBACK = "VLM_PARSE_FALLBACK"


class VlmDetectedItem(BaseModel):
    """VLM 單次辨識出的一道食物（不含任何營養素或熱量欄位）。

    ``estimated_grams`` 僅作為份量估計初值，後續會經自我一致性彙整與統計校正，
    並交由使用者確認；營養素則一律由資料庫查表計算。
    """

    model_config = ConfigDict(frozen=True, extra="forbid")

    name: str = Field(min_length=1)
    estimated_grams: Decimal | None = Field(default=None, gt=0)
    confidence: float = Field(default=0.5, ge=0.0, le=1.0)
    matched_candidate_index: int | None = Field(default=None, ge=0)
    notes: str | None = None


class VlmRequest(BaseModel):
    """送往 VLM 的單次辨識請求。"""

    model_config = ConfigDict(frozen=True, extra="forbid")

    image_jpeg: bytes = Field(min_length=1)
    prompt: str = Field(min_length=1)
    prompt_version: str = Field(min_length=1)
    system_prompt: str | None = None
    temperature: float = Field(default=0.0, ge=0.0, le=2.0)
    seed: int | None = None
    max_tokens: int = Field(default=1024, ge=64, le=8192)

    def image_sha256(self) -> str:
        """回傳輸入 JPEG 位元組的 sha256 十六進位字串，供快取鍵使用。"""
        return hashlib.sha256(self.image_jpeg).hexdigest()


class VlmResponse(BaseModel):
    """VLM 單次辨識的結構化回應。"""

    model_config = ConfigDict(frozen=True, extra="forbid")

    items: tuple[VlmDetectedItem, ...] = ()
    model: str = Field(min_length=1)
    prompt_version: str = Field(min_length=1)
    raw_text: str = ""
    usage_prompt_tokens: int | None = Field(default=None, ge=0)
    usage_completion_tokens: int | None = Field(default=None, ge=0)


@runtime_checkable
class VlmClient(Protocol):
    """VLM 辨識客戶端介面；核心邏輯只依賴此 Protocol，不直接 import 廠商套件。"""

    @property
    def model_name(self) -> str:
        """模型識別名稱（含版本或供應商前綴），供快取鍵與紀錄使用。"""
        ...

    def recognize(self, request: VlmRequest) -> VlmResponse:
        """對一張食物照片執行單次 VLM 辨識並回傳驗證後的結構化結果。"""
        ...


_CODE_FENCE_RE = re.compile(r"```(?:json)?\s*(.*?)\s*```", re.DOTALL | re.IGNORECASE)


def _extract_json_text(raw_text: str) -> str:
    """從 VLM 回應中擷取 JSON 本文（移除常見的 markdown code fence）。"""
    text = raw_text.strip()
    match = _CODE_FENCE_RE.search(text)
    if match is not None:
        return match.group(1).strip()
    return text


def _parse_optional_grams(value: Any) -> Decimal | None:
    """將份量克數安全轉為正 Decimal；空值、無效或非正數回傳 None。"""
    if value is None or isinstance(value, bool):
        return None
    try:
        dec = Decimal(str(value).strip())
    except InvalidOperation:
        return None
    if not dec.is_finite() or dec <= 0:
        return None
    return dec


def _parse_confidence(value: Any) -> float:
    """將信心分數安全轉為 [0, 1] 浮點數；缺值時回傳預設 0.5。"""
    if value is None or isinstance(value, bool):
        return 0.5
    try:
        val = float(value)
    except (TypeError, ValueError):
        return 0.5
    if val != val:  # NaN
        return 0.5
    return max(0.0, min(1.0, val))


def _parse_optional_index(value: Any) -> int | None:
    """將候選索引轉為非負整數；缺值或無效回傳 None。"""
    if value is None or isinstance(value, bool):
        return None
    try:
        idx = int(value)
    except (TypeError, ValueError):
        return None
    return idx if idx >= 0 else None


def parse_vlm_items_json(raw_text: str) -> tuple[VlmDetectedItem, ...]:
    """將 VLM 回傳的 JSON 文字解析並驗證為 ``VlmDetectedItem`` 序列。

    接受 ``{"items": [...]}`` 或直接為 ``[...]``。
    僅擷取白名單欄位（``name``、``estimated_grams``、``confidence``、
    ``matched_candidate_index``、``notes``），主動丟棄 LLM 額外輸出的熱量或營養素欄位。
    """
    cleaned = _extract_json_text(raw_text)
    if not cleaned:
        raise ValueError("VLM 回應內容為空")

    try:
        payload = json.loads(cleaned)
    except json.JSONDecodeError as exc:
        raise ValueError(f"VLM 回應不是合法的 JSON：{exc}") from exc

    if isinstance(payload, dict):
        raw_items = payload.get("items")
        if not isinstance(raw_items, list):
            raise ValueError("VLM 回應 JSON 物件缺少 items 陣列")
    elif isinstance(payload, list):
        raw_items = payload
    else:
        raise ValueError("VLM 回應 JSON 必須是物件或陣列")

    items: list[VlmDetectedItem] = []
    for i, entry in enumerate(raw_items):
        if not isinstance(entry, dict):
            raise ValueError(f"items[{i}] 必須是 JSON 物件")
        raw_name = entry.get("name")
        if not isinstance(raw_name, str) or not raw_name.strip():
            raise ValueError(f"items[{i}] 缺少有效的 name 字串")
        notes_raw = entry.get("notes")
        notes = notes_raw.strip() if isinstance(notes_raw, str) and notes_raw.strip() else None
        items.append(
            VlmDetectedItem(
                name=raw_name.strip(),
                estimated_grams=_parse_optional_grams(entry.get("estimated_grams")),
                confidence=_parse_confidence(entry.get("confidence")),
                matched_candidate_index=_parse_optional_index(entry.get("matched_candidate_index")),
                notes=notes,
            )
        )
    return tuple(items)
