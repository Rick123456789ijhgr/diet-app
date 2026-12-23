// Package product 負責產品與營養資料（模組三）：產品、營養版本、品名別名、價格。
//
//   - Service.ByGTIN：條碼查詢用的唯讀入口（模組二 Phase 4）；寫入仍由 coldstart 經 pgstore 完成。
//   - ItemService.Item／AddAlias：以 ItemRef（產品或食藥署食物）取得每 100 營養值與新增別名，
//     供 diary、nutrition、profile 與工作台使用（模組三任務書 docs/tasks/m3-product-db.md Phase 1–2）。
//     正式實作在 internal/pgstore（DB.Items）；開發與單元測試用 MemoryItems（可讀 Python 的示範資料 JSON）。
//   - NormalizeAlias：品名別名正規化，與 Python 的 dietai.domain.food.normalize_alias 共用測試向量
//     （testdata/food_alias_normalize.json）。
//   - product/fda：食藥署食品營養成分資料集（8543）的純解析套件與 Store 介面（Phase 3），
//     由 internal/pgstore 實作寫入、cmd/fdaimport 提供命令列匯入。
package product
