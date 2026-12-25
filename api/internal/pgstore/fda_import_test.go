package pgstore_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/your-org/diet-app/api/internal/pgstore"
	"github.com/your-org/diet-app/api/internal/product"
	"github.com/your-org/diet-app/api/internal/product/fda"
)

const fdaTestHeader = "食品分類,資料類別,整合編號,樣品名稱,俗名,樣品英文名稱,內容物描述,廢棄率,分析項分類,分析項,含量單位,每100克含量,樣本數,標準差,每單位含量,每單位重,每單位重含量\n"

// TestImportFDAFoods 驗證食藥署匯入的首次寫入、NULL 不變 0、反式脂肪精度保留、資料類別與英文名／廢棄率、
// 版本格式檢查、拒絕舊版覆蓋新版、同版重跑冪等、新版取代舊列並複製手動別名，以及 --retire-missing 下架舊食物。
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

	// 0. 不合法版本格式必須被拒絕
	for _, badVer := range []string{"20260701", "v1", "2026-02-30"} {
		if _, err := db.ImportFDAFoods(ctx, badVer, foodsV1, fda.ImportOptions{}); err == nil {
			t.Errorf("不合法版本 %q 應被拒絕", badVer)
		}
	}

	// 1. 首次匯入 v1
	rep1, err := db.ImportFDAFoods(ctx, "2026-07-01", foodsV1, fda.ImportOptions{})
	if err != nil {
		t.Fatalf("匯入 v1 失敗：%v", err)
	}
	if rep1.Inserted != 2 || rep1.Superseded != 0 || rep1.Skipped != 0 || rep1.Retired != 0 || rep1.AliasesAdded != 3 {
		t.Errorf("v1 摘要 = %+v, want Inserted=2 Superseded=0 Skipped=0 Retired=0 AliasesAdded=3", rep1)
	}

	// 透過 ai_food_items_v1 與 ItemService 確認 NULL 沒變成 0、反式脂肪為 0.0155、英文名／廢棄率／資料類別皆可讀
	svc := product.NewItemService(db.Items())
	searchRes, err := svc.Search(ctx, product.SearchFilter{Kind: product.KindFood, Query: "White rice"})
	if err != nil || searchRes.Total != 1 {
		t.Fatalf("以英文名 Search 白飯：res=%+v err=%v", searchRes, err)
	}
	riceV1 := searchRes.Items[0]
	if riceV1.NameEn != "White rice" || riceV1.RefuseRate != "0" || riceV1.DataCategory != product.DataCategorySampleBasic ||
		riceV1.Per100.EnergyKcal != "183" || riceV1.Per100.SaturatedFatG != "0" ||
		riceV1.Per100.TransFatG != "0.0155" || riceV1.Per100.SugarG != "" || riceV1.Per100.SodiumMg != "" {
		t.Errorf("白飯 v1 = %+v", riceV1)
	}
	var viewSugar *string
	var viewNameEn, viewRefuse, viewDataCat *string
	if err := conn.QueryRow(ctx, `SELECT sugar_g::text, name_en, refuse_rate::text, data_category FROM ai_food_items_v1 WHERE item_id = $1`, riceV1.Ref.ID).Scan(&viewSugar, &viewNameEn, &viewRefuse, &viewDataCat); err != nil {
		t.Fatal(err)
	}
	if viewSugar != nil || str(viewNameEn) != "White rice" || !sameNumber(t, viewRefuse, "0") || str(viewDataCat) != "sample_basic" {
		t.Errorf("ai_food_items_v1 白飯欄位不符：sugar=%v name_en=%v refuse=%v data_cat=%v", viewSugar, viewNameEn, viewRefuse, viewDataCat)
	}
	mangoRes, err := svc.Search(ctx, product.SearchFilter{Kind: product.KindFood, Query: "芒果平均值"})
	if err != nil || mangoRes.Total != 1 || mangoRes.Items[0].DataCategory != product.DataCategorySampleAverage || mangoRes.Items[0].RefuseRate != "32.5" {
		t.Errorf("芒果平均值欄位不符：%+v err=%v", mangoRes, err)
	}

	// 1b. 禁止匯入比現有有效版本更舊的新檔（從未匯過的 2026-06-01 不得蓋掉 2026-07-01）
	if _, err := db.ImportFDAFoods(ctx, "2026-06-01", foodsV1, fda.ImportOptions{}); err == nil {
		t.Error("匯入比現有有效版本更舊的 2026-06-01 應被拒絕")
	}

	// 2. 同版本重跑：應全部略過，不重複寫入
	repDup, err := db.ImportFDAFoods(ctx, "2026-07-01", foodsV1, fda.ImportOptions{})
	if err != nil {
		t.Fatalf("同版重跑失敗：%v", err)
	}
	if repDup.Inserted != 0 || repDup.Superseded != 0 || repDup.Skipped != 2 || repDup.Retired != 0 || repDup.AliasesAdded != 0 {
		t.Errorf("同版重跑摘要 = %+v, want Skipped=2 其餘 0", repDup)
	}

	// 3. 組員在工作台為白飯新增一筆手動別名
	if err := svc.AddAlias(ctx, riceV1.Ref, "家常白飯", userID); err != nil {
		t.Fatalf("新增手動別名：%v", err)
	}

	// 4. 匯入新版 v2（不開 RetireMissing）：更新白飯並新增香蕉；芒果平均值仍在
	v2CSV := fdaTestHeader + strings.Join([]string{
		`穀物類,樣品基本資料,A0100101,白飯,"白米飯, 稉米飯",White rice,煮熟白飯,0,一般成分,修正熱量,kcal,180,,,,,`,
		`水果類,樣品基本資料,C0100101,香蕉,芎蕉,Banana,去皮,38,一般成分,修正熱量,kcal,85,,,,,`,
	}, "\n") + "\n"
	foodsV2, warnings, err := fda.Parse(strings.NewReader(v2CSV))
	if err != nil || len(warnings) != 0 {
		t.Fatalf("Parse v2：err=%v warnings=%v", err, warnings)
	}
	rep2, err := db.ImportFDAFoods(ctx, "2026-10-05", foodsV2, fda.ImportOptions{})
	if err != nil {
		t.Fatalf("匯入 v2 失敗：%v", err)
	}
	if rep2.Inserted != 1 || rep2.Superseded != 1 || rep2.Skipped != 0 || rep2.Retired != 0 {
		t.Errorf("v2 摘要 = %+v, want Inserted=1 Superseded=1 Skipped=0 Retired=0", rep2)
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
	if !slices.Equal(riceV2.ManualAliases, []string{"家常白飯"}) {
		t.Errorf("新版白飯 ManualAliases = %v, want [家常白飯]", riceV2.ManualAliases)
	}
	var manualSource, manualBy string
	if err := conn.QueryRow(ctx, `SELECT source, created_by::text FROM food_aliases WHERE food_id = $1 AND alias = '家常白飯'`, riceV2.Ref.ID).Scan(&manualSource, &manualBy); err != nil {
		t.Fatalf("查複製後的手動別名：%v", err)
	}
	if manualSource != "manual" || manualBy != userID {
		t.Errorf("手動別名應保留 source=manual 與 created_by=%s，得到 %q %q", userID, manualSource, manualBy)
	}

	// 5. 嘗試重複匯入已被取代的舊版 v1 或中間未曾匯過的舊版 2026-08-01 → 皆須拒絕
	for _, oldVer := range []string{"2026-07-01", "2026-08-01"} {
		if _, err := db.ImportFDAFoods(ctx, oldVer, foodsV1, fda.ImportOptions{}); err == nil {
			t.Errorf("匯入舊版 %s 應回傳錯誤", oldVer)
		}
	}

	// 6. 以 --retire-missing 匯入 v3（只含白飯與香蕉，不含芒果平均值）→ 芒果平均值應被標記下架，且空清單須拒絕
	if _, err := db.ImportFDAFoods(ctx, "2027-01-05", nil, fda.ImportOptions{RetireMissing: true}); err == nil {
		t.Error("空清單開啟 RetireMissing 應回傳錯誤")
	}
	rep3, err := db.ImportFDAFoods(ctx, "2027-01-05", foodsV2, fda.ImportOptions{RetireMissing: true})
	if err != nil {
		t.Fatalf("匯入 v3（RetireMissing）失敗：%v", err)
	}
	if rep3.Inserted != 0 || rep3.Superseded != 2 || rep3.Skipped != 0 || rep3.Retired != 1 {
		t.Errorf("v3 摘要 = %+v, want Inserted=0 Superseded=2 Skipped=0 Retired=1", rep3)
	}
	var activeCount int
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM ai_food_items_v1 WHERE item_kind = 'food'`).Scan(&activeCount); err != nil {
		t.Fatal(err)
	}
	if activeCount != 2 {
		t.Errorf("下架後有效食物筆數 = %d, want 2", activeCount)
	}
	var mangoAliases int
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM ai_food_aliases_v1 WHERE alias = '芒果'`).Scan(&mangoAliases); err != nil {
		t.Fatal(err)
	}
	if mangoAliases != 0 {
		t.Errorf("下架的芒果別名不應再出現於 ai_food_aliases_v1，得到 %d", mangoAliases)
	}
}

