"""PostgresCatalog 的單元測試與 PostgreSQL 整合測試（模組三 Phase 4）。"""

from __future__ import annotations

import os
import secrets
from collections.abc import Iterator, Sequence
from contextlib import nullcontext
from decimal import Decimal
from pathlib import Path
from typing import Any
from urllib.parse import quote, urlparse, urlunparse
from uuid import UUID

import pytest
from pydantic import ValidationError

from dietai.adapters.db import InMemoryCatalog, PostgresCatalog
from dietai.adapters.db.catalog import clean_decimal
from dietai.domain.food import NUTRIENT_FIELDS, FoodCatalog, FoodItem

REPO_ROOT = Path(__file__).resolve().parents[3]
MIGRATIONS_DIR = REPO_ROOT / "db" / "migrations"
INIT_AI_READER_SQL = REPO_ROOT / "deploy" / "init-ai-reader.sql"

# 與 tests/domain/test_memory_catalog.py 相同的每份原始值，用來寫入 nutrition_facts(per_serving)
# 讓資料庫 view ai_food_items_v1 實際執行 SQL 換算。
PER_SERVING_RAW: dict[str, list[str]] = {
    "00000000-0000-4000-8000-000000000003": [
        "120",
        "2.5",
        "4.5",
        "2.1",
        "0",
        "17.8",
        "1.2",
        "160",
    ],
    "00000000-0000-4000-8000-000000000006": [
        "226",
        "4.5",
        "9.3",
        "4.4",
        "0",
        "31.2",
        "1.6",
        "910",
    ],
    "00000000-0000-4000-8000-000000000008": [
        "110",
        "1.5",
        "0",
        "0",
        "0",
        "26.5",
        "22",
        "10",
    ],
}


# ---------------------------------------------------------------------------
# 單元測試（不需 PostgreSQL）
# ---------------------------------------------------------------------------


class _FakeCursor:
    def __init__(self, script: list[tuple[str, list[tuple[Any, ...]]]]) -> None:
        self._script = script
        self.queries: list[tuple[str, Sequence[Any] | None]] = []
        self._current: list[tuple[Any, ...]] = []

    def __enter__(self) -> _FakeCursor:
        return self

    def __exit__(self, *_: object) -> None:
        return None

    def execute(self, query: str, params: Sequence[Any] | None = None) -> None:
        self.queries.append((query, params))
        if not self._script:
            raise AssertionError(f"未預期的 SQL 查詢：{query}")
        expected_substr, rows = self._script.pop(0)
        assert expected_substr in query
        self._current = list(rows)

    def fetchall(self) -> list[tuple[Any, ...]]:
        return list(self._current)

    def fetchone(self) -> tuple[Any, ...] | None:
        return self._current[0] if self._current else None


class _FakeConnection:
    def __init__(self, script: list[tuple[str, list[tuple[Any, ...]]]]) -> None:
        self.read_only: bool | None = True
        self.isolation_level: Any = None
        self.cursor_obj = _FakeCursor(script)
        self.tx_entered = 0

    def __enter__(self) -> _FakeConnection:
        return self

    def __exit__(self, *_: object) -> None:
        return None

    def transaction(self) -> Any:
        self.tx_entered += 1
        return nullcontext()

    def cursor(self) -> _FakeCursor:
        return self.cursor_obj


def test_clean_decimal() -> None:
    assert clean_decimal(None) is None
    assert str(clean_decimal(Decimal("480.0000000000000000"))) == "480"
    assert str(clean_decimal(Decimal("2.10"))) == "2.1"
    assert str(clean_decimal(Decimal("-0.00"))) == "0"
    assert str(clean_decimal(Decimal("0.015"))) == "0.015"
    assert str(clean_decimal(Decimal("600"))) == "600"

    with pytest.raises(TypeError, match="Decimal"):
        clean_decimal(2.1)  # type: ignore[arg-type]
    for bad in (Decimal("NaN"), Decimal("Infinity"), Decimal("-Infinity")):
        with pytest.raises(ValueError, match="NaN 或 Infinity"):
            clean_decimal(bad)


