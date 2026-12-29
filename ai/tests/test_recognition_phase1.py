"""模組四 Phase 1 單元測試：資料契約、JSON 白名單解析、Fake／快取／LiteLLM 轉接器。"""

from __future__ import annotations

import base64
import sys
import types
from decimal import Decimal
from pathlib import Path
from typing import Any

import pytest
from pydantic import ValidationError

from dietai.adapters.cache import FileCache
from dietai.adapters.llm import (
    CachedVlmClient,
    FakeVlmClient,
    LiteLlmVlmClient,
    VlmError,
    build_vlm_cache_key,
    vlm_from_env,
)
from dietai.domain.recognition import (
    VlmClient,
    VlmDetectedItem,
    VlmRequest,
    VlmResponse,
    parse_vlm_items_json,
)


class _MemCache:
    """測試用的記憶體快取。"""

    def __init__(self) -> None:
        self.data: dict[str, bytes] = {}

    def get(self, key: str) -> bytes | None:
        return self.data.get(key)

    def set(self, key: str, value: bytes) -> None:
        self.data[key] = value


def _sample_request(**overrides: Any) -> VlmRequest:
    defaults: dict[str, Any] = {
        "image_jpeg": b"\xff\xd8\xff\xe0fake-jpeg-bytes",
        "prompt": "請辨識圖中食物並回傳 JSON",
        "prompt_version": "food-v1",
        "system_prompt": "你是飲食辨識助手",
        "temperature": 0.0,
        "seed": 42,
        "max_tokens": 512,
    }
    defaults.update(overrides)
    return VlmRequest(**defaults)


# ---------------------------------------------------------------- 資料契約


def test_vlm_detected_item_forbids_nutrition_fields() -> None:
    """規則 1：領域模型嚴格禁止 LLM 營養素或熱量欄位。"""
    with pytest.raises(ValidationError):
        VlmDetectedItem(name="白飯", energy_kcal=280)  # type: ignore[call-arg]

    with pytest.raises(ValidationError):
        VlmDetectedItem(name="白飯", estimated_grams=Decimal("-10"))

    with pytest.raises(ValidationError):
        VlmDetectedItem(name="白飯", confidence=1.5)


def test_parse_vlm_items_json_strips_llm_nutrition_numbers() -> None:
    """即使外部 LLM 主動吐出 calories／protein_g，解析時必須丟棄不採用。"""
    raw = """```json
    {
      "items": [
        {
          "name": "  白飯 ",
          "estimated_grams": 200,
          "confidence": 0.92,
          "matched_candidate_index": 0,
          "calories": 9999,
          "protein_g": 88,
          "notes": "一碗白飯"
        },
        {
          "name": "燙青菜",
          "estimated_grams": "120.5",
          "confidence": 0.8
        }
      ]
    }
    ```"""
    items = parse_vlm_items_json(raw)
    assert len(items) == 2
    assert items[0] == VlmDetectedItem(
        name="白飯",
        estimated_grams=Decimal("200"),
        confidence=0.92,
        matched_candidate_index=0,
        notes="一碗白飯",
    )
    assert items[1] == VlmDetectedItem(
        name="燙青菜",
        estimated_grams=Decimal("120.5"),
        confidence=0.8,
    )


def test_parse_vlm_items_json_handles_list_and_invalid_grams() -> None:
    raw = '[{"name": "雞腿便當", "estimated_grams": -5, "confidence": 2.0}]'
    items = parse_vlm_items_json(raw)
    assert len(items) == 1
    assert items[0].name == "雞腿便當"
    assert items[0].estimated_grams is None
    assert items[0].confidence == 1.0


@pytest.mark.parametrize(
    "bad_raw",
    [
        "",
        "not json",
        '{"no_items": []}',
        '{"items": ["not-an-object"]}',
        '{"items": [{"name": "   "}]}',
    ],
)
def test_parse_vlm_items_json_rejects_malformed(bad_raw: str) -> None:
    with pytest.raises(ValueError):
        parse_vlm_items_json(bad_raw)


# ---------------------------------------------------------------- FakeVlmClient


def test_fake_vlm_client_sequences_and_records_calls() -> None:
    r1 = VlmResponse(
        items=(VlmDetectedItem(name="白飯", estimated_grams=Decimal("180")),),
        model="fake/m",
        prompt_version="v1",
    )
    r2 = VlmResponse(
        items=(VlmDetectedItem(name="白飯", estimated_grams=Decimal("200")),),
        model="fake/m",
        prompt_version="v1",
    )
    fake = FakeVlmClient(model_name="fake/m", responses=[r1, r2])
    assert isinstance(fake, VlmClient)

    req = _sample_request()
    assert fake.recognize(req) == r1
    assert fake.recognize(req) == r2
    # 超過序列長度時重複最後一筆
    assert fake.recognize(req) == r2
    assert len(fake.calls) == 3


# ---------------------------------------------------------------- CachedVlmClient


