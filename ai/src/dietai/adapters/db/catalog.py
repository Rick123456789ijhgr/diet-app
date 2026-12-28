"""由 PostgreSQL ``ai_*`` view 唯讀讀取食物清單（模組三 Phase 4）。

遵守根目錄 CLAUDE.md 規則 1、2 與 ``db/CLAUDE.md``：
- 只查詢 ``ai_food_items_v1``、``ai_food_aliases_v1``，不碰實體資料表，也不寫入。
- 連線一律設為唯讀（``read_only = True``）與 ``REPEATABLE READ``，讓品項與別名來自同一個資料庫快照。
- 營養數值保持 ``Decimal``（去掉 SQL 除法尾端多餘的 0），``NULL`` 轉為 ``None``，不經過浮點數。
"""

from __future__ import annotations

import os
from collections.abc import Callable, Sequence
from decimal import Decimal
from types import TracebackType
from typing import TYPE_CHECKING, Any, Protocol
from uuid import UUID

from dietai.domain.food import NUTRIENT_FIELDS, FoodItem, ItemKind, Per100Nutrients

if TYPE_CHECKING:
    from dietai.domain.food import FoodCatalog

_ITEMS_COLUMNS = """
    item_kind, item_id, name, brand, category, gtin, unit, serving_size,
    energy_kcal, protein_g, fat_g, saturated_fat_g,
    trans_fat_g, carbohydrate_g, sugar_g, sodium_mg,
    per_100_source, name_en, refuse_rate, data_category
"""

_SELECT_ALL_ITEMS_SQL = f"""
    SELECT {_ITEMS_COLUMNS}
    FROM ai_food_items_v1
    ORDER BY item_kind, item_id
"""

_SELECT_ONE_ITEM_SQL = f"""
    SELECT {_ITEMS_COLUMNS}
    FROM ai_food_items_v1
    WHERE item_kind = %s AND item_id = %s
"""

_SELECT_ALL_ALIASES_SQL = """
    SELECT item_kind, item_id, alias
    FROM ai_food_aliases_v1
    ORDER BY item_kind, item_id, alias
"""

_SELECT_ONE_ALIASES_SQL = """
    SELECT alias
    FROM ai_food_aliases_v1
    WHERE item_kind = %s AND item_id = %s
    ORDER BY alias
"""


class _CursorLike(Protocol):
    def __enter__(self) -> _CursorLike: ...

    def __exit__(
        self,
        exc_type: type[BaseException] | None,
        exc: BaseException | None,
        tb: TracebackType | None,
    ) -> bool | None: ...

    def execute(self, query: str, params: Sequence[Any] | None = None) -> Any: ...

    def fetchall(self) -> list[tuple[Any, ...]]: ...

    def fetchone(self) -> tuple[Any, ...] | None: ...


class _ConnectionLike(Protocol):
    read_only: bool | None
    isolation_level: Any

    def __enter__(self) -> _ConnectionLike: ...

    def __exit__(
        self,
        exc_type: type[BaseException] | None,
        exc: BaseException | None,
        tb: TracebackType | None,
    ) -> bool | None: ...

    def transaction(self) -> Any: ...

    def cursor(self) -> _CursorLike: ...


ConnectFn = Callable[[str], _ConnectionLike]


def clean_decimal(value: Decimal | None) -> Decimal | None:
    """整理 PostgreSQL ``NUMERIC`` 轉出的 ``Decimal``：去掉小數尾端多餘的 0，不產生科學記號。

    ``None`` 原樣回傳（缺值不是 0）。遇到 ``float`` 或 ``NaN``／``Infinity`` 皆直接拒絕。
    """
    if value is None:
        return None
    if not isinstance(value, Decimal):
        raise TypeError(f"數值欄位須為 Decimal，收到 {type(value).__name__}")
    _, _, exp = value.as_tuple()
    if not isinstance(exp, int):
        raise ValueError(f"數值欄位不可為 NaN 或 Infinity：{value}")
    if value == 0:
        return Decimal(0)
    if exp >= 0:
        return value
    normalized = value.normalize()
    _, _, norm_exp = normalized.as_tuple()
    if isinstance(norm_exp, int) and norm_exp > 0:
        return normalized.quantize(Decimal(1))
    return normalized