def test_dsn_and_from_env_validation(monkeypatch: pytest.MonkeyPatch) -> None:
    with pytest.raises(ValueError, match="不可為空"):
        PostgresCatalog("   ")

    monkeypatch.delenv("DATABASE_URL", raising=False)
    with pytest.raises(ValueError, match="DATABASE_URL"):
        PostgresCatalog.from_env()

    monkeypatch.setenv("CUSTOM_DB_URL", "  postgresql://ro@localhost/diet  ")
    cat = PostgresCatalog.from_env("CUSTOM_DB_URL", connect=lambda _: _FakeConnection([]))
    assert isinstance(cat, PostgresCatalog)


def test_items_and_get_with_fake_connection() -> None:
    pid = UUID("00000000-0000-4000-8000-000000000001")
    fid = UUID("00000000-0000-4000-9000-000000000001")
    item_rows: list[tuple[Any, ...]] = [
        (
            "food",
            fid,
            "香蕉",
            None,
            "水果類",
            None,
            "g",
            None,
            Decimal("85.00"),
            Decimal("1.50"),
            Decimal("0.10"),
            None,
            None,
            Decimal("22.10"),
            Decimal("15.60"),
            Decimal("1.00"),
            "fda_tw",
            "Banana",
            Decimal("38.00"),
            "sample_basic",
        ),
        (
            "product",
            pid,
            "蘇打餅乾",
            "示範牌",
            None,
            "00000000000031",
            "g",
            Decimal("25.00"),
            Decimal("480.0000000000000000"),
            Decimal("10.0000000000000000"),
            Decimal("18.0000000000000000"),
            Decimal("8.4000000000000000"),
            Decimal("0.0000000000000000"),
            Decimal("71.2000000000000000"),
            Decimal("4.8000000000000000"),
            Decimal("640.0000000000000000"),
            "derived_from_serving",
            None,
            None,
            None,
        ),
    ]
    alias_rows: list[tuple[Any, ...]] = [
        ("food", str(fid), "芎蕉"),
        ("product", pid, "餅乾"),
    ]
    conn = _FakeConnection(
        [
            ("FROM ai_food_items_v1", item_rows),
            ("FROM ai_food_aliases_v1", alias_rows),
        ]
    )
    catalog: FoodCatalog = PostgresCatalog("postgresql://localhost/diet", connect=lambda _: conn)
    items = catalog.items()
    assert conn.tx_entered == 1
    assert len(items) == 2

    banana, cracker = items
    assert banana.kind == "food" and banana.per_100.trans_fat_g is None
    assert banana.name_en == "Banana" and str(banana.refuse_rate) == "38"
    assert banana.data_category == "sample_basic"
    assert banana.aliases == ("芎蕉",)
    assert cracker.kind == "product" and str(cracker.per_100.energy_kcal) == "480"
    assert cracker.aliases == ("餅乾",)

    # get：命中、找不到、種類不合法
    hit_conn = _FakeConnection(
        [
            ("WHERE item_kind = %s AND item_id = %s", [item_rows[0]]),
            ("FROM ai_food_aliases_v1", [("芎蕉",)]),
        ]
    )
    got = PostgresCatalog("postgresql://localhost/diet", connect=lambda _: hit_conn).get(
        "food", fid
    )
    assert got == banana

    miss_conn = _FakeConnection([("WHERE item_kind = %s AND item_id = %s", [])])
    assert (
        PostgresCatalog("postgresql://localhost/diet", connect=lambda _: miss_conn).get("food", pid)
        is None
    )

    never_conn = _FakeConnection([])
    assert (
        PostgresCatalog("postgresql://localhost/diet", connect=lambda _: never_conn).get(
            "dish",  # type: ignore[arg-type]
            fid,
        )
        is None
    )
    assert never_conn.tx_entered == 0


