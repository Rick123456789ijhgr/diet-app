"""記憶體中的食物清單：``FoodCatalog`` 的假實作，供測試與開發使用。"""

from collections.abc import Iterable, Sequence
from importlib import resources
from pathlib import Path
from typing import TYPE_CHECKING
from uuid import UUID

from pydantic import BaseModel, ConfigDict

from dietai.domain.food import FoodItem, ItemKind

if TYPE_CHECKING:
    from dietai.domain.food import FoodCatalog

SAMPLE_FILE = "sample_catalog.json"


class CatalogFile(BaseModel):
    """食物清單 JSON 檔的格式：``{"note": "...", "items": [FoodItem, ...]}``；數值寫成字串。"""

    model_config = ConfigDict(extra="forbid")

    note: str = ""
    items: list[FoodItem]


class InMemoryCatalog:
    """以給定的品項建立的唯讀食物清單；``(kind, id)`` 重複時拒絕。"""

    def __init__(self, items: Iterable[FoodItem]) -> None:
        self._items = tuple(items)
        self._index: dict[tuple[ItemKind, UUID], FoodItem] = {}
        for item in self._items:
            key = (item.kind, item.id)
            if key in self._index:
                raise ValueError(f"品項重複：{item.kind} {item.id}")
            self._index[key] = item

    @classmethod
    def from_json(cls, path: str | Path) -> "InMemoryCatalog":
        """讀取 ``CatalogFile`` 格式的 JSON 檔。"""
        return cls.from_json_text(Path(path).read_text(encoding="utf-8"))

    @classmethod
    def from_json_text(cls, text: str) -> "InMemoryCatalog":
        return cls(CatalogFile.model_validate_json(text).items)

    @classmethod
    def sample(cls) -> "InMemoryCatalog":
        """內附的示範資料（約 20 筆，品名與數值皆為示範，不是真實產品或食藥署原值）。

        涵蓋：標示有每 100 欄的產品、只有每份欄（換算）的產品、毫升產品、沒有可用標示的產品、
        有缺值的食物、有多個別名的食物。
        """
        text = resources.files(__package__).joinpath(SAMPLE_FILE).read_text(encoding="utf-8")
        return cls.from_json_text(text)

    def items(self) -> Sequence[FoodItem]:
        return self._items

    def get(self, kind: ItemKind, id: UUID) -> FoodItem | None:
        return self._index.get((kind, id))


if TYPE_CHECKING:
    _conforms: FoodCatalog = InMemoryCatalog(())
