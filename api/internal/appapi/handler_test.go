package appapi

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"

	dietaiv1 "github.com/your-org/diet-app/api/gen/proto/dietai/v1"
	"github.com/your-org/diet-app/api/internal/auth"
	"github.com/your-org/diet-app/api/internal/barcode"
	"github.com/your-org/diet-app/api/internal/diary"
	"github.com/your-org/diet-app/api/internal/job"
	"github.com/your-org/diet-app/api/internal/product"
	"github.com/your-org/diet-app/api/internal/recognition"
)

type fakeFinder struct{ err error }

func (f fakeFinder) ByGTIN(_ context.Context, gtin string) (product.Product, error) {
	if f.err != nil {
		return product.Product{}, f.err
	}
	if gtin != "00036000291452" {
		return product.Product{}, product.ErrNotFound
	}
	return product.Product{
		ID: "6f1c1b7e-2f43-4c8e-9a51-0d5f3f0c2a11", GTIN: gtin, Barcode: "036000291452", Name: "測試洋芋片",
		ContentUnit: "g", NetContent: "60", ServingSize: "30",
		Nutrition: []product.Nutrition{{
			Basis: product.BasisPerServing, EnergyKcal: "156", ProteinG: "2.1", FatG: "9", SaturatedFatG: "3",
			TransFatG: "0", CarbohydrateG: "15.9", SugarG: "0.6", SodiumMg: "150",
		}},
	}, nil
}

type fakeAuth struct {
	users  map[string]auth.User
	tokens map[string]auth.User
}

func newFakeAuth() *fakeAuth {
	u1 := auth.User{ID: "11111111-1111-4111-8111-111111111111", Username: "alice", DisplayName: "Alice"}
	u2 := auth.User{ID: "22222222-2222-4222-8222-222222222222", Username: "bob", DisplayName: "Bob"}
	return &fakeAuth{
		users:  map[string]auth.User{"alice": u1, "bob": u2},
		tokens: map[string]auth.User{"tok-alice": u1, "tok-bob": u2},
	}
}

func (f *fakeAuth) Login(_ context.Context, username, password string) (auth.User, string, error) {
	u, ok := f.users[username]
	if !ok || password != "valid-password-123" {
		return auth.User{}, "", auth.ErrInvalidCredentials
	}
	tok := "tok-" + username
	f.tokens[tok] = u
	return u, tok, nil
}

func (f *fakeAuth) Authenticate(_ context.Context, token string) (auth.User, error) {
	u, ok := f.tokens[token]
	if !ok {
		return auth.User{}, auth.ErrUnauthenticated
	}
	return u, nil
}

func (f *fakeAuth) Logout(_ context.Context, token string) error {
	delete(f.tokens, token)
	return nil
}

type fakeRecognitionClient struct{}

func (fakeRecognitionClient) RecognizeFood(_ context.Context, _ *dietaiv1.RecognizeFoodRequest, _ ...grpc.CallOption) (*dietaiv1.RecognizeFoodResponse, error) {
	return &dietaiv1.RecognizeFoodResponse{
		Model:         "fake/v1",
		PromptVersion: "food-rag-v1",
		SampleCount:   3,
		Items: []*dietaiv1.GroundedFoodItem{
			{
				DetectedName:      "糙米飯",
				MatchedKind:       "food",
				MatchedId:         "00000000-0000-4000-9000-000000000001",
				MatchedName:       "糙米飯",
				RawEstimatedGrams: "180",
				CalibratedGrams:   "200",
			},
		},
	}, nil
}

func newServer(t *testing.T, lookup BarcodeLookup) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	Register(mux, Options{Barcode: lookup})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func get(t *testing.T, srv *httptest.Server, path string) (int, map[string]any) {
	t.Helper()
	resp, err := http.Get(srv.URL + path)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var body map[string]any
	if strings.HasPrefix(resp.Header.Get("Content-Type"), "application/json") {
		if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
	}
	return resp.StatusCode, body
}

func doJSON(t *testing.T, srv *httptest.Server, method, path, token string, payload any) (int, []byte) {
	t.Helper()
	var body io.Reader
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, srv.URL+path, body)
	if err != nil {
		t.Fatal(err)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, raw
}