def test_cached_vlm_client_hit_and_miss_dimensions(tmp_path: Path) -> None:
    fake = FakeVlmClient(
        model_name="gemini/gemini-2.5-flash",
        items=[VlmDetectedItem(name="魯肉飯", estimated_grams=Decimal("250"), confidence=0.9)],
    )
    cached = CachedVlmClient(fake, FileCache(tmp_path))
    assert isinstance(cached, VlmClient)
    assert cached.model_name == "gemini/gemini-2.5-flash"

    req = _sample_request()
    first = cached.recognize(req)
    second = cached.recognize(req)
    assert first == second
    assert cached.hits == 1
    assert cached.misses == 1
    assert len(fake.calls) == 1

    # 換影像、換提示版本、換 temperature、換 seed 都必須是不同鍵
    for diff in (
        {"image_jpeg": b"\xff\xd8\xff\xe0other-jpeg"},
        {"prompt_version": "food-v2"},
        {"prompt": "另一段提示詞"},
        {"temperature": 0.7},
        {"seed": 99},
    ):
        cached.recognize(_sample_request(**diff))

    assert cached.misses == 6
    assert len(fake.calls) == 6


def test_cached_vlm_client_model_name_changes_key() -> None:
    req = _sample_request()
    k1 = build_vlm_cache_key("openai/gpt-4o", req)
    k2 = build_vlm_cache_key("gemini/gemini-2.5-flash", req)
    assert k1 != k2


def test_cached_vlm_client_recovers_from_corrupted_cache() -> None:
    mem = _MemCache()
    fake = FakeVlmClient(
        model_name="fake/v1",
        items=[VlmDetectedItem(name="豆漿", estimated_grams=Decimal("300"))],
    )
    cached = CachedVlmClient(fake, mem)
    req = _sample_request()

    key = build_vlm_cache_key(fake.model_name, req)
    mem.set(key, b"{corrupted-json")

    res = cached.recognize(req)
    assert res.items[0].name == "豆漿"
    assert cached.hits == 0
    assert cached.misses == 1
    # 寫回正確內容後第二次呼叫應命中
    cached.recognize(req)
    assert cached.hits == 1


# ---------------------------------------------------------------- LiteLlmVlmClient


def test_litellm_client_builds_multimodal_payload_and_parses_response(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    captured: dict[str, Any] = {}

    def _fake_completion(**kwargs: Any) -> Any:
        captured.update(kwargs)
        msg = types.SimpleNamespace(
            content='{"items": [{"name": "煎蛋", "estimated_grams": 55, "confidence": 0.95}]}'
        )
        return types.SimpleNamespace(
            choices=[types.SimpleNamespace(message=msg)],
            usage=types.SimpleNamespace(prompt_tokens=120, completion_tokens=30),
        )

    fake_module = types.ModuleType("litellm")
    fake_module.completion = _fake_completion  # type: ignore[attr-defined]
    monkeypatch.setitem(sys.modules, "litellm", fake_module)

    client = LiteLlmVlmClient(
        "gemini/gemini-2.5-flash",
        api_key="test-secret-key",
        api_base="https://example.invalid/v1",
        timeout_seconds=15.0,
    )
    req = _sample_request()
    resp = client.recognize(req)

    assert resp.model == "gemini/gemini-2.5-flash"
    assert resp.prompt_version == "food-v1"
    assert resp.usage_prompt_tokens == 120
    assert resp.usage_completion_tokens == 30
    assert len(resp.items) == 1
    assert resp.items[0].name == "煎蛋"
    assert resp.items[0].estimated_grams == Decimal("55")

    assert captured["model"] == "gemini/gemini-2.5-flash"
    assert captured["api_key"] == "test-secret-key"
    assert captured["api_base"] == "https://example.invalid/v1"
    assert captured["temperature"] == 0.0
    assert captured["seed"] == 42
    assert captured["timeout"] == 15.0
    assert captured["response_format"] == {"type": "json_object"}
    user_content = captured["messages"][1]["content"]
    expected_b64 = base64.b64encode(req.image_jpeg).decode("ascii")
    assert user_content[1]["image_url"]["url"] == f"data:image/jpeg;base64,{expected_b64}"


def test_litellm_client_wraps_errors(monkeypatch: pytest.MonkeyPatch) -> None:
    def _boom(**kwargs: Any) -> Any:
        raise RuntimeError("rate limited")

    fake_module = types.ModuleType("litellm")
    fake_module.completion = _boom  # type: ignore[attr-defined]
    monkeypatch.setitem(sys.modules, "litellm", fake_module)

    client = LiteLlmVlmClient("openai/gpt-4o-mini")
    with pytest.raises(VlmError) as exc_info:
        client.recognize(_sample_request())
    assert exc_info.value.reason == "VLM_CALL_FAILED"


# ---------------------------------------------------------------- .env 組裝工廠


def test_vlm_from_env_builds_cached_client_and_handles_missing_vars(tmp_path: Path) -> None:
    client, err = vlm_from_env({})
    assert client is None
    assert "LLM_MODEL" in err

    client, err = vlm_from_env({"LLM_MODEL": "gemini/gemini-2.5-flash"})
    assert client is None
    assert "LLM_API_KEY" in err

    client, err = vlm_from_env(
        {
            "LLM_MODEL": "gemini/gemini-2.5-flash",
            "LLM_API_KEY": "fake-key",
            "AI_LLM_TIMEOUT": "20",
            "AI_LLM_CACHE_DIR": str(tmp_path),
        }
    )
    assert err == ""
    assert isinstance(client, CachedVlmClient)
    assert client.model_name == "gemini/gemini-2.5-flash"
