package workbench

import (
	"net/http"
	"net/url"
	"strings"
)

var errCrossSite = &Error{http.StatusForbidden, "CROSS_SITE_REQUEST",
	"不接受來自其他網站的寫入請求；請從工作台頁面操作", ""}

// crossSite 回報寫入請求（POST、PUT、PATCH、DELETE）是否來自其他來源，是就拒絕。
//
// allowedBodyType 擋得住 text/plain 的跨站表單，但 multipart/form-data 一樣是不經 CORS 預檢的
// 「簡單請求」，任何網頁都能對本機的開發工具送出上傳；冷啟動有 SameSite=Lax 的 Cookie 擋跨站，
// 但同站的其他來源（localhost 的其他埠、兄弟子網域）仍可送出。
//
// 判斷順序：
//  1. 有 Origin：主機（含埠）須與請求的 Host（或反向代理設定的 X-Forwarded-Host）相同；
//     "null"（沙箱、file://）一律拒絕。Vite 代理（changeOrigin: false）保留原本的 Host，
//     與瀏覽器送的 Origin 一致。X-Forwarded-Host 不是 CORS 允許的標頭，跨站網頁無法自行加上。
//  2. 沒有 Origin、有 Sec-Fetch-Site：只接受 same-origin 與 none（使用者直接開啟）。
//  3. 兩者都沒有：不是瀏覽器發出的跨站請求（curl、測試、伺服器端），放行。
func crossSite(r *http.Request) bool {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return false
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		u, err := url.Parse(origin)
		if err != nil || u.Host == "" {
			return true
		}
		if strings.EqualFold(u.Host, r.Host) {
			return false
		}
		fwd := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Host"), ",")[0])
		return fwd == "" || !strings.EqualFold(u.Host, fwd)
	}
	switch strings.ToLower(r.Header.Get("Sec-Fetch-Site")) {
	case "", "same-origin", "none":
		return false
	}
	return true
}
