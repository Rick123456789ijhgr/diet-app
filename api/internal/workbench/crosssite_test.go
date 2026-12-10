package workbench

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"testing"
)

// 跨站的寫入請求一律拒絕（第二輪審查 GO-2）：multipart 與 text/plain 一樣不經 CORS 預檢，
// 任何網頁都能對本機的開發工具送出上傳。
func TestCrossSiteWritesAreRejected(t *testing.T) {
	srv := newServer(t, &fakeAI{schemasJSON: `{}`}, true)
	upload := func(header map[string]string) int {
		t.Helper()
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		part, _ := mw.CreateFormFile("file", "a.png")
		_, _ = part.Write([]byte("not really a png"))
		_ = mw.Close()
		// 檢查在路由之前：放行的請求走到不存在的路徑回 404，不必真的上傳到 Python
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/workbench/v1/dev/no-such-route", &buf)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		for k, v := range header {
			req.Header.Set(k, v)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode == http.StatusForbidden {
			if got := decode[struct{ Code string }](t, resp).Code; got != "CROSS_SITE_REQUEST" {
				t.Fatalf("code = %q", got)
			}
		}
		return resp.StatusCode
	}
	host := srv.Listener.Addr().String()
	cases := []struct {
		name   string
		header map[string]string
		forbid bool
	}{
		{"其他網站的 Origin", map[string]string{"Origin": "https://evil.example"}, true},
		{"localhost 的其他埠", map[string]string{"Origin": "http://" + "localhost:9999"}, true},
		{"Origin 為 null", map[string]string{"Origin": "null"}, true},
		{"Sec-Fetch-Site cross-site", map[string]string{"Sec-Fetch-Site": "cross-site"}, true},
		{"Sec-Fetch-Site same-site", map[string]string{"Sec-Fetch-Site": "same-site"}, true},
		{"同源的 Origin", map[string]string{"Origin": "http://" + host}, false},
		{"反向代理後的同源", map[string]string{"Origin": "https://diet.example", "X-Forwarded-Host": "diet.example"}, false},
		{"反向代理後的跨站", map[string]string{"Origin": "https://evil.example", "X-Forwarded-Host": "diet.example"}, true},
		{"Sec-Fetch-Site same-origin", map[string]string{"Sec-Fetch-Site": "same-origin"}, false},
		{"沒有來源標頭（curl 等）", nil, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := upload(c.header); (got == http.StatusForbidden) != c.forbid {
				t.Fatalf("status = %d，預期拒絕 = %v", got, c.forbid)
			}
		})
	}
}

// 讀取（GET）不受影響：跨站讀不到回應內容（沒有 CORS 標頭），擋了反而影響連結開啟。
func TestCrossSiteReadsAreAllowed(t *testing.T) {
	srv := newServer(t, &fakeAI{schemasJSON: `{}`}, true)
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/workbench/v1/dev/config-schemas", nil)
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
}
