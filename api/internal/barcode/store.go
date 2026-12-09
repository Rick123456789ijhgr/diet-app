package barcode

import (
	"errors"
	"strings"
)

// ErrStoreCode 表示條碼屬於 GS1 限定流通碼（店內碼、秤重標籤等），只在單一商店或區域內有意義，不查全域產品資料庫。
var ErrStoreCode = errors.New("店內碼（GS1 限定流通碼）不查全域資料庫")

// ParseScan 把 APP 掃到的條碼字串轉成 14 碼 GTIN；校驗碼錯誤回傳 ErrInvalidGTIN，店內碼回傳 ErrStoreCode。
func ParseScan(code string) (string, error) {
	gtin, err := NormalizeGTIN(code)
	if err != nil {
		return "", err
	}
	if isStoreCode(strings.TrimSpace(code), gtin) {
		return "", ErrStoreCode
	}
	return gtin, nil
}

// isStoreCode 依 GS1 General Specifications 判斷限定流通碼（Restricted Circulation Number）：
//   - EAN-8：開頭 0 或 2。EAN-8 補 0 後與 13 碼的前綴不同，所以依原始長度另外判斷。
//   - 13 碼形式（UPC-A 前面補 0、EAN-13、指示碼為 0 的 GTIN-14）：GS1 前綴 02、04（UPC-A 開頭 2、4）或 20–29。
//
// 指示碼不為 0 的 GTIN-14 是外箱等包裝層級，不是限定流通碼。
func isStoreCode(raw, gtin string) bool {
	if len(raw) == 8 {
		return raw[0] == '0' || raw[0] == '2'
	}
	if gtin[0] != '0' {
		return false
	}
	switch prefix := gtin[1:3]; {
	case prefix == "02", prefix == "04":
		return true
	case prefix[0] == '2':
		return true
	}
	return false
}
