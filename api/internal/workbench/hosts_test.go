package workbench

import (
	"encoding/json"
	"net/http"
	"testing"
)

// 開發工具只接受本機的 Host，防 DNS rebinding；不比對埠（Vite 代理保留 localhost:5173）。
func TestDevToolsHostAllowlist(t *testing.T) {
	ai := &fakeAI{schemasJSON: `{}`}
	srv := newServer(t, ai, true)
	cases := []struct {
		host string
		want int
	}{
		{"localhost:8080", http.StatusOK},
		{"localhost:5173", http.StatusOK},
		{"LOCALHOST", http.StatusOK},
		{"localhost.:8080", http.StatusOK},
		{"127.0.0.1:8080", http.StatusOK},
		{"[::1]:8080", http.StatusOK},
		{"evil.example.com", http.StatusForbidden},
		{"evil.example.com:8080", http.StatusForbidden},
		{"localhost.evil.example.com", http.StatusForbidden},
		{"127.0.0.2:8080", http.StatusForbidden},
	}
	for _, c := range cases {
		t.Run(c.host, func(t *testing.T) {
			req, err := http.NewRequest(http.MethodGet, srv.URL+"/workbench/v1/dev/config-schemas", nil)
			if err != nil {
				t.Fatal(err)
			}
			req.Host = c.host
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != c.want {
				t.Fatalf("Host %q: status = %d, want %d", c.host, resp.StatusCode, c.want)
			}
			if c.want == http.StatusForbidden {
				var body struct{ Code string }
				if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
					t.Fatal(err)
				}
				if body.Code != "HOST_NOT_ALLOWED" {
					t.Fatalf("code = %q, want HOST_NOT_ALLOWED", body.Code)
				}
			}
		})
	}
}

// 非開發工具的路由（登入、冷啟動等）不受 Host 檢查影響，線上部署時才能以實際網域存取。
func TestHostAllowlistOnlyAppliesToDevTools(t *testing.T) {
	srv := newServer(t, &fakeAI{}, true)
	req, err := http.NewRequest(http.MethodGet, srv.URL+"/workbench/v1/auth/me", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = "diet.example.com"
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusForbidden {
		t.Fatalf("non-dev route rejected by host check")
	}
}

func TestAllowedHostsOverride(t *testing.T) {
	hosts := newHostSet(ParseAllowedHosts(" wb.lan , ,Dev.Box "))
	for _, h := range []string{"wb.lan:8080", "dev.box", "localhost"} {
		if !hosts.allows(h) {
			t.Errorf("allows(%q) = false, want true", h)
		}
	}
	for _, h := range []string{"", "other.lan", ":8080"} {
		if hosts.allows(h) {
			t.Errorf("allows(%q) = true, want false", h)
		}
	}
}
