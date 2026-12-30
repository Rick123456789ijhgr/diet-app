"""PostgreSQL 唯讀讀取歷史份量修正紀錄（``ai_portion_observations_v1``）。

遵守規則 2（Go 是資料庫唯一寫入者）：Python 只透過 ``ai_reader`` 唯讀查詢
``ai_portion_observations_v1``，提供給模組四 ``PortionCalibrator.fit`` 使用。
連線一律比照 ``PostgresCatalog`` 設為 ``read_only = True`` 與 ``REPEATABLE READ``。
"""

from __future__ import annotations

from decimal import Decimal, InvalidOperation
from typing import TYPE_CHECKING, cast
from uuid import UUID

from dietai.adapters.db.catalog import ConnectFn, _default_connect, clean_decimal
from dietai.domain.food import ItemKind
from dietai.recognition.calibration import PortionObservation, PortionObservationStore

_QUERY_OBSERVATIONS = """
SELECT item_kind, item_id, category, predicted_grams, actual_grams
FROM ai_portion_observations_v1
ORDER BY created_at DESC
LIMIT %s
"""


class PostgresPortionStore:
    """從 ``ai_portion_observations_v1`` 讀取歷史份量修正觀測值（唯讀）。"""

    def __init__(self, dsn: str, *, max_rows: int = 5000, connect: ConnectFn | None = None) -> None:
        cleaned = dsn.strip()
        if not cleaned:
            raise ValueError("dsn 不可為空")
        if max_rows <= 0:
            raise ValueError(f"max_rows 必須為正整數，收到 {max_rows}")
        self._dsn = cleaned
        self._max_rows = max_rows
        self._connect: ConnectFn = connect if connect is not None else _default_connect

    def observations(self) -> tuple[PortionObservation, ...]:
        """查詢最近 ``max_rows`` 筆有效份量修正觀測值（同一個唯讀快照）。"""
        rows: list[PortionObservation] = []
        with self._connect(self._dsn) as conn, conn.transaction(), conn.cursor() as cur:
            cur.execute(_QUERY_OBSERVATIONS, (self._max_rows,))
            for item_kind, item_id, category, predicted, actual in cur.fetchall():
                key: tuple[ItemKind, UUID] | None = None
                if item_kind in ("product", "food") and item_id is not None:
                    uid = item_id if isinstance(item_id, UUID) else UUID(str(item_id))
                    key = (cast(ItemKind, item_kind), uid)
                if predicted is None or actual is None:
                    continue
                try:
                    raw_pred = (
                        predicted if isinstance(predicted, Decimal) else Decimal(str(predicted))
                    )
                    raw_act = actual if isinstance(actual, Decimal) else Decimal(str(actual))
                    pred_dec = clean_decimal(raw_pred)
                    act_dec = clean_decimal(raw_act)
                except (InvalidOperation, ValueError):
                    continue
                if pred_dec is None or act_dec is None:
                    continue
                rows.append(
                    PortionObservation(
                        predicted_grams=pred_dec,
                        actual_grams=act_dec,
                        item_key=key,
                        category=str(category) if category else None,
                    )
                )
        return tuple(rows)


if TYPE_CHECKING:
    _conforms: PortionObservationStore = PostgresPortionStore("postgresql://localhost/diet")