// TestImportFDAFoodsConcurrentAddAlias 驗證新版匯入（FOR UPDATE）與同時在舊食物上新增手動別名（FOR SHARE）
// 不會發生漏複製：每次成功的 AddAlias 都必須出現在新版食物上，否則必須明確回傳 ErrNotFound。
func TestImportFDAFoodsConcurrentAddAlias(t *testing.T) {
	ctx := context.Background()
	dsn := createTestDatabase(t)
	db, err := pgstore.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)

	v1, _, err := fda.Parse(strings.NewReader(
		fdaTestHeader + "穀物類,樣品基本資料,A0100101,白飯,白米飯,White rice,,0,一般成分,修正熱量,kcal,183,,,,,\n",
	))
	if err != nil {
		t.Fatal(err)
	}
	v2, _, err := fda.Parse(strings.NewReader(
		fdaTestHeader + "穀物類,樣品基本資料,A0100101,白飯,白米飯,White rice,,0,一般成分,修正熱量,kcal,180,,,,,\n",
	))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ImportFDAFoods(ctx, "2026-07-01", v1, fda.ImportOptions{}); err != nil {
		t.Fatal(err)
	}

	svc := product.NewItemService(db.Items())
	res, err := svc.Search(ctx, product.SearchFilter{Kind: product.KindFood, Query: "白飯"})
	if err != nil || len(res.Items) != 1 {
		t.Fatalf("查 v1 白飯：%v %+v", err, res)
	}
	oldRef := res.Items[0].Ref

	const writers = 6
	start := make(chan struct{})
	var (
		wg        sync.WaitGroup
		mu        sync.Mutex
		succeeded []string
		importErr error
	)
	wg.Add(writers + 1)
	go func() {
		defer wg.Done()
		<-start
		_, importErr = db.ImportFDAFoods(ctx, "2026-10-05", v2, fda.ImportOptions{})
	}()
	for i := range writers {
		alias := fmt.Sprintf("併發別名%d", i)
		go func() {
			defer wg.Done()
			<-start
			err := svc.AddAlias(ctx, oldRef, alias, "")
			if err == nil {
				mu.Lock()
				succeeded = append(succeeded, alias)
				mu.Unlock()
				return
			}
			if !errors.Is(err, product.ErrNotFound) {
				t.Errorf("AddAlias(%s) 回傳非預期錯誤：%v", alias, err)
			}
		}()
	}
	close(start)
	wg.Wait()

	if importErr != nil {
		t.Fatalf("匯入 v2 失敗：%v", importErr)
	}
	after, err := svc.Search(ctx, product.SearchFilter{Kind: product.KindFood, Query: "白飯"})
	if err != nil || len(after.Items) != 1 {
		t.Fatalf("查 v2 白飯：%v %+v", err, after)
	}
	v2Item := after.Items[0]
	for _, a := range succeeded {
		if !slices.Contains(v2Item.Aliases, a) {
			t.Errorf("AddAlias(%q) 回傳成功卻未出現在新版白飯別名中：%v", a, v2Item.Aliases)
		}
	}
}