def test_invalid_view_row_rejected() -> None:
    bad_row: tuple[Any, ...] = (
        "product",
        UUID(int=1),
        "缺條碼產品",
        None,
        None,
        None,  # 產品必須有 14 碼 gtin
        "g",
        None,
        *(None for _ in range(8)),
        None,
        None,
        None,
        None,
    )
    conn = _FakeConnection([("FROM ai_food_items_v1", [bad_row]), ("FROM ai_food_aliases_v1", [])])
    catalog = PostgresCatalog("postgresql://localhost/diet", connect=lambda _: conn)
    with pytest.raises(ValidationError):
        catalog.items()


# ---------------------------------------------------------------------------
# PostgreSQL 整合測試（由 TEST_DATABASE_URL 提供，CI 實際執行）
# ---------------------------------------------------------------------------


def _replace_dsn(
    base_dsn: str, *, dbname: str, user: str | None = None, password: str | None = None
) -> str:
    parsed = urlparse(base_dsn)
    netloc = parsed.netloc
    if user is not None and password is not None:
        host_port = netloc.rsplit("@", 1)[-1]
        netloc = f"{quote(user, safe='')}:{quote(password, safe='')}@{host_port}"
    return urlunparse(parsed._replace(netloc=netloc, path=f"/{dbname}"))


def _seed_sample_and_superseded(conn: Any, sample: InMemoryCatalog) -> UUID:
    """把 InMemoryCatalog.sample() 的 20 筆資料寫入真實資料表，並額外塞入被取代的舊標示與舊食物。

    回傳被取代的舊食物 UUID，供測試確認不會被讀出。
    """
    with conn.cursor() as cur:
        cur.execute(
            "INSERT INTO users (username, password_hash, display_name)"
            " VALUES ('tester', 'x', '測試') RETURNING id"
        )
        row = cur.fetchone()
        assert row is not None
        user_id = row[0]

        for idx, item in enumerate(sample.items(), start=1):
            if item.kind == "product":
                assert item.gtin is not None
                cur.execute(
                    """
                    INSERT INTO products (id, gtin, barcode, name, brand, content_unit,
                                          serving_size, source, created_by)
                    VALUES (%s, %s, %s, %s, %s, %s, %s, 'coldstart', %s)
                    """,
                    (
                        item.id,
                        item.gtin,
                        item.gtin,
                        item.name,
                        item.brand,
                        item.unit,
                        item.serving_size,
                        user_id,
                    ),
                )
                if item.per_100_source == "label":
                    # 先塞一筆已被取代的舊標示，確認 view 只取目前有效版本
                    if idx == 1:
                        cur.execute(
                            """
                            INSERT INTO nutrition_facts (
                                product_id, basis, energy_kcal, protein_g, fat_g,
                                saturated_fat_g, trans_fat_g, carbohydrate_g, sugar_g, sodium_mg,
                                confirmed_by, superseded_at
                            ) VALUES (%s, 'per_100', 999, 99, 99, 9, 0, 99, 9, 999, %s, now())
                            """,
                            (item.id, user_id),
                        )
                    vals = [getattr(item.per_100, f) for f in NUTRIENT_FIELDS]
                    cur.execute(
                        """
                        INSERT INTO nutrition_facts (
                            product_id, basis, energy_kcal, protein_g, fat_g,
                            saturated_fat_g, trans_fat_g, carbohydrate_g, sugar_g, sodium_mg,
                            confirmed_by
                        ) VALUES (%s, 'per_100', %s, %s, %s, %s, %s, %s, %s, %s, %s)
                        """,
                        (item.id, *vals, user_id),
                    )
                elif item.per_100_source == "derived_from_serving":
                    raw_vals = [Decimal(v) for v in PER_SERVING_RAW[str(item.id)]]
                    cur.execute(
                        """
                        INSERT INTO nutrition_facts (
                            product_id, basis, energy_kcal, protein_g, fat_g,
                            saturated_fat_g, trans_fat_g, carbohydrate_g, sugar_g, sodium_mg,
                            confirmed_by
                        ) VALUES (%s, 'per_serving', %s, %s, %s, %s, %s, %s, %s, %s, %s)
                        """,
                        (item.id, *raw_vals, user_id),
                    )

                for alias in item.aliases:
                    cur.execute(
                        """
                        INSERT INTO food_aliases (product_id, alias, normalized, source, created_by)
                        VALUES (%s, %s, %s, 'manual', %s)
                        """,
                        (item.id, alias, alias.lower().replace(" ", ""), user_id),
                    )
            else:
                vals = [getattr(item.per_100, f) for f in NUTRIENT_FIELDS]
                cur.execute(
                    """
                    INSERT INTO foods (
                        id, source, source_code, source_version, name, name_en, category,
                        data_category, refuse_rate,
                        energy_kcal, protein_g, fat_g, saturated_fat_g,
                        trans_fat_g, carbohydrate_g, sugar_g, sodium_mg
                    ) VALUES (
                        %s, 'fda_tw', %s, '2026-10-05', %s, %s, %s,
                        %s, %s,
                        %s, %s, %s, %s, %s, %s, %s, %s
                    )
                    """,
                    (
                        item.id,
                        f"F{idx:04d}",
                        item.name,
                        item.name_en,
                        item.category,
                        item.data_category,
                        item.refuse_rate,
                        *vals,
                    ),
                )
                for alias in item.aliases:
                    cur.execute(
                        """
                        INSERT INTO food_aliases (food_id, alias, normalized, source)
                        VALUES (%s, %s, %s, 'fda_common_name')
                        """,
                        (item.id, alias, alias.lower().replace(" ", "")),
                    )

        # 新增一筆已被取代的舊版白飯與舊別名，確認不會出現在 PostgresCatalog
        old_food_id = UUID("00000000-0000-4000-9000-00000000ffff")
        cur.execute(
            """
            INSERT INTO foods (
                id, source, source_code, source_version, name, energy_kcal, superseded_at
            )
            VALUES (%s, 'fda_tw', 'F0009', '2026-07-01', '舊版白飯', 999, now())
            """,
            (old_food_id,),
        )
        cur.execute(
            """
            INSERT INTO food_aliases (food_id, alias, normalized, source)
            VALUES (%s, '舊白飯別名', '舊白飯別名', 'fda_common_name')
            """,
            (old_food_id,),
        )
    conn.commit()
    return old_food_id