func TestGetProductByBarcode(t *testing.T) {
	srv := newServer(t, barcode.NewService(fakeFinder{}))
	tests := []struct {
		name, code string
		status     int
		wantCode   string
		wantGTIN   string
	}{
		{"UPC-A", "036000291452", 200, "", ""},
		{"同一條碼的 EAN-13 寫法", "0036000291452", 200, "", ""},
		{"檢查碼錯誤", "036000291453", 400, "INVALID_BARCODE", ""},
		{"長度不對", "1234", 400, "INVALID_BARCODE", ""},
		{"店內碼", "2012345678903", 400, "BARCODE_STORE_CODE", ""},
		{"查不到", "4710088410108", 404, "PRODUCT_NOT_FOUND", "04710088410108"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, body := get(t, srv, "/products/by-barcode/"+tt.code)
			if status != tt.status {
				t.Fatalf("狀態 = %d，want %d；本文 %v", status, tt.status, body)
			}
			if tt.wantCode != "" && body["code"] != tt.wantCode {
				t.Errorf("code = %v，want %s", body["code"], tt.wantCode)
			}
			if tt.wantGTIN != "" && (body["gtin"] != tt.wantGTIN || body["field"] != "gtin") {
				t.Errorf("404 本文 = %v", body)
			}
			if status == 200 {
				if body["gtin"] != "00036000291452" || body["net_content"] != "60" {
					t.Errorf("產品 = %v", body)
				}
				if _, ok := body["brand"]; ok {
					t.Errorf("沒有品牌時應省略 brand：%v", body)
				}
				n := body["nutrition"].([]any)[0].(map[string]any)
				if n["protein_g"] != "2.1" || n["basis"] != "per_serving" {
					t.Errorf("營養標示 = %v", n)
				}
			}
		})
	}
}

func TestGetProductByBarcodeServerErrors(t *testing.T) {
	status, body := get(t, newServer(t, barcode.NewService(fakeFinder{err: errors.New("pq: 密碼錯誤")})), "/products/by-barcode/036000291452")
	if status != 500 || body["code"] != "INTERNAL" || strings.Contains(body["message"].(string), "密碼") {
		t.Errorf("資料庫錯誤 = %d %v（不應回傳內部訊息）", status, body)
	}
	status, body = get(t, newServer(t, nil), "/products/by-barcode/036000291452")
	if status != 503 || body["code"] != "DB_UNAVAILABLE" {
		t.Errorf("沒有資料庫 = %d %v", status, body)
	}
}

