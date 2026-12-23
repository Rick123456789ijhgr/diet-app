package pgstore_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/your-org/diet-app/api/internal/pgstore"
	"github.com/your-org/diet-app/api/internal/product"
	"github.com/your-org/diet-app/api/internal/product/fda"
)

const fdaTestHeader = "食品分類,資料類別,整合編號,樣品名稱,俗名,樣品英文名稱,內容物描述,廢棄率,分析項分類,分析項,含量單位,每100克含量,樣本數,標準差,每單位含量,每單位重,每單位重含量\n"

// TestImportFDAFoods 驗證食藥署匯入的首次寫入、NULL 不變 0、反式脂肪精度保留、同版重跑冪等、
// 新版取代舊列並複製手動別名，以及透過 ai_food_items_v1／ai_food_aliases_v1 查詢正確。
func TestImportFDAFoods(t *testing.T) {
	ctx := context.Background()
	dsn := createTestDatabase(t)
	db, err := pgstore.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)

	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)

	var userID string
	if err := conn.QueryRow(ctx, `INSERT INTO users (username, password_hash, display_name) VALUES ('tester', 'x', '測試員') RETURNING id::text`).Scan(&userID); err != nil {
		t.Fatal(err)
	}

	v1CSV := "\uFEFF" + fdaTestHeader + strings.Join([]string{
		`穀物類,樣品基本資料,A0100101,白飯,"白米飯, 熟白飯",White rice,煮熟白飯,0,一般成分,熱量,kcal,190,,,,,`,
		`穀物類,樣品基本資料,A0100101,白飯,"白米飯, 熟白飯",White rice,煮熟白飯,0,一般成分,修正熱量,kcal,183,,,,,`,
		`穀物類,樣品基本資料,A0100101,白飯,"白米飯, 熟白飯",White rice,煮熟白飯,0,一般成分,粗蛋白,g,3.1,,,,,`,
		`穀物類,樣品基本資料,A0100101,白飯,"白米飯, 熟白飯",White rice,煮熟白飯,0,一般成分,飽和脂肪,g,未檢出,,,,,`,
		`穀物類,樣品基本資料,A0100101,白飯,"白米飯, 熟白飯",White rice,煮熟白飯,0,一般成分,反式脂肪,mg,15.5,,,,,`,
		`穀物類,樣品基本資料,A0100101,白飯,"白米飯, 熟白飯",White rice,煮熟白飯,0,一般成分,糖質總量,g,,,,,,`,
		`水果類,樣品平均值,C0990101,芒果平均值(西洋種),芒果,Mango average,去皮,32.5,一般成分,修正熱量,kcal,50,,,,,`,
	}, "\n") + "\n"

	foodsV1, warnings, err := fda.Parse(strings.NewReader(v1CSV))
	if err != nil || len(warnings) != 0 {
		t.Fatalf("Parse v1：err=%v warnings=%v", err, warnings)
	}

	// 1. 首次匯入 v1
	rep1, err := db.ImportFDAFoods(ctx, "2026-07-01", foodsV1)
	if err != nil {
		t.Fatalf("匯入 v1 失敗：%v", err)
	}
	if rep1.Inserted != 2 || rep1.Superseded != 0 || rep1.Skipped != 0 || rep1.AliasesAdded != 3 {
		t.Errorf("v1 摘要 = %+v, want Inserted=2 Superseded=0 Skipped=0 AliasesAdded=3", rep1)
	}

	// 透過 ai_food_items_v1 與 ItemService 確認 NULL 沒變成 0、反式脂肪為 0.0155、廢棄率與英文名正確
	svc := product.NewItemService(db.Items())
	searchRes, err := svc.Search(ctx, product.SearchFilter{Kind: product.KindFood, Query: "白米飯"})
	if err != nil || searchRes.Total != 1 {
		t.Fatalf("Search 白米飯：res=%+v err=%v", searchRes, err)
	}
	riceV1 := searchRes.Items[0]
	if riceV1.Per100.EnergyKcal != "183" || riceV1.Per100.SaturatedFatG != "0" ||
		riceV1.Per100.TransFatG != "0.0155" || riceV1.Per100.SugarG != "" || riceV1.Per100.SodiumMg != "" {
		t.Errorf("白飯 v1 營養素 = %+v", riceV1.Per100)
	}
	var viewSugar *string
	var nameEn, refuseRate *string
	if err := conn.QueryRow(ctx, `SELECT sugar_g::text FROM ai_food_items_v1 WHERE item_id = $1`, riceV1.Ref.ID).Scan(&viewSugar); err != nil {
		t.Fatal(err)
	}
	if viewSugar != nil {
		t.Errorf("ai_food_items_v1 的缺值糖應為 NULL，得到 %q", *viewSugar)
	}
	if err := conn.QueryRow(ctx, `SELECT name_en, refuse_rate::text FROM foods WHERE source_code = 'C0990101' AND superseded_at IS NULL`).Scan(&nameEn, &refuseRate); err != nil {
		t.Fatal(err)
	}
	if nameEn == nil || *nameEn != "Mango average" || refuseRate == nil || *refuseRate != "32.5" {
		t.Errorf("芒果英文名／廢棄率不符：nameEn=%v refuseRate=%v", nameEn, refuseRate)
	}

	// 2. 同版本重跑：應全部略過，不重複寫入
	repDup, err := db.ImportFDAFoods(ctx, "2026-07-01", foodsV1)
	if err != nil {
		t.Fatalf("同版重跑失敗：%v", err)
	}
	if repDup.Inserted != 0 || repDup.Superseded != 0 || repDup.Skipped != 2 || repDup.AliasesAdded != 0 {
		t.Errorf("同版重跑摘要 = %+v, want Skipped=2 其餘 0", repDup)
	}

	// 3. 組員在工作台為白飯新增一筆手動別名
	if err := svc.AddAlias(ctx, riceV1.Ref, "家常白飯", userID); err != nil {
		t.Fatalf("新增手動別名：%v", err)
	}

	// 4. 匯入新版 v2：更新白飯（熱量 180、新增俗名「稉米飯」）並新增香蕉
	v2CSV := fdaTestHeader + strings.Join([]string{
		`穀物類,樣品基本資料,A0100101,白飯,"白米飯, 稉米飯",White rice,煮熟白飯,0,一般成分,修正熱量,kcal,180,,,,,`,
		`水果類,樣品基本資料,C0100101,香蕉,芎蕉,Banana,去皮,38,一般成分,修正熱量,kcal,85,,,,,`,
	}, "\n") + "\n"
	foodsV2, warnings, err := fda.Parse(strings.NewReader(v2CSV))
	if err != nil || len(warnings) != 0 {
		t.Fatalf("Parse v2：err=%v warnings=%v", err, warnings)
	}
	rep2, err := db.ImportFDAFoods(ctx, "2026-10-05", foodsV2)
	if err != nil {
		t.Fatalf("匯入 v2 失敗：%v", err)
	}
	if rep2.Inserted != 1 || rep2.Superseded != 1 || rep2.Skipped != 0 {
		t.Errorf("v2 摘要 = %+v, want Inserted=1 Superseded=1 Skipped=0", rep2)
	}

	// 舊版白飯已失效、查詢時回傳新版且保留手動別名（含 created_by）與新舊俗名
	if _, err := svc.Item(ctx, riceV1.Ref); err == nil {
		t.Errorf("舊版白飯應已失效，不應查到")
	}
	riceRes, err := svc.Search(ctx, product.SearchFilter{Kind: product.KindFood, Query: "家常白飯"})
	if err != nil || riceRes.Total != 1 {
		t.Fatalf("以手動別名查新版白飯：res=%+v err=%v", riceRes, err)
	}
	riceV2 := riceRes.Items[0]
	if riceV2.Ref.ID == riceV1.Ref.ID || riceV2.Per100.EnergyKcal != "180" {
		t.Errorf("應讀到新版白飯：%+v", riceV2)
	}
	for _, wantAlias := range []string{"白米飯", "稉米飯", "熟白飯", "家常白飯"} {
		if !slices.Contains(riceV2.Aliases, wantAlias) {
			t.Errorf("新版白飯缺少別名 %q：%v", wantAlias, riceV2.Aliases)
		}
	}
	var manualSource, manualBy string
	if err := conn.QueryRow(ctx, `SELECT source, created_by::text FROM food_aliases WHERE food_id = $1 AND alias = '家常白飯'`, riceV2.Ref.ID).Scan(&manualSource, &manualBy); err != nil {
		t.Fatalf("查複製後的手動別名：%v", err)
	}
	if manualSource != "manual" || manualBy != userID {
		t.Errorf("手動別名應保留 source=manual 與 created_by=%s，得到 %q %q", userID, manualSource, manualBy)
	}

	// ai_food_items_v1 只列出 3 筆目前有效食物（白飯 v2、芒果平均值 v1、香蕉 v2）
	var activeCount int
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM ai_food_items_v1 WHERE item_kind = 'food'`).Scan(&activeCount); err != nil {
		t.Fatal(err)
	}
	if activeCount != 3 {
		t.Errorf("有效食物筆數 = %d, want 3", activeCount)
	}

	// 5. 嘗試重複匯入已被取代的舊版 v1 → 應拒絕並回傳錯誤
	if _, err := db.ImportFDAFoods(ctx, "2026-07-01", foodsV1); err == nil {
		t.Error("重複匯入已被取代的舊版應回傳錯誤")
	}
}
