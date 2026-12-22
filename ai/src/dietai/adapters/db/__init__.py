"""資料庫（唯讀）：實作 ``dietai.domain.food.FoodCatalog``。

Python 只能讀 ``db/`` 定義的 ``ai_*`` view，不得寫入（根目錄 CLAUDE.md 規則 2）。
目前只有記憶體假實作 ``InMemoryCatalog``（模組四、五的測試與開發用）；讀 view 的正式實作
見任務書 ``docs/tasks/m3-product-db.md`` Phase 4。
"""

from dietai.adapters.db.memory import InMemoryCatalog

__all__ = ["InMemoryCatalog"]