@pytest.fixture
def postgres_readonly_env() -> Iterator[tuple[str, InMemoryCatalog, UUID]]:
    psycopg = pytest.importorskip("psycopg")
    base_dsn = os.environ.get("TEST_DATABASE_URL", "").strip()
    if not base_dsn:
        pytest.skip("未設定 TEST_DATABASE_URL，略過資料庫整合測試")

    suffix = secrets.token_hex(4)
    dbname = f"dietai_test_{suffix}"
    ro_user = f"diet_ai_ro_{suffix}"
    ro_password = f"ro'pw_{suffix}"

    with psycopg.connect(base_dsn, autocommit=True) as admin:
        admin.execute(f'CREATE DATABASE "{dbname}"')

    admin_db_dsn = _replace_dsn(base_dsn, dbname=dbname)
    try:
        with psycopg.connect(admin_db_dsn) as conn:
            with conn.cursor() as cur:
                cur.execute(
                    "SELECT EXISTS (SELECT 1 FROM pg_available_extensions WHERE name = 'vector')"
                )
                row = cur.fetchone()
                has_vector = bool(row and row[0])
                for mig in sorted(MIGRATIONS_DIR.glob("*.up.sql")):
                    sql = mig.read_text(encoding="utf-8")
                    if not has_vector:
                        sql = sql.replace("CREATE EXTENSION IF NOT EXISTS vector;", "")
                    cur.execute(sql)

                cur.execute("SELECT set_config('app.ai_user', %s, false)", (ro_user,))
                cur.execute("SELECT set_config('app.ai_password', %s, false)", (ro_password,))
                cur.execute(INIT_AI_READER_SQL.read_text(encoding="utf-8"))
            conn.commit()

            sample = InMemoryCatalog.sample()
            old_food_id = _seed_sample_and_superseded(conn, sample)

        ro_dsn = _replace_dsn(base_dsn, dbname=dbname, user=ro_user, password=ro_password)
        yield ro_dsn, sample, old_food_id
    finally:
        with psycopg.connect(admin_db_dsn, autocommit=True) as cleanup_db:
            cleanup_db.execute(f'REVOKE CONNECT ON DATABASE "{dbname}" FROM "{ro_user}"')
            cleanup_db.execute(f'REVOKE ai_reader FROM "{ro_user}"')
            cleanup_db.execute(f'DROP ROLE IF EXISTS "{ro_user}"')
        with psycopg.connect(base_dsn, autocommit=True) as admin:
            admin.execute(f'DROP DATABASE IF EXISTS "{dbname}" WITH (FORCE)')


