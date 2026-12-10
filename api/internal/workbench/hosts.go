package workbench

import (
	"net"
	"net/http"
	"strings"
)

// DefaultAllowedHosts 是開發工具路由預設接受的 Host（只比對主機名稱，不比對埠）。
//
// 開發工具沒有驗證，只靠「伺服器只監聽 127.0.0.1」保護並不夠：DNS rebinding 可讓外部網頁把自己的網域
// 解析到 127.0.0.1，瀏覽器視為同源而送出請求，此時 Host 標頭是對方的網域。檢查 Host 就能擋下。
// 不比對埠：Vite 開發伺服器（make workbench-dev）轉送時保留原本的 Host（localhost:5173）。
var DefaultAllowedHosts = []string{"localhost", "127.0.0.1", "::1"}

var errHostNotAllowed = &Error{http.StatusForbidden, "HOST_NOT_ALLOWED",
	"開發工具只接受本機的 Host（localhost、127.0.0.1、[::1]）；其他主機名稱請設定 WORKBENCH_ALLOWED_HOSTS", ""}

// hostSet 是允許的主機名稱集合（已正規化）。
type hostSet map[string]struct{}

func newHostSet(extra []string) hostSet {
	s := hostSet{}
	for _, h := range append(append([]string{}, DefaultAllowedHosts...), extra...) {
		if h = normalizeHost(h); h != "" {
			s[h] = struct{}{}
		}
	}
	return s
}

// allows 回報請求的 Host 標頭是否在允許清單內；沒有 Host 一律不接受。
func (s hostSet) allows(host string) bool {
	h := normalizeHost(host)
	if h == "" {
		return false
	}
	_, ok := s[h]
	return ok
}

// normalizeHost 去掉埠、IPv6 的方括號與結尾的點，並轉成小寫。
func normalizeHost(host string) string {
	host = strings.TrimSpace(host)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.TrimPrefix(strings.TrimSuffix(host, "]"), "[")
	return strings.ToLower(strings.TrimSuffix(host, "."))
}

// ParseAllowedHosts 解析逗號分隔的主機名稱（WORKBENCH_ALLOWED_HOSTS），忽略空白項目。
func ParseAllowedHosts(v string) []string {
	var out []string
	for _, h := range strings.Split(v, ",") {
		if h = strings.TrimSpace(h); h != "" {
			out = append(out, h)
		}
	}
	return out
}
