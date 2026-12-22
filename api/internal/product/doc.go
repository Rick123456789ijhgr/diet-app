// Package product 負責產品與營養資料（模組三）：產品、營養版本、品名別名、價格。
//
//   - Service.ByGTIN：條碼查詢用的唯讀入口（模組二 Phase 4）；寫入仍由 coldstart 經 pgstore 完成。
//   - ItemService.Item：以 ItemRef（產品或食藥署食物）取得每 100 營養值，供 diary、nutrition、profile 使用
//     （模組三任務書 docs/tasks/m3-product-db.md Phase 1）。正式的 ItemRepository 在 Phase 2；
//     在那之前以 MemoryItems（可讀 Python 的示範資料 JSON）開發與測試。
//   - NormalizeAlias：品名別名正規化，與 Python 的 dietai.domain.food.normalize_alias 共用測試向量
//     （testdata/food_alias_normalize.json）。
package product