def _with_sorted_aliases(item: FoodItem) -> FoodItem:
    return item.model_copy(update={"aliases": tuple(sorted(item.aliases))})


@pytest.mark.postgres
def test_postgres_catalog_matches_in_memory_and_enforces_readonly(
    postgres_readonly_env: tuple[str, InMemoryCatalog, UUID],
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    ro_dsn, sample, old_food_id = postgres_readonly_env
    monkeypatch.setenv("DATABASE_URL", ro_dsn)
    catalog = PostgresCatalog.from_env()

    pg_items = catalog.items()
    sample_items = sample.items()
    assert len(pg_items) == len(sample_items) == 20

    # 別名在 SQL 以 ORDER BY alias 固定排序；排序對齊後，20 筆品項應與 InMemoryCatalog 完全相等
    pg_by_key = {(i.kind, i.id): _with_sorted_aliases(i) for i in pg_items}
    sample_by_key = {(i.kind, i.id): _with_sorted_aliases(i) for i in sample_items}
    assert pg_by_key == sample_by_key

    # 逐筆驗證 get(kind, id)、數值型別皆為 Decimal、缺值為 None、SQL 換算不留多餘的 .0000
    for expected in sample_items:
        got = catalog.get(expected.kind, expected.id)
        assert got is not None
        assert _with_sorted_aliases(got) == _with_sorted_aliases(expected)
        for field in NUTRIENT_FIELDS:
            val = getattr(got.per_100, field)
            assert val is None or isinstance(val, Decimal)
            if val is not None:
                assert not str(val).endswith(".0000")

    # 被取代的舊食物、種類對調、不存在的 UUID 一律回 None
    assert catalog.get("food", old_food_id) is None
    first = sample_items[0]
    other_kind = "food" if first.kind == "product" else "product"
    assert catalog.get(other_kind, first.id) is None
    assert catalog.get("product", UUID("00000000-0000-4000-8000-ffffffffffff")) is None

    # 唯讀帳號權限驗證：直接查實體表或寫入皆須被 PostgreSQL 拒絕（42501）
    psycopg = pytest.importorskip("psycopg")
    with psycopg.connect(ro_dsn, autocommit=True) as ro_conn:
        for forbidden_sql in (
            "SELECT 1 FROM products LIMIT 1",
            "SELECT 1 FROM nutrition_facts LIMIT 1",
            "SELECT 1 FROM users LIMIT 1",
            "SELECT 1 FROM foods LIMIT 1",
            "SELECT 1 FROM food_aliases LIMIT 1",
            f"INSERT INTO food_aliases (food_id, alias, normalized, source)"
            f" VALUES ('{old_food_id}', 'x', 'x', 'manual')",
        ):
            with pytest.raises(psycopg.errors.InsufficientPrivilege):
                ro_conn.execute(forbidden_sql)
