package pgstore_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/your-org/diet-app/api/internal/appapi"
	"github.com/your-org/diet-app/api/internal/auth"
	"github.com/your-org/diet-app/api/internal/barcode"
	"github.com/your-org/diet-app/api/internal/coldstart"
	"github.com/your-org/diet-app/api/internal/coldstart/coldstarttest"
	"github.com/your-org/diet-app/api/internal/product"
)

// TestBarcodeLookupEndToEnd 以真實資料庫跑完整的條碼查詢：冷啟動確認產品 → 修正一次數值 →
// 經 HTTP GET /products/by-barcode/{code} 查詢（與 cmd/server 相同的組裝方式）。
// 放在 pgstore_test 是為了共用 openTestDB；需要 TEST_DATABASE_URL。
func TestBarcodeLookupEndToEnd(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	user, err := auth.NewService(db).CreateUser(ctx, "cara", "卡拉", "long-enough-pw")
	if err != nil {
		t.Fatal(err)
	}
	cs := coldstart.NewService(db, coldstarttest.NewMemObjects(), coldstarttest.FakePreprocessor{}, nil)
	confirm := func(draft coldstart.Draft, req coldstart.ConfirmRequest) coldstart.Product {
		t.Helper()
		sub, err := cs.Create(ctx, user.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, k := range coldstart.Kinds {
			if _, err := cs.UploadImage(ctx, sub.ID, k, pngBytes(t, 40, 30)); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := cs.SaveDraft(ctx, sub.ID, draft, ""); err != nil {
			t.Fatal(err)
		}
		_, p, err := cs.Confirm(ctx, user.ID, sub.ID, req, "")
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	created := confirm(fullDraft("036000291452"), coldstart.ConfirmRequest{Mode: coldstart.ModeCreate})
	revised := fullDraft("036000291452")
	revised.Nutrition.Per100.SodiumMg, revised.Nutrition.PerServing.SodiumMg = f(520), f(156)
	confirm(revised, coldstart.ConfirmRequest{Mode: coldstart.ModeReviseNutrition, ProductID: created.ID})

	mux := http.NewServeMux()
	appapi.Register(mux, appapi.Options{Barcode: barcode.NewService(product.NewService(db.Products()))})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	get := func(code string) (int, map[string]any) {
		t.Helper()
		resp, err := http.Get(srv.URL + "/products/by-barcode/" + code)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var body map[string]any
		if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode, body
	}

	// UPC-A 與 EAN-13 寫法查到同一產品，只有修正後的營養標示
	for _, code := range []string{"036000291452", "0036000291452"} {
		status, body := get(code)
		if status != http.StatusOK || body["id"] != created.ID || body["serving_size"] != "30" || body["brand"] != "測試" {
			t.Fatalf("GET %s = %d %v", code, status, body)
		}
		nutrition := body["nutrition"].([]any)
		if len(nutrition) != 2 {
			t.Fatalf("GET %s：應只有兩筆有效的營養標示，得到 %v", code, nutrition)
		}
		perServing, per100 := nutrition[0].(map[string]any), nutrition[1].(map[string]any)
		if perServing["basis"] != "per_serving" || perServing["sodium_mg"] != "156" || perServing["protein_g"] != "2.1" ||
			per100["basis"] != "per_100" || per100["sodium_mg"] != "520" {
			t.Errorf("GET %s 營養標示 = %v", code, nutrition)
		}
	}

	if status, body := get("4710088410108"); status != http.StatusNotFound || body["gtin"] != "04710088410108" {
		t.Errorf("查不到 = %d %v", status, body)
	}
	if status, body := get("2012345678903"); status != http.StatusBadRequest || body["code"] != "BARCODE_STORE_CODE" {
		t.Errorf("店內碼 = %d %v", status, body)
	}
}
