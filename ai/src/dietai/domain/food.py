"""食物清單（模組三）的資料契約：品項、每 100 營養值、讀取介面與別名正規化。

欄位與資料庫 view ``ai_food_items_v1``、``ai_food_aliases_v1`` 一一對應（任務書
``docs/tasks/m3-product-db.md`` 第 3.2 節）。模組四、五只依賴本檔的 ``FoodCatalog`` 介面；
實作在 ``dietai.adapters.db``（記憶體假實作 ``InMemoryCatalog``，之後加上讀 view 的正式實作）。

數值一律是 ``Decimal``，不經浮點數；``None`` 表示資料來源沒有這個值，**不是 0**
（任務書第 2.3 節）。
"""

import unicodedata
from collections.abc import Sequence
from decimal import Decimal
from typing import Literal, Protocol
from uuid import UUID

from pydantic import BaseModel, ConfigDict, Field, model_validator

ItemKind = Literal["product", "food"]
"""``product``＝包裝產品（``products``）；``food``＝食藥署食物（``foods``）。"""

Unit = Literal["g", "ml"]

Per100Source = Literal["label", "derived_from_serving", "fda_tw"]
"""每 100 營養值的來源：標示的每 100 欄、由每份欄換算、食藥署資料。"""

FoodDataCategory = Literal["sample_basic", "sample_average"]
"""食藥署食物的資料類別：``sample_basic``＝樣品基本資料、``sample_average``＝樣品平均值。"""

NUTRIENT_FIELDS = (
    "energy_kcal",
    "protein_g",
    "fat_g",
    "saturated_fat_g",
    "trans_fat_g",
    "carbohydrate_g",
    "sugar_g",
    "sodium_mg",
)
"""台灣營養標示的八項必要欄位，順序與資料表相同。"""


class Per100Nutrients(BaseModel):
    """每 100 公克（或毫升，見 ``FoodItem.unit``）的八項營養素。

    單位：熱量 kcal、鈉 mg，其餘公克。
    """

    model_config = ConfigDict(frozen=True, extra="forbid")

    energy_kcal: Decimal | None = Field(default=None, ge=0)
    protein_g: Decimal | None = Field(default=None, ge=0)
    fat_g: Decimal | None = Field(default=None, ge=0)
    saturated_fat_g: Decimal | None = Field(default=None, ge=0)
    trans_fat_g: Decimal | None = Field(default=None, ge=0)
    carbohydrate_g: Decimal | None = Field(default=None, ge=0)
    sugar_g: Decimal | None = Field(default=None, ge=0)
    sodium_mg: Decimal | None = Field(default=None, ge=0)

    def missing(self) -> tuple[str, ...]:
        """沒有值的欄位名稱（依 ``NUTRIENT_FIELDS`` 的順序）。"""
        return tuple(f for f in NUTRIENT_FIELDS if getattr(self, f) is None)


class FoodItem(BaseModel):
    """食物清單中的一個品項：``(kind, id)`` 唯一識別。

    - 產品：``gtin`` 必填；``category`` 為 ``None``；沒有可用的標示時 ``per_100_source``
      為 ``None``、八項皆為 ``None``；``derived_from_serving`` 須有 ``serving_size``。
    - 食物：``unit`` 一律 ``g``、``per_100_source`` 一律 ``fda_tw``；沒有 ``brand``、``gtin``。
    - ``aliases`` 是別名原樣；比對時以 ``normalize_alias`` 正規化。產品的品名與品牌不在其中。
    """

    model_config = ConfigDict(frozen=True, extra="forbid")

    kind: ItemKind
    id: UUID
    name: str = Field(min_length=1)
    name_en: str | None = Field(default=None, min_length=1)
    brand: str | None = None
    category: str | None = None
    data_category: FoodDataCategory | None = None
    gtin: str | None = Field(default=None, pattern=r"^[0-9]{14}$")
    unit: Unit
    serving_size: Decimal | None = Field(default=None, gt=0)
    refuse_rate: Decimal | None = Field(default=None, ge=0, le=100)
    per_100: Per100Nutrients = Per100Nutrients()
    per_100_source: Per100Source | None = None
    aliases: tuple[str, ...] = ()

    @model_validator(mode="after")
    def _check_kind(self) -> "FoodItem":
        if self.kind == "food":
            if self.brand is not None or self.gtin is not None:
                raise ValueError("食物（food）沒有 brand、gtin")
            if self.unit != "g" or self.per_100_source != "fda_tw":
                raise ValueError("食物（food）的 unit 須為 g、per_100_source 須為 fda_tw")
        else:
            if self.gtin is None:
                raise ValueError("產品（product）須有 gtin")
            if self.category is not None:
                raise ValueError("產品（product）沒有 category")
            if (
                self.name_en is not None
                or self.refuse_rate is not None
                or self.data_category is not None
            ):
                raise ValueError("產品（product）沒有 name_en、refuse_rate、data_category")
            if self.per_100_source == "fda_tw":
                raise ValueError("產品（product）的 per_100_source 不可為 fda_tw")
            if self.per_100_source == "derived_from_serving" and self.serving_size is None:
                raise ValueError("由每份換算（derived_from_serving）須有 serving_size")
            if self.per_100_source is None and len(self.per_100.missing()) < len(NUTRIENT_FIELDS):
                raise ValueError("沒有可用的標示（per_100_source 為 None）時八項須皆為空")
        return self


class FoodCatalog(Protocol):
    """讀取食物清單（唯讀）。正式實作讀資料庫 view；測試與開發用 ``InMemoryCatalog``。"""

    def items(self) -> Sequence[FoodItem]:
        """全部目前有效的品項（被取代的營養標示、食藥署舊版資料不在其中）。"""
        ...

    def get(self, kind: ItemKind, id: UUID) -> FoodItem | None:
        """以 ``(kind, id)`` 取一個品項；找不到回傳 ``None``。"""
        ...


# 正規化時刪除的空白：Unicode Zs 類別加上這些控制字元。明列而不用 str.isspace()，
# 讓 Go 版（product.NormalizeAlias）能逐字對應；兩邊共用 testdata/food_alias_normalize.json。
_EXTRA_SPACES = frozenset("\t\n\v\f\r\u0085\u2028\u2029")


def normalize_alias(text: str) -> str:
    """別名正規化（任務書第 10 節 M3-D6）：NFKC → ASCII 英文轉小寫 → 刪除所有空白。

    不做簡繁轉換，不刪標點。NFKC 會把全形英數與全形空白轉成半形，因此「ＣＯＣＡ　可樂」
    與「coca可樂」相同。只轉 A–Z，避免 Python 與 Go 的 Unicode 大小寫規則不一致。
    """
    out = []
    for ch in unicodedata.normalize("NFKC", text):
        if ch in _EXTRA_SPACES or unicodedata.category(ch) == "Zs":
            continue
        out.append(ch.lower() if "A" <= ch <= "Z" else ch)
    return "".join(out)
