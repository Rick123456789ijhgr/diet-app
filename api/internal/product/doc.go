// Package product 負責產品與營養資料（模組三）：產品、營養版本、品名別名、價格。
//
// 目前只有條碼查詢用的唯讀入口 Service.ByGTIN（模組二 Phase 4）；寫入仍由 coldstart 經 pgstore 完成。
package product
