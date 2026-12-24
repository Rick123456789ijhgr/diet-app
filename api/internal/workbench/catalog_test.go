package workbench

import (
	"context"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"google.golang.org/grpc/codes"

	api "github.com/your-org/diet-app/api/gen/openapi/workbenchapi"
	dietaiv1 "github.com/your-org/diet-app/api/gen/proto/dietai/v1"
	"github.com/your-org/diet-app/api/internal/auth"
	"github.com/your-org/diet-app/api/internal/auth/authtest"
	"github.com/your-org/diet-app/api/internal/platform/aiclient"
	"github.com/your-org/diet-app/api/internal/product"
)

func catalogTestServer(t *testing.T, ai *fakeAI, devTools bool, withCatalog bool) (*http.Client, string) {
	t.Helper()
	authSvc := auth.NewService(authtest.NewMemStore())
	if _, err := authSvc.CreateUser(context.Background(), "amy", "艾米", "long-enough-pw"); err != nil {
		t.Fatal(err)
	}
	opts := Options{Auth: authSvc, DevTools: devTools}
	if withCatalog {
		f, err := os.Open(filepath.Join("..", "..", "..", "ai", "src", "dietai", "adapters", "db", "sample_catalog.json"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		repo, err := product.LoadMemoryItems(f)
		if err != nil {
			t.Fatal(err)
		}
		opts.Catalog = product.NewItemService(repo)
	}
	srv := httptest.NewServer(NewHTTPHandler(NewService(ai), opts))
	t.Cleanup(srv.Close)
	jar, _ := cookiejar.New(nil)
	return &http.Client{Jar: jar}, srv.URL + "/workbench/v1"
}

func loginAmy(t *testing.T, c *http.Client, base string) {
	t.Helper()
	resp := do(t, c, base, call{method: "POST", path: "/auth/login", body: `{"username":"amy","password":"long-enough-pw"}`})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("登入失敗：%d", resp.StatusCode)
	}
	_ = resp.Body.Close()
}

func TestCatalogEndpoints(t *testing.T) {
	const foodID = "00000000-0000-4000-9000-000000000003" // 香蕉（有缺值）
	const prodID = "00000000-0000-4000-8000-000000000002" // 原味優酪乳

	energy := "85"
	cat := "水果類"
	nameEn := "Banana"
	refuse := "38"
	dataCat := "sample_basic"
	src := "fda_tw"
	ai := &fakeAI{
		catalogItem: func(r *dietaiv1.GetCatalogItemRequest) (*dietaiv1.GetCatalogItemResponse, error) {
			if r.GetKind() == "food" && r.GetId() == foodID {
				return &dietaiv1.GetCatalogItemResponse{
					Found: true,
					Item: &dietaiv1.CatalogItem{
						Kind: "food", Id: foodID, Name: "香蕉", NameEn: &nameEn, Category: &cat, DataCategory: &dataCat, Unit: "g", RefuseRate: &refuse,
						Per_100:       &dietaiv1.CatalogPer100{EnergyKcal: &energy},
						Per_100Source: &src, Aliases: []string{"芎蕉"},
					},
				}, nil
			}
			return &dietaiv1.GetCatalogItemResponse{Found: false}, nil
		},
	}

	c, base := catalogTestServer(t, ai, true, true)

	// 1. 未登入一律 401
	for _, req := range []call{
		{method: "GET", path: "/catalog/items"},
		{method: "GET", path: "/catalog/items/food/" + foodID},
		{method: "POST", path: "/catalog/items/food/" + foodID + "/aliases", body: `{"alias":"香蕉"}`},
		{method: "DELETE", path: "/catalog/items/food/" + foodID + "/aliases?alias=香蕉"},
		{method: "GET", path: "/catalog/items/food/" + foodID + "/python"},
	} {
		resp := do(t, c, base, req)
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s %s 未登入 = %d, want 401", req.method, req.path, resp.StatusCode)
		}
		_ = resp.Body.Close()
	}

	loginAmy(t, c, base)

	// 2. 搜尋全部＋篩選＋別名搜尋
	resp := do(t, c, base, call{method: "GET", path: "/catalog/items?limit=5"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("search = %d", resp.StatusCode)
	}
	gotSearch := decode[api.CatalogSearchResponse](t, resp)
	if gotSearch.Total != 20 || len(gotSearch.Items) != 5 {
		t.Errorf("search 全部：total=%d len=%d", gotSearch.Total, len(gotSearch.Items))
	}

	resp = do(t, c, base, call{method: "GET", path: "/catalog/items?kind=product&q=優酪乳"})
	gotProd := decode[api.CatalogSearchResponse](t, resp)
	if gotProd.Total != 1 || gotProd.Items[0].Id != prodID {
		t.Errorf("search 產品別名：%+v", gotProd)
	}

	// 3. 取得單一品項詳情（缺值欄位為 nil，不是 "0"）
	resp = do(t, c, base, call{method: "GET", path: "/catalog/items/food/" + foodID})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get = %d", resp.StatusCode)
	}
	banana := decode[api.CatalogItem](t, resp)
	if banana.Name != "香蕉" || banana.Per100.EnergyKcal == nil || *banana.Per100.EnergyKcal != "85" || banana.Per100.TransFatG != nil {
		t.Errorf("香蕉 = %+v", banana)
	}

	// 找不到品項 → 404
	resp = do(t, c, base, call{method: "GET", path: "/catalog/items/product/" + foodID})
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("查無品項 = %d, want 404", resp.StatusCode)
	}
	_ = resp.Body.Close()

	// 4. 新增別名：201 → 重複 409 ALIAS_EXISTS → 空白 400 INVALID_ALIAS
	resp = do(t, c, base, call{method: "POST", path: "/catalog/items/food/" + foodID + "/aliases", body: `{"alias":"  黃香蕉  "}`})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("add alias = %d", resp.StatusCode)
	}
	updated := decode[api.CatalogItem](t, resp)
	if !slices.Contains(updated.Aliases, "黃香蕉") {
		t.Errorf("新增後應含黃香蕉：%v", updated.Aliases)
	}

	resp = do(t, c, base, call{method: "POST", path: "/catalog/items/food/" + foodID + "/aliases", body: `{"alias":"黃　香 蕉"}`})
	if resp.StatusCode != http.StatusConflict || decode[api.Error](t, resp).Code != "ALIAS_EXISTS" {
		t.Errorf("重複別名應回 409 ALIAS_EXISTS，得到 %d", resp.StatusCode)
	}

	resp = do(t, c, base, call{method: "POST", path: "/catalog/items/food/" + foodID + "/aliases", body: `{"alias":"   "}`})
	if resp.StatusCode != http.StatusBadRequest || decode[api.Error](t, resp).Code != "INVALID_ALIAS" {
		t.Errorf("空白別名應回 400 INVALID_ALIAS，得到 %d", resp.StatusCode)
	}

	// 4b. 刪除別名：食藥署俗名回 409 ALIAS_NOT_MANUAL；手動別名 200 刪除；重刪回 404 ALIAS_NOT_FOUND
	resp = do(t, c, base, call{method: "DELETE", path: "/catalog/items/food/" + foodID + "/aliases?alias=芎蕉"})
	if resp.StatusCode != http.StatusConflict || decode[api.Error](t, resp).Code != "ALIAS_NOT_MANUAL" {
		t.Errorf("刪食藥署俗名應回 409 ALIAS_NOT_MANUAL，得到 %d", resp.StatusCode)
	}

	resp = do(t, c, base, call{method: "DELETE", path: "/catalog/items/food/" + foodID + "/aliases?alias=黃香蕉"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("刪除手動別名 = %d", resp.StatusCode)
	}
	afterDel := decode[api.CatalogItem](t, resp)
	if slices.Contains(afterDel.Aliases, "黃香蕉") || afterDel.ManualAliases == nil || len(*afterDel.ManualAliases) != 0 {
		t.Errorf("刪除後應移除黃香蕉：aliases=%v manual=%v", afterDel.Aliases, afterDel.ManualAliases)
	}

	resp = do(t, c, base, call{method: "DELETE", path: "/catalog/items/food/" + foodID + "/aliases?alias=黃香蕉"})
	if resp.StatusCode != http.StatusNotFound || decode[api.Error](t, resp).Code != "ALIAS_NOT_FOUND" {
		t.Errorf("重刪應回 404 ALIAS_NOT_FOUND，得到 %d", resp.StatusCode)
	}

	// 5. Python 對照端點：found=true（含英文名、廢棄率、資料類別）與 found=false
	resp = do(t, c, base, call{method: "GET", path: "/catalog/items/food/" + foodID + "/python"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("python = %d", resp.StatusCode)
	}
	py := decode[api.PythonCatalogItemResponse](t, resp)
	if !py.Found || py.Item == nil || py.Item.Name != "香蕉" || py.Item.Per100.TransFatG != nil ||
		py.Item.NameEn == nil || *py.Item.NameEn != "Banana" ||
		py.Item.RefuseRate == nil || *py.Item.RefuseRate != "38" ||
		py.Item.DataCategory == nil || *py.Item.DataCategory != api.SampleBasic {
		t.Errorf("Python 回傳 = %+v", py)
	}

	resp = do(t, c, base, call{method: "GET", path: "/catalog/items/product/" + prodID + "/python"})
	pyMiss := decode[api.PythonCatalogItemResponse](t, resp)
	if pyMiss.Found || pyMiss.Item != nil {
		t.Errorf("Python 查無品項應回 found=false：%+v", pyMiss)
	}
}

func TestCatalogErrorsAndDevToolsOff(t *testing.T) {
	const foodID = "00000000-0000-4000-9000-000000000001"

	// 1. 沒設資料庫（Catalog == nil）→ 503 DB_UNAVAILABLE；沒開 DevTools → /python 回 404
	c, base := catalogTestServer(t, &fakeAI{}, false, false)
	loginAmy(t, c, base)

	resp := do(t, c, base, call{method: "GET", path: "/catalog/items"})
	if resp.StatusCode != http.StatusServiceUnavailable || decode[api.Error](t, resp).Code != "DB_UNAVAILABLE" {
		t.Errorf("無資料庫應回 503 DB_UNAVAILABLE，得到 %d", resp.StatusCode)
	}

	resp = do(t, c, base, call{method: "GET", path: "/catalog/items/food/" + foodID + "/python"})
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("未開開發模式 /python 應回 404，得到 %d", resp.StatusCode)
	}
	_ = resp.Body.Close()

	// 2. Python 未開開發模式（Unimplemented）→ 502 AI_NOT_DEV_MODE
	aiNotDev := &fakeAI{
		catalogItem: func(*dietaiv1.GetCatalogItemRequest) (*dietaiv1.GetCatalogItemResponse, error) {
			return nil, &aiclient.Error{Code: codes.Unimplemented, Reason: "UNIMPLEMENTED", Message: "unimplemented"}
		},
	}
	c2, base2 := catalogTestServer(t, aiNotDev, true, true)
	loginAmy(t, c2, base2)
	resp = do(t, c2, base2, call{method: "GET", path: "/catalog/items/food/" + foodID + "/python"})
	if resp.StatusCode != http.StatusBadGateway || decode[api.Error](t, resp).Code != "AI_NOT_DEV_MODE" {
		t.Errorf("Python 未開開發模式應回 502 AI_NOT_DEV_MODE，得到 %d", resp.StatusCode)
	}

	// 3. Python 未設唯讀資料庫（Unavailable / DB_UNAVAILABLE）→ 503 DB_UNAVAILABLE
	aiNoDB := &fakeAI{
		catalogItem: func(*dietaiv1.GetCatalogItemRequest) (*dietaiv1.GetCatalogItemResponse, error) {
			return nil, &aiclient.Error{Code: codes.Unavailable, Reason: "DB_UNAVAILABLE", Message: "未設定 DATABASE_URL"}
		},
	}
	c3, base3 := catalogTestServer(t, aiNoDB, true, true)
	loginAmy(t, c3, base3)
	resp = do(t, c3, base3, call{method: "GET", path: "/catalog/items/food/" + foodID + "/python"})
	if resp.StatusCode != http.StatusServiceUnavailable || decode[api.Error](t, resp).Code != "DB_UNAVAILABLE" {
		t.Errorf("Python 無資料庫應回 503 DB_UNAVAILABLE，得到 %d", resp.StatusCode)
	}
}