func TestHealthAndInvoice(t *testing.T) {
	srv := newServer(t, nil)
	resp, err := http.Get(srv.URL + "/healthz")
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("healthz = %v %v", resp, err)
	}
	resp.Body.Close()

	resp, err = http.Post(srv.URL+"/invoices/parse", "application/json", strings.NewReader(`{"left":"x","right":"y"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotImplemented {
		t.Errorf("發票解析（Phase 3 未實作）= %d", resp.StatusCode)
	}
}

func TestModule4AuthRecognitionJobAndDiaryFlow(t *testing.T) {
	riceID := "00000000-0000-4000-9000-000000000001"
	memItems, err := product.NewMemoryItems(product.Item{
		Ref:          product.ItemRef{Kind: product.KindFood, ID: riceID},
		Name:         "糙米飯",
		Unit:         "g",
		Per100Source: product.SourceFDA,
		Per100: product.Per100{
			EnergyKcal:    "176",
			ProteinG:      "3.8",
			FatG:          "1.2",
			SaturatedFatG: "0.3",
			CarbohydrateG: "37.2",
			SugarG:        "0.4",
			SodiumMg:      "3",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	authSvc := newFakeAuth()
	jobSvc := job.NewService(job.NewMemoryStore())
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = jobSvc.Shutdown(ctx)
	})
	itemSvc := product.NewItemService(memItems)
	diarySvc := diary.NewService(diary.NewMemoryStore(), itemSvc)
	recSvc := recognition.NewService(jobSvc, fakeRecognitionClient{})

	mux := http.NewServeMux()
	Register(mux, Options{
		Auth:        authSvc,
		Catalog:     itemSvc,
		Jobs:        jobSvc,
		Recognition: recSvc,
		Diary:       diarySvc,
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	// 1. 未登入呼叫受保護端點一律 401
	for _, ep := range [][2]string{
		{http.MethodGet, "/auth/me"},
		{http.MethodGet, "/catalog/items?q=糙米"},
		{http.MethodPost, "/recognition/food"},
		{http.MethodGet, "/jobs/11111111-1111-4111-8111-111111111111"},
		{http.MethodGet, "/jobs/11111111-1111-4111-8111-111111111111/events"},
		{http.MethodGet, "/diary/entries"},
		{http.MethodPost, "/diary/entries"},
		{http.MethodPatch, "/diary/entries/11111111-1111-4111-8111-111111111111"},
		{http.MethodDelete, "/diary/entries/11111111-1111-4111-8111-111111111111"},
	} {
		status, _ := doJSON(t, srv, ep[0], ep[1], "", map[string]any{})
		if status != http.StatusUnauthorized {
			t.Fatalf("%s %s 未登入狀態 = %d, want 401", ep[0], ep[1], status)
		}
	}

	// 2. 登入失敗 → 401；成功 → 200 取得 token
	status, _ := doJSON(t, srv, http.MethodPost, "/auth/login", "", map[string]any{
		"username": "alice", "password": "wrong",
	})
	if status != http.StatusUnauthorized {
		t.Fatalf("錯誤密碼狀態 = %d, want 401", status)
	}
	status, raw := doJSON(t, srv, http.MethodPost, "/auth/login", "", map[string]any{
		"username": "alice", "password": "valid-password-123",
	})
	if status != http.StatusOK {
		t.Fatalf("登入狀態 = %d, body=%s", status, raw)
	}
	var loginResp struct {
		Token string `json:"token"`
		User  struct {
			Username string `json:"username"`
		} `json:"user"`
	}
	if err := json.Unmarshal(raw, &loginResp); err != nil || loginResp.Token == "" || loginResp.User.Username != "alice" {
		t.Fatalf("登入回應異常: %s", raw)
	}

	// 3. GET /auth/me 與 GET /catalog/items 搜尋品項
	status, raw = doJSON(t, srv, http.MethodGet, "/auth/me", loginResp.Token, nil)
	if status != http.StatusOK || !strings.Contains(string(raw), `"alice"`) {
		t.Fatalf("/auth/me = %d %s", status, raw)
	}
	status, raw = doJSON(t, srv, http.MethodGet, "/catalog/items?q=糙米&limit=10", loginResp.Token, nil)
	if status != http.StatusOK || !strings.Contains(string(raw), `"糙米飯"`) || !strings.Contains(string(raw), `"energy_kcal":"176"`) {
		t.Fatalf("/catalog/items = %d %s", status, raw)
	}

	// 4. 提交食物照片辨識（202）→ 輪詢 GET /jobs/{id}（200）→ Bob 查詢 Alice 的任務得 404
	jpegB64 := base64.StdEncoding.EncodeToString([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10})
	status, raw = doJSON(t, srv, http.MethodPost, "/recognition/food", loginResp.Token, map[string]any{
		"image_base64": jpegB64,
		"hint":         "糙米飯",
	})
	if status != http.StatusAccepted {
		t.Fatalf("POST /recognition/food = %d %s", status, raw)
	}
	var createdJob struct {
		ID     string         `json:"id"`
		Status string         `json:"status"`
		Result map[string]any `json:"result"`
	}
	if err := json.Unmarshal(raw, &createdJob); err != nil || createdJob.ID == "" {
		t.Fatalf("解析任務失敗: %s", raw)
	}

	var polledJob struct {
		ID     string         `json:"id"`
		Status string         `json:"status"`
		Result map[string]any `json:"result"`
	}
	for i := 0; i < 50; i++ {
		status, raw = doJSON(t, srv, http.MethodGet, "/jobs/"+createdJob.ID, loginResp.Token, nil)
		if status != http.StatusOK {
			t.Fatalf("GET /jobs = %d %s", status, raw)
		}
		_ = json.Unmarshal(raw, &polledJob)
		if polledJob.Status == "succeeded" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if polledJob.Status != "succeeded" || polledJob.Result == nil {
		t.Fatalf("任務未完成: %s", raw)
	}
	// Bob 無法讀取 Alice 的任務（防 IDOR）
	status, _ = doJSON(t, srv, http.MethodGet, "/jobs/"+createdJob.ID, "tok-bob", nil)
	if status != http.StatusNotFound {
		t.Fatalf("跨使用者查任務應回 404，實際 %d", status)
	}

	// 4b. GET /jobs/{id}/events（SSE 串流）可收到 event: job 且跨使用者回 404
	sseReq, err := http.NewRequest(http.MethodGet, srv.URL+"/jobs/"+createdJob.ID+"/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	sseReq.Header.Set("Authorization", "Bearer "+loginResp.Token)
	sseResp, err := srv.Client().Do(sseReq)
	if err != nil {
		t.Fatalf("SSE request: %v", err)
	}
	sseBody, _ := io.ReadAll(sseResp.Body)
	_ = sseResp.Body.Close()
	if sseResp.StatusCode != http.StatusOK || !strings.Contains(sseResp.Header.Get("Content-Type"), "text/event-stream") ||
		!strings.Contains(string(sseBody), "event: job\n") || !strings.Contains(string(sseBody), `"succeeded"`) {
		t.Fatalf("SSE 回應異常: status=%d ct=%q body=%s", sseResp.StatusCode, sseResp.Header.Get("Content-Type"), sseBody)
	}
	status, _ = doJSON(t, srv, http.MethodGet, "/jobs/"+createdJob.ID+"/events", "tok-bob", nil)
	if status != http.StatusNotFound {
		t.Fatalf("跨使用者訂閱 SSE 應回 404，實際 %d", status)
	}

	// 5. 確認修正並建立飲食紀錄（201）→ Go 計算營養素
	status, raw = doJSON(t, srv, http.MethodPost, "/diary/entries", loginResp.Token, map[string]any{
		"meal_type": "lunch",
		"job_id":    createdJob.ID,
		"items": []map[string]any{
			{
				"item_kind":       "food",
				"item_id":         riceID,
				"display_name":    "糙米飯",
				"predicted_grams": "180",
				"confirmed_grams": "150",
			},
		},
	})
	if status != http.StatusCreated {
		t.Fatalf("POST /diary/entries = %d %s", status, raw)
	}
	if !strings.Contains(string(raw), `"energy_kcal":"264.00"`) {
		t.Fatalf("Go 計算熱量應為 264.00，實際 %s", raw)
	}
	var createdEntry struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(raw, &createdEntry); err != nil || createdEntry.ID == "" {
		t.Fatalf("解析紀錄 ID 失敗: %s", raw)
	}

	// 6. 查詢飲食紀錄：Alice 看得到 1 筆，Bob 看到 0 筆（多租戶隔離）
	status, raw = doJSON(t, srv, http.MethodGet, "/diary/entries?limit=10", loginResp.Token, nil)
	if status != http.StatusOK || !strings.Contains(string(raw), `"糙米飯"`) {
		t.Fatalf("Alice GET /diary/entries = %d %s", status, raw)
	}
	status, raw = doJSON(t, srv, http.MethodGet, "/diary/entries", "tok-bob", nil)
	if status != http.StatusOK || strings.TrimSpace(string(raw)) != "[]" {
		t.Fatalf("Bob GET /diary/entries 應為 []，實際 %d %s", status, raw)
	}

	// 6b. PATCH /diary/entries/{id} 修改克數重新計算營養素；Bob 修改或刪除回 404
	status, _ = doJSON(t, srv, http.MethodPatch, "/diary/entries/"+createdEntry.ID, "tok-bob", map[string]any{
		"items": []map[string]any{{"display_name": "糙米飯", "confirmed_grams": "200"}},
	})
	if status != http.StatusNotFound {
		t.Fatalf("Bob PATCH Alice 紀錄應回 404，實際 %d", status)
	}
	status, raw = doJSON(t, srv, http.MethodPatch, "/diary/entries/"+createdEntry.ID, loginResp.Token, map[string]any{
		"meal_type": "dinner",
		"note":      "改為晚餐",
		"items": []map[string]any{
			{
				"item_kind":       "food",
				"item_id":         riceID,
				"display_name":    "糙米飯",
				"confirmed_grams": "200",
			},
		},
	})
	if status != http.StatusOK || !strings.Contains(string(raw), `"energy_kcal":"352.00"`) || !strings.Contains(string(raw), `"dinner"`) {
		t.Fatalf("PATCH /diary/entries = %d %s", status, raw)
	}

	// 6c. DELETE /diary/entries/{id} 刪除紀錄（204）→ 再刪回 404
	status, _ = doJSON(t, srv, http.MethodDelete, "/diary/entries/"+createdEntry.ID, "tok-bob", nil)
	if status != http.StatusNotFound {
		t.Fatalf("Bob DELETE Alice 紀錄應回 404，實際 %d", status)
	}
	status, _ = doJSON(t, srv, http.MethodDelete, "/diary/entries/"+createdEntry.ID, loginResp.Token, nil)
	if status != http.StatusNoContent {
		t.Fatalf("DELETE /diary/entries = %d, want 204", status)
	}
	status, _ = doJSON(t, srv, http.MethodDelete, "/diary/entries/"+createdEntry.ID, loginResp.Token, nil)
	if status != http.StatusNotFound {
		t.Fatalf("重複 DELETE 應回 404，實際 %d", status)
	}

	// 7. 登出（204）→ 舊 token 失效（401）
	status, _ = doJSON(t, srv, http.MethodPost, "/auth/logout", loginResp.Token, nil)
	if status != http.StatusNoContent {
		t.Fatalf("POST /auth/logout = %d, want 204", status)
	}
	status, _ = doJSON(t, srv, http.MethodGet, "/auth/me", loginResp.Token, nil)
	if status != http.StatusUnauthorized {
		t.Fatalf("登出後應回 401，實際 %d", status)
	}
}

type endlessJSON struct {
	read   int64
	prefix string
}

func (e *endlessJSON) Read(p []byte) (int, error) {
	n := 0
	for ; n < len(p); n++ {
		if i := e.read + int64(n); i < int64(len(e.prefix)) {
			p[n] = e.prefix[i]
		} else {
			p[n] = 'a'
		}
	}
	e.read += int64(n)
	if e.read > 4<<20 {
		return n, io.EOF
	}
	return n, nil
}

func TestRequestBodyLimit(t *testing.T) {
	mux := http.NewServeMux()
	Register(mux, Options{})

	t.Run("超過上限回 413 且不讀完本文", func(t *testing.T) {
		body := &endlessJSON{prefix: `{"left":"`}
		req := httptest.NewRequest(http.MethodPost, "/invoices/parse", body)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("狀態 = %d，want 413；本文 %s", rec.Code, rec.Body)
		}
		var got map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if got["code"] != "REQUEST_TOO_LARGE" {
			t.Errorf("code = %v", got["code"])
		}
		if body.read > 2*MaxBodyBytes {
			t.Errorf("讀了 %d 位元組，上限 %d", body.read, MaxBodyBytes)
		}
	})

	t.Run("上限以內照常處理", func(t *testing.T) {
		left := strings.Repeat("a", MaxBodyBytes-100)
		req := httptest.NewRequest(http.MethodPost, "/invoices/parse",
			strings.NewReader(`{"left":"`+left+`","right":""}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotImplemented {
			t.Errorf("狀態 = %d，want 501（Phase 3 未實作）；本文 %s", rec.Code, rec.Body)
		}
	})

	t.Run("JSON 格式錯誤仍是 400", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/invoices/parse", strings.NewReader(`{"left":`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "INVALID_REQUEST") {
			t.Errorf("狀態 = %d；本文 %s", rec.Code, rec.Body)
		}
	})
}
