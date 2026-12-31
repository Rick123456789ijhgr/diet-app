"""設定 dataclass 的覆寫驗證（工作台與實驗共用）。

驗證分兩層：這裡只擋「結構」錯誤（不是物件、未知欄位、純量型別不符），數值範圍與欄位間
的關係一律交給各設定類別的 ``__post_init__``，讓程式、研究腳本與工作台共用同一套檢查。
錯誤統一成 ``ConfigError``，``server.rpc`` 再轉成 ``INVALID_CONFIG``（附欄位名稱）。
"""

from __future__ import annotations

import json
import re
from dataclasses import fields, is_dataclass
from typing import Any, TypeVar, cast, get_type_hints

# 讓 config_from_override 的回傳型別跟著傳入的設定類別
C = TypeVar("C")


class ConfigError(ValueError):
    """設定覆寫不合法；``field`` 為出錯的欄位名稱（無法歸到單一欄位時為 ``None``）。"""

    def __init__(self, message: str, field: str | None = None) -> None:
        super().__init__(message)
        self.field = field


# 純量欄位接受的 JSON 型別；bool 是 int 的子類別，須另外排除
_SCALAR_TYPES: dict[str, tuple[type, ...]] = {
    "int": (int,),
    "float": (int, float),
    "bool": (bool,),
}


def config_from_override(cls: type[C], override: str | dict[str, Any] | None) -> C:
    """由「只含與預設值不同欄位」的 JSON（或已解析的字典）建立設定。

    檢查未知欄位與純量欄位的型別（float 欄位接受整數並轉成 float），其餘數值檢查
    交給設定類別的 ``__post_init__``。任何錯誤都丟 ``ConfigError``，並盡量附上欄位名稱。
    """
    if override is None or override == "":
        values: Any = {}
    elif isinstance(override, str):
        try:
            values = json.loads(override)
        except json.JSONDecodeError as exc:
            raise ConfigError(f"設定 JSON 無法解析：{exc}") from exc
    else:
        values = override
    if not isinstance(values, dict):
        raise ConfigError(f"{cls.__name__} 的設定必須是 JSON 物件")

    hints = get_type_hints(cls)
    known = {f.name for f in fields(cls)}  # type: ignore[arg-type]
    checked: dict[str, Any] = {}
    for name, value in values.items():
        if name not in known:
            raise ConfigError(f"{cls.__name__} 沒有欄位 {name}", name)
        type_name = getattr(hints[name], "__name__", "")
        allowed = _SCALAR_TYPES.get(type_name)
        if allowed is not None:
            if isinstance(value, bool) and type_name != "bool" or not isinstance(value, allowed):
                raise ConfigError(f"{name} 必須是 {type_name}，收到 {value!r}", name)
            if type_name == "float":
                value = float(cast(float, value))
        hint = hints[name]
        if isinstance(hint, type) and is_dataclass(hint):
            if not isinstance(value, dict):
                raise ConfigError(f"{name} 必須是 JSON 物件，收到 {value!r}", name)
            try:
                value = config_from_override(hint, value)
            except ConfigError as exc:
                inner = f"{name}.{exc.field}" if exc.field else name
                raise ConfigError(f"{name}：{exc}", inner) from exc
        checked[name] = value
    try:
        return cls(**checked)
    except (TypeError, ValueError) as exc:
        field = next(iter(checked)) if len(checked) == 1 else _field_in(str(exc), checked)
        raise ConfigError(str(exc), field) from exc


def _field_in(message: str, values: dict[str, Any]) -> str | None:
    """在錯誤訊息中找最早出現的覆寫欄位名稱；找不到回傳 ``None``。"""
    best: tuple[int, str] | None = None
    for name in values:
        m = re.search(rf"(?<![A-Za-z0-9_]){re.escape(name)}(?![A-Za-z0-9_])", message)
        if m and (best is None or m.start() < best[0]):
            best = (m.start(), name)
    return best[1] if best else None
