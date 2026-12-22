package product

import (
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// NormalizeAlias 是品名別名的正規化（任務書第 10 節 M3-D6）：NFKC → ASCII 英文轉小寫 → 刪除所有空白。
//
// 不做簡繁轉換，不刪標點。只轉 A–Z，刪除的空白明列為 Unicode Zs 加上 \t \n \v \f \r U+0085 U+2028 U+2029，
// 與 Python 的 dietai.domain.food.normalize_alias 逐字對應；兩邊共用 testdata/food_alias_normalize.json。
func NormalizeAlias(s string) string {
	var b strings.Builder
	for _, r := range norm.NFKC.String(s) {
		switch {
		case unicode.Is(unicode.Zs, r), strings.ContainsRune("\t\n\v\f\r\u0085\u2028\u2029", r):
			continue
		case 'A' <= r && r <= 'Z':
			b.WriteRune(r + ('a' - 'A'))
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}
