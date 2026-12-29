"""資料庫（唯讀）：實作 ``dietai.domain.food.FoodCatalog``。

Python 只能讀 ``db/`` 定義的 ``ai_*`` view，不得寫入（根目錄 CLAUDE.md 規則 2）。
測試與開發使用 ``InMemoryCatalog``；上線與資料庫整合使用 ``PostgresCatalog``
（見任務書 ``docs/tasks/m3-product-db.md`` Phase 1、Phase 4）。
"""

from dietai.adapters.db.calibration import PostgresPortionStore
from dietai.adapters.db.catalog import PostgresCatalog
from dietai.adapters.db.memory import InMemoryCatalog

__all__ = ["InMemoryCatalog", "PostgresCatalog", "PostgresPortionStore"]