def _default_connect(dsn: str) -> _ConnectionLike:
    try:
        import psycopg
    except ImportError as exc:
        raise RuntimeError("PostgresCatalog 需要安裝 psycopg：pip install -e '.[db]'") from exc

    conn = psycopg.connect(dsn, connect_timeout=5, options="-c statement_timeout=10000")
    conn.read_only = True
    conn.isolation_level = psycopg.IsolationLevel.REPEATABLE_READ
    return conn


def _as_uuid(raw: UUID | str) -> UUID:
    if isinstance(raw, UUID):
        return raw
    return UUID(str(raw))


def _row_to_food_item(row: tuple[Any, ...], aliases: Sequence[str]) -> FoodItem:
    (
        kind,
        item_id,
        name,
        brand,
        category,
        gtin,
        unit,
        serving_size,
        *rest,
    ) = row
    nutrient_values = rest[:8]
    per_100_source, name_en, refuse_rate, data_category = rest[8:]
    nutrients = {
        field: clean_decimal(val)
        for field, val in zip(NUTRIENT_FIELDS, nutrient_values, strict=True)
    }
    return FoodItem(
        kind=kind,
        id=_as_uuid(item_id),
        name=name,
        name_en=name_en,
        brand=brand,
        category=category,
        data_category=data_category,
        gtin=gtin,
        unit=unit,
        serving_size=clean_decimal(serving_size),
        refuse_rate=clean_decimal(refuse_rate),
        per_100=Per100Nutrients(**nutrients),
        per_100_source=per_100_source,
        aliases=tuple(aliases),
    )


class PostgresCatalog:
    """以唯讀連線查詢 ``ai_food_items_v1`` 與 ``ai_food_aliases_v1`` 的 ``FoodCatalog`` 正式實作。

    每次呼叫 ``items()`` 或 ``get()`` 會建立連線並在同一個 ``REPEATABLE READ`` 唯讀交易內讀取；
    快取或定期重新載入的時機由呼叫端（模組四、五）決定。
    """

    def __init__(self, dsn: str, *, connect: ConnectFn | None = None) -> None:
        cleaned = dsn.strip()
        if not cleaned:
            raise ValueError("資料庫連線字串（dsn）不可為空")
        self._dsn = cleaned
        self._connect: ConnectFn = connect if connect is not None else _default_connect

    @classmethod
    def from_env(
        cls, env_var: str = "DATABASE_URL", *, connect: ConnectFn | None = None
    ) -> PostgresCatalog:
        """由環境變數（預設 ``DATABASE_URL``）讀取連線字串建立 ``PostgresCatalog``。"""
        dsn = os.environ.get(env_var, "").strip()
        if not dsn:
            raise ValueError(f"未設定環境變數 {env_var}")
        return cls(dsn, connect=connect)

    def items(self) -> tuple[FoodItem, ...]:
        """一次讀取全部目前有效的品項與別名（同一個唯讀快照）。"""
        with self._connect(self._dsn) as conn, conn.transaction(), conn.cursor() as cur:
            cur.execute(_SELECT_ALL_ITEMS_SQL)
            item_rows = cur.fetchall()
            cur.execute(_SELECT_ALL_ALIASES_SQL)
            alias_rows = cur.fetchall()

        aliases_by_key: dict[tuple[str, UUID], list[str]] = {}
        for kind, raw_id, alias in alias_rows:
            aliases_by_key.setdefault((str(kind), _as_uuid(raw_id)), []).append(str(alias))

        return tuple(
            _row_to_food_item(
                row,
                aliases_by_key.get((str(row[0]), _as_uuid(row[1])), ()),
            )
            for row in item_rows
        )

    def get(self, kind: ItemKind, id: UUID) -> FoodItem | None:
        """以 ``(kind, id)`` 查詢單一品項；種類不符或找不到時回傳 ``None``。"""
        if kind not in ("product", "food") or not isinstance(id, UUID):
            return None
        id_param = str(id)
        with self._connect(self._dsn) as conn, conn.transaction(), conn.cursor() as cur:
            cur.execute(_SELECT_ONE_ITEM_SQL, (kind, id_param))
            row = cur.fetchone()
            if row is None:
                return None
            cur.execute(_SELECT_ONE_ALIASES_SQL, (kind, id_param))
            aliases = [str(r[0]) for r in cur.fetchall()]

        return _row_to_food_item(row, aliases)


if TYPE_CHECKING:
    _conforms: FoodCatalog = PostgresCatalog("postgresql://localhost/diet")
