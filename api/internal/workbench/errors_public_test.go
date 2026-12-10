package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/your-org/diet-app/api/internal/auth"
	"github.com/your-org/diet-app/api/internal/auth/authtest"
	"github.com/your-org/diet-app/api/internal/platform/requestid"
)

// leakyStore 模擬資料庫錯誤：錯誤訊息含主機與帳號名稱，不能回給前端。
type leakyStore struct{ *authtest.MemStore }

const leak = "pgx: failed to connect to host=db.internal user=diet_app database=diet"

func (leakyStore) UserByUsername(context.Context, string) (auth.User, string, error) {
	return auth.User{}, "", errors.New(leak)
}

// 要上線的路由（非 /dev/）在 5xx 時回固定訊息與 request_id，不回原文（第二輪審查 GO-1）。
func TestNonDevRoutesHideInternalErrors(t *testing.T) {
	authSvc := auth.NewService(leakyStore{authtest.NewMemStore()})
	h := NewHTTPHandler(NewService(&fakeAI{}), Options{Auth: authSvc})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.ServeHTTP(w, r.WithContext(requestid.With(r.Context(), "req-123")))
	}))
	t.Cleanup(srv.Close)
	resp, err := http.Post(srv.URL+"/workbench/v1/auth/login", "application/json",
		strings.NewReader(`{"username":"amy","password":"long-enough-pw"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("status = %d，本文 %s", resp.StatusCode, raw)
	}
	if strings.Contains(string(raw), "db.internal") || strings.Contains(string(raw), "diet_app") {
		t.Fatalf("回應含內部錯誤原文：%s", raw)
	}
	var body struct{ Code, Message string }
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	if body.Code != "INTERNAL" || !strings.Contains(body.Message, "req-123") {
		t.Fatalf("本文 = %+v，預期 INTERNAL 並附 request_id", body)
	}
}

func TestPublicError(t *testing.T) {
	req := func(path string) *http.Request {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		return r.WithContext(requestid.With(r.Context(), "req-9"))
	}
	internal := &Error{http.StatusInternalServerError, "INTERNAL", leak, ""}
	tests := []struct {
		name string
		e    *Error
		path string
		keep bool // 是否原樣回傳
	}{
		{"開發工具路由保留原文（M1 D9）", internal, "/workbench/v1/dev/images", true},
		{"冷啟動路由隱藏", internal, "/workbench/v1/coldstart/submissions", false},
		{"Python 的 5xx 也隱藏", &Error{http.StatusServiceUnavailable, "AI_UNAVAILABLE", "dial tcp 10.0.0.5:50051", ""}, "/workbench/v1/coldstart/submissions", false},
		{"資料庫未設定的說明照常", &Error{http.StatusServiceUnavailable, "DB_UNAVAILABLE", "設定 DATABASE_URL", ""}, "/workbench/v1/auth/login", true},
		{"4xx 照常", &Error{http.StatusBadRequest, "INVALID_DRAFT", "serving_size 必須大於 0", "serving_size"}, "/workbench/v1/coldstart/submissions", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := publicError(tt.e, req(tt.path))
			if (got == tt.e) != tt.keep {
				t.Fatalf("publicError = %+v", got)
			}
			if !tt.keep && (got.Code != tt.e.Code || got.Status != tt.e.Status || strings.Contains(got.Message, tt.e.Message) || !strings.Contains(got.Message, "req-9")) {
				t.Fatalf("隱藏後 = %+v", got)
			}
		})
	}
}
