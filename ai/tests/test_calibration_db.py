"""``PostgresPortionStore`` 單元測試（以假連線驗證唯讀查詢與轉換規則）。"""

from __future__ import annotations

from collections.abc import Sequence
from contextlib import nullcontext
from decimal import Decimal
from types import TracebackType
from typing import Any
from uuid import UUID

import pytest

from dietai.adapters.db.calibration import PostgresPortionStore

FOOD_ID = UUID("00000000-0000-4000-9000-000000000001")
PRODUCT_ID = UUID("00000000-0000-4000-8000-000000000001")


class _FakeCursor:
    def __init__(self, rows: list[tuple[Any, ...]], executed: list[tuple[str, Any]]) -> None:
        self._rows = rows
        self._executed = executed

    def __enter__(self) -> _FakeCursor:
        return self

    def __exit__(
        self,
        exc_type: type[BaseException] | None,
        exc: BaseException | None,
        tb: TracebackType | None,
    ) -> None:
        return None

    def execute(self, query: str, params: Sequence[Any] | None = None) -> None:
        self._executed.append((query, params))

    def fetchall(self) -> list[tuple[Any, ...]]:
        return list(self._rows)

    def fetchone(self) -> tuple[Any, ...] | None:
        return self._rows[0] if self._rows else None


class _FakeConnection:
    def __init__(self, rows: list[tuple[Any, ...]], executed: list[tuple[str, Any]]) -> None:
        self.read_only: bool | None = True
        self.isolation_level: Any = "REPEATABLE READ"
        self._rows = rows
        self._executed = executed
        self.tx_entered = False

    def __enter__(self) -> _FakeConnection:
        return self

    def __exit__(
        self,
        exc_type: type[BaseException] | None,
        exc: BaseException | None,
        tb: TracebackType | None,
    ) -> None:
        return None

    def transaction(self) -> Any:
        self.tx_entered = True
        return nullcontext()

    def cursor(self) -> _FakeCursor:
        return _FakeCursor(self._rows, self._executed)


def test_postgres_portion_store_parses_rows_and_respects_limit() -> None:
    executed: list[tuple[str, Any]] = []
    rows: list[tuple[Any, ...]] = [
        ("food", FOOD_ID, "穀物類", Decimal("180.00"), Decimal("200.50")),
        ("product", str(PRODUCT_ID), None, Decimal("100"), Decimal("95")),
        (None, None, None, Decimal("150"), Decimal("160")),
    ]
    conn = _FakeConnection(rows, executed)

    store = PostgresPortionStore(
        "postgresql://diet_ai_readonly@localhost/diet",
        max_rows=250,
        connect=lambda _dsn: conn,
    )
    obs = store.observations()

    assert conn.tx_entered
    assert len(executed) == 1
    assert "ai_portion_observations_v1" in executed[0][0]
    assert executed[0][1] == (250,)

    assert len(obs) == 3
    assert obs[0].item_key == ("food", FOOD_ID)
    assert obs[0].category == "穀物類"
    assert obs[0].predicted_grams == Decimal("180")
    assert obs[0].actual_grams == Decimal("200.5")

    assert obs[1].item_key == ("product", PRODUCT_ID)
    assert obs[1].category is None

    assert obs[2].item_key is None
    assert obs[2].predicted_grams == Decimal("150")
    assert obs[2].actual_grams == Decimal("160")


def test_postgres_portion_store_validates_args() -> None:
    with pytest.raises(ValueError):
        PostgresPortionStore("   ")
    with pytest.raises(ValueError):
        PostgresPortionStore("postgresql://localhost/diet", max_rows=0)


def test_postgres_portion_store_skips_null_and_non_finite_values() -> None:
    executed: list[tuple[str, Any]] = []
    rows: list[tuple[Any, ...]] = [
        ("food", FOOD_ID, "穀物類", None, Decimal("100")),
        ("food", FOOD_ID, "穀物類", Decimal("100"), None),
        ("food", FOOD_ID, "穀物類", float("nan"), Decimal("100")),
        ("food", FOOD_ID, "穀物類", Decimal("100"), Decimal("Infinity")),
        ("food", FOOD_ID, "穀物類", "not-a-number", Decimal("100")),
        ("food", FOOD_ID, "穀物類", Decimal("120"), Decimal("110")),
    ]
    conn = _FakeConnection(rows, executed)
    store = PostgresPortionStore(
        "postgresql://diet_ai_readonly@localhost/diet",
        connect=lambda _dsn: conn,
    )
    obs = store.observations()
    assert len(obs) == 1
    assert obs[0].predicted_grams == Decimal("120")
    assert obs[0].actual_grams == Decimal("110")
