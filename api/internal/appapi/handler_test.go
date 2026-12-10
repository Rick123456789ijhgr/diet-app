package appapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/your-org/diet-app/api/internal/barcode"
	"github.com/your-org/diet-app/api/internal/product"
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

func TestGetProductByBarcode(t *testing.T) {
	srv := newServer(t, barcode.NewService(fakeFinder{}))
	tests := []struct {
		name, code string
		status     int
		wantCode   string // 錯誤代碼；200 時為空
		wantGTIN   string // 404 時的 gtin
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
				// 數值必須是字串，不是 JSON 數字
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

// endlessJSON 產生一個不會結束的 JSON 字串本文（`{"left":"aaaa…`），並記錄被讀了多少位元組。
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
	if e.read > 4<<20 { // 安全閥：沒有上限時讀到 4 MiB 就結束，測試很快失敗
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
		// MaxBytesReader 讀到上限就停；多讀的部分只會是解碼器的一個緩衝區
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
