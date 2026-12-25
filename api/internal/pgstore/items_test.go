package pgstore_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/your-org/diet-app/api/internal/pgstore"
	"github.com/your-org/diet-app/api/internal/product"
)

// TestItemRepositoryMatchesViews 驗證 Go 的 ItemService.Item 與資料庫 ai_food_items_v1／
// ai_food_aliases_v1 結果一致（包含每份換算、循環小數、ml 不換算、缺值為空、被取代資料不出現）。
func TestItemRepositoryMatchesViews(t *testing.T) {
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

	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := conn.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s：%v", sql, err)
		}
	}
	insertID := func(sql string, args ...any) string {
		t.Helper()
		var v string
		if err := conn.QueryRow(ctx, sql+" RETURNING id::text", args...).Scan(&v); err != nil {
			t.Fatalf("%s：%v", sql, err)
		}
		return v
	}

	user := insertID(`INSERT INTO users (username, password_hash, display_name) VALUES ('tester', 'x', '測試')`)
	addProduct := func(gtin, name string, brand *string, unit string, serving *string) string {
		return insertID(`INSERT INTO products (gtin, barcode, name, brand, content_unit, serving_size, source, created_by)
			VALUES ($1, $1, $2, $3, $4, $5::text::numeric, 'coldstart', $6)`, gtin, name, brand, unit, serving, user)
	}
	addFacts := func(p, basis, energy, protein string, superseded bool) {
		exec(`INSERT INTO nutrition_facts (product_id, basis, energy_kcal, protein_g, fat_g, saturated_fat_g,
			trans_fat_g, carbohydrate_g, sugar_g, sodium_mg, confirmed_by, superseded_at)
			VALUES ($1, $2, $3::text::numeric, $4::text::numeric, 1, 0.5, 0, 10, 2, 50, $5, CASE WHEN $6::bool THEN now() END)`,
			p, basis, energy, protein, user, superseded)
	}

	labelML := addProduct("00000000000017", "無糖優酪乳", s("某品牌"), "ml", s("200"))
	addFacts(labelML, "per_100", "999", "9", true) // 已被取代
	addFacts(labelML, "per_100", "62.5", "3.2", false)
	addFacts(labelML, "per_serving", "125", "6.4", false) // 有每 100 標示時優先用每 100

	derivedExact := addProduct("00000000000024", "小餅乾", nil, "g", s("25"))
	addFacts(derivedExact, "per_serving", "120", "2.5", false)

	derivedRepeating := addProduct("00000000000031", "堅果飲", s("堅果牌"), "ml", s("30"))
	addFacts(derivedRepeating, "per_serving", "100", "3.1", false) // 100 * 100 / 30 循環小數，且 ml 不換算成 g

	noServing := addProduct("00000000000048", "無份量餅乾", nil, "g", nil)
	addFacts(noServing, "per_serving", "100", "2", false)

	bare := addProduct("00000000000055", "無標示產品", nil, "g", nil)

	food := insertID(`INSERT INTO foods (source, source_code, source_version, name, name_en, category, data_category, refuse_rate, energy_kcal, protein_g, trans_fat_g)
		VALUES ('fda_tw', 'A0100101', '2026-10-05', '白飯', 'White rice', '穀物類', 'sample_basic', 0, 183, 3.1, 0.015)`)
	oldFood := insertID(`INSERT INTO foods (source, source_code, source_version, name, energy_kcal, superseded_at)
		VALUES ('fda_tw', 'A0100101', '2026-07-01', '白飯', 180, now())`)

	exec(`INSERT INTO food_aliases (product_id, alias, normalized, source, created_by) VALUES ($1, '優酪乳', '優酪乳', 'manual', $2)`, labelML, user)
	exec(`INSERT INTO food_aliases (food_id, alias, normalized, source) VALUES ($1, '白米飯', '白米飯', 'fda_common_name')`, food)
	exec(`INSERT INTO food_aliases (food_id, alias, normalized, source) VALUES ($1, '舊名', '舊名', 'fda_common_name')`, oldFood)

	// 讀取 view 全部列，逐筆與 Go ItemService 比對
	type viewRow struct {
		ref          product.ItemRef
		name         string
		nameEn       *string
		brand        *string
		category     *string
		dataCategory *string
		gtin         *string
		unit         string
		serving      *string
		refuseRate   *string
		nutrients    [8]*string
		per100Source *string
	}
	rows, err := conn.Query(ctx, `
		SELECT item_kind, item_id::text, name, brand, category, gtin, unit, serving_size::text,
		       energy_kcal::text, protein_g::text, fat_g::text, saturated_fat_g::text,
		       trans_fat_g::text, carbohydrate_g::text, sugar_g::text, sodium_mg::text,
		       per_100_source, name_en, refuse_rate::text, data_category
		FROM ai_food_items_v1`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var viewItems []viewRow
	for rows.Next() {
		var r viewRow
		var kind string
		if err := rows.Scan(&kind, &r.ref.ID, &r.name, &r.brand, &r.category, &r.gtin, &r.unit, &r.serving,
			&r.nutrients[0], &r.nutrients[1], &r.nutrients[2], &r.nutrients[3],
			&r.nutrients[4], &r.nutrients[5], &r.nutrients[6], &r.nutrients[7],
			&r.per100Source, &r.nameEn, &r.refuseRate, &r.dataCategory); err != nil {
			t.Fatal(err)
		}
		r.ref.Kind = product.ItemKind(kind)
		viewItems = append(viewItems, r)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(viewItems) != 6 {
		t.Fatalf("view 品項數 = %d, want 6", len(viewItems))
	}

	viewAliases := map[product.ItemRef][]string{}
	arows, err := conn.Query(ctx, `SELECT item_kind, item_id::text, alias FROM ai_food_aliases_v1`)
	if err != nil {
		t.Fatal(err)
	}
	defer arows.Close()
	for arows.Next() {
		var kind, id, alias string
		if err := arows.Scan(&kind, &id, &alias); err != nil {
			t.Fatal(err)
		}
		ref := product.ItemRef{Kind: product.ItemKind(kind), ID: id}
		viewAliases[ref] = append(viewAliases[ref], alias)
	}
	if err := arows.Err(); err != nil {
		t.Fatal(err)
	}

	svc := product.NewItemService(db.Items())
	for _, vr := range viewItems {
		got, err := svc.Item(ctx, vr.ref)
		if err != nil {
			t.Fatalf("Item(%+v)：%v", vr.ref, err)
		}
		if got.Name != vr.name || got.NameEn != str(vr.nameEn) || got.Brand != str(vr.brand) || got.Category != str(vr.category) ||
			string(got.DataCategory) != str(vr.dataCategory) ||
			got.GTIN != str(vr.gtin) || got.Unit != vr.unit || string(got.Per100Source) != str(vr.per100Source) {
			t.Errorf("%+v 基本欄位與 view 不符：got=%+v view=%+v", vr.ref, got, vr)
		}
		if !sameNumber(t, vr.serving, got.ServingSize) || !sameNumber(t, vr.refuseRate, got.RefuseRate) {
			t.Errorf("%+v serving_size/refuse_rate：got=(%q,%q) view=(%q,%q)", vr.ref, got.ServingSize, got.RefuseRate, str(vr.serving), str(vr.refuseRate))
		}
		gotVals := [8]string{
			got.Per100.EnergyKcal, got.Per100.ProteinG, got.Per100.FatG, got.Per100.SaturatedFatG,
			got.Per100.TransFatG, got.Per100.CarbohydrateG, got.Per100.SugarG, got.Per100.SodiumMg,
		}
		for i := range gotVals {
			if !sameNumber(t, vr.nutrients[i], gotVals[i]) {
				t.Errorf("%+v 營養素[%d]：got=%q view=%q", vr.ref, i, gotVals[i], str(vr.nutrients[i]))
			}
		}
		gotAliases := slices.Clone(got.Aliases)
		wantAliases := slices.Clone(viewAliases[vr.ref])
		slices.Sort(gotAliases)
		slices.Sort(wantAliases)
		if !slices.Equal(gotAliases, wantAliases) {
			t.Errorf("%+v 別名：got=%v view=%v", vr.ref, gotAliases, wantAliases)
		}
	}

	// 特別確認重點情境
	if got, _ := svc.Item(ctx, product.ItemRef{Kind: product.KindProduct, ID: derivedExact}); got.Per100Source != product.SourceDerivedFromServing || got.Per100.EnergyKcal != "480" {
		t.Errorf("每份換算（整除）= %+v", got)
	}
	if got, _ := svc.Item(ctx, product.ItemRef{Kind: product.KindProduct, ID: derivedRepeating}); got.Unit != "ml" || got.Per100Source != product.SourceDerivedFromServing {
		t.Errorf("ml 產品應維持 ml 不換算成 g：%v", got)
	}
	if got, _ := svc.Item(ctx, product.ItemRef{Kind: product.KindProduct, ID: bare}); got.Per100Source != "" || got.Per100.EnergyKcal != "" {
		t.Errorf("無標示產品應回空值：%v", got)
	}
	if got, _ := svc.Item(ctx, product.ItemRef{Kind: product.KindFood, ID: food}); got.Per100.SugarG != "" || got.Per100.TransFatG != "0.015" {
		t.Errorf("食物缺值與不捨入：%+v", got)
	}

	// 被取代的食物、不存在的 ID、種類對調皆回 ErrNotFound
	for _, ref := range []product.ItemRef{
		{Kind: product.KindFood, ID: oldFood},
		{Kind: product.KindProduct, ID: food},
		{Kind: product.KindFood, ID: labelML},
		{Kind: product.KindProduct, ID: "00000000-0000-4000-8000-000000000099"},
	} {
		if _, err := svc.Item(ctx, ref); !errors.Is(err, product.ErrNotFound) {
			t.Errorf("Item(%+v) = %v, want ErrNotFound", ref, err)
		}
	}
}

// TestItemRepositoryAddAlias 驗證別名寫入、正規化重複（ALIAS_EXISTS），以及不存在或已取代品項回 ErrNotFound。
func TestItemRepositoryAddAlias(t *testing.T) {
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

	insertID := func(sql string, args ...any) string {
		t.Helper()
		var v string
		if err := conn.QueryRow(ctx, sql+" RETURNING id::text", args...).Scan(&v); err != nil {
			t.Fatalf("%s：%v", sql, err)
		}
		return v
	}

	user := insertID(`INSERT INTO users (username, password_hash, display_name) VALUES ('tester', 'x', '測試')`)
	prod := insertID(`INSERT INTO products (gtin, barcode, name, content_unit, source, created_by)
		VALUES ('00000000000017', '00000000000017', '原味優酪乳', 'ml', 'coldstart', $1)`, user)
	food := insertID(`INSERT INTO foods (source, source_code, source_version, name, energy_kcal)
		VALUES ('fda_tw', 'A0100101', '2026-10-05', '白飯', 183)`)
	oldFood := insertID(`INSERT INTO foods (source, source_code, source_version, name, energy_kcal, superseded_at)
		VALUES ('fda_tw', 'A0100101', '2026-07-01', '白飯', 180, now())`)

	svc := product.NewItemService(db.Items())
	prodRef := product.ItemRef{Kind: product.KindProduct, ID: prod}
	foodRef := product.ItemRef{Kind: product.KindFood, ID: food}

	// 新增產品與食物別名（含 created_by 有值與空字串）
	if err := svc.AddAlias(ctx, prodRef, "  AB 優酪乳  ", user); err != nil {
		t.Fatalf("新增產品別名：%v", err)
	}
	if err := svc.AddAlias(ctx, foodRef, "白米飯", ""); err != nil {
		t.Fatalf("新增食物別名：%v", err)
	}

	// 經 ItemService 與 ai_food_aliases_v1 都查得到
	if got, err := svc.Item(ctx, prodRef); err != nil || !slices.Equal(got.Aliases, []string{"AB 優酪乳"}) {
		t.Errorf("產品別名：%v %v", got.Aliases, err)
	}
	var normalized, source string
	if err := conn.QueryRow(ctx, `SELECT normalized, source FROM ai_food_aliases_v1 WHERE item_id = $1`, prod).Scan(&normalized, &source); err != nil {
		t.Fatal(err)
	}
	if normalized != "ab優酪乳" || source != "manual" {
		t.Errorf("view 別名：normalized=%q source=%q", normalized, source)
	}

	// 正規化後重複（全形＋大小寫＋空白）：回 ALIAS_EXISTS
	err = svc.AddAlias(ctx, prodRef, "ａｂ　優酪乳", user)
	var coded *product.CodedError
	if !errors.Is(err, product.ErrAliasExists) || !errors.As(err, &coded) || coded.Code != "ALIAS_EXISTS" {
		t.Errorf("重複別名應回 ALIAS_EXISTS，得到 %v", err)
	}

	// 不同品項可以有相同的正規化別名
	if err := svc.AddAlias(ctx, foodRef, "AB 優酪乳", user); err != nil {
		t.Errorf("不同品項相同別名應允許：%v", err)
	}

	// 已取代的食物與不存在的品項：回 ErrNotFound
	for _, ref := range []product.ItemRef{
		{Kind: product.KindFood, ID: oldFood},
		{Kind: product.KindProduct, ID: "00000000-0000-4000-8000-000000000099"},
	} {
		if err := svc.AddAlias(ctx, ref, "某別名", user); !errors.Is(err, product.ErrNotFound) {
			t.Errorf("AddAlias(%+v) = %v, want ErrNotFound", ref, err)
		}
	}

	// 寫入一筆食藥署俗名別名，驗證只能刪除 manual 別名、不可刪 fda_common_name
	if _, err := conn.Exec(ctx, `INSERT INTO food_aliases (food_id, alias, normalized, source) VALUES ($1, '食藥署俗名', '食藥署俗名', 'fda_common_name')`, food); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteAlias(ctx, foodRef, "食藥署俗名"); !errors.Is(err, product.ErrAliasNotManual) {
		t.Errorf("刪除食藥署俗名應回 ErrAliasNotManual，得到 %v", err)
	}
	if err := svc.DeleteAlias(ctx, foodRef, "白 米 飯"); err != nil {
		t.Fatalf("刪除手動別名失敗：%v", err)
	}
	if got, err := svc.Item(ctx, foodRef); err != nil || slices.Contains(got.Aliases, "白米飯") || !slices.Contains(got.Aliases, "食藥署俗名") {
		t.Errorf("刪除後別名狀態不符：%v err=%v", got.Aliases, err)
	}
	if err := svc.DeleteAlias(ctx, foodRef, "白米飯"); !errors.Is(err, product.ErrAliasNotFound) {
		t.Errorf("重刪不存在別名應回 ErrAliasNotFound，得到 %v", err)
	}
	if err := svc.DeleteAlias(ctx, product.ItemRef{Kind: product.KindFood, ID: oldFood}, "白米飯"); !errors.Is(err, product.ErrNotFound) {
		t.Errorf("已取代食物刪除別名應回 ErrNotFound，得到 %v", err)
	}
}

// TestItemRepositorySearch 驗證依品名、品牌、條碼、正規化別名、萬用字元跳脫與種類篩選搜尋。
func TestItemRepositorySearch(t *testing.T) {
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

	insertID := func(sql string, args ...any) string {
		t.Helper()
		var v string
		if err := conn.QueryRow(ctx, sql+" RETURNING id::text", args...).Scan(&v); err != nil {
			t.Fatalf("%s：%v", sql, err)
		}
		return v
	}

	user := insertID(`INSERT INTO users (username, password_hash, display_name) VALUES ('tester', 'x', '測試')`)
	juice := insertID(`INSERT INTO products (gtin, barcode, name, brand, content_unit, source, created_by)
		VALUES ('00036000291452', '036000291452', '100% 柳橙汁', '鮮果牌', 'ml', 'coldstart', $1)`, user)
	milk := insertID(`INSERT INTO products (gtin, barcode, name, brand, content_unit, source, created_by)
		VALUES ('00000000000024', '00000000000024', '原味優酪乳', '示範牌', 'ml', 'coldstart', $1)`, user)
	rice := insertID(`INSERT INTO foods (source, source_code, source_version, name, name_en, category, energy_kcal)
		VALUES ('fda_tw', 'A0100101', '2026-10-05', '白飯', 'White rice', '穀物類', 183)`)
	_ = insertID(`INSERT INTO foods (source, source_code, source_version, name, energy_kcal, superseded_at)
		VALUES ('fda_tw', 'A0100101', '2026-07-01', '舊版白飯', 180, now())`)

	svc := product.NewItemService(db.Items())
	if err := svc.AddAlias(ctx, product.ItemRef{Kind: product.KindProduct, ID: milk}, "AB 優酪乳", user); err != nil {
		t.Fatal(err)
	}
	if err := svc.AddAlias(ctx, product.ItemRef{Kind: product.KindFood, ID: rice}, "白米飯", ""); err != nil {
		t.Fatal(err)
	}

	// 全部＋limit：共 3 筆有效品項（不含舊版白飯）
	all, err := svc.Search(ctx, product.SearchFilter{Limit: 2})
	if err != nil || all.Total != 3 || len(all.Items) != 2 {
		t.Fatalf("Search 全部：total=%d len=%d err=%v", all.Total, len(all.Items), err)
	}
	// 種類篩選
	onlyFood, err := svc.Search(ctx, product.SearchFilter{Kind: product.KindFood})
	if err != nil || onlyFood.Total != 1 || onlyFood.Items[0].Ref.ID != rice {
		t.Errorf("Search food：%+v err=%v", onlyFood, err)
	}
	// 正規化別名（全形小寫＋空白）
	byAlias, err := svc.Search(ctx, product.SearchFilter{Query: "ａｂ　優酪乳"})
	if err != nil || byAlias.Total != 1 || byAlias.Items[0].Ref.ID != milk {
		t.Errorf("Search 別名：%+v err=%v", byAlias, err)
	}
	// 原樣條碼（12 碼）、字面上的 %，以及含空白與全形的品名／英文名／品牌比對
	for _, q := range []string{"036000291452", "100%", "鮮果牌", "鮮　果 牌"} {
		res, err := svc.Search(ctx, product.SearchFilter{Query: q})
		if err != nil || res.Total != 1 || res.Items[0].Ref.ID != juice {
			t.Errorf("Search %q：%+v err=%v", q, res, err)
		}
	}
	for _, q := range []string{"白 飯", "白　飯", "ｗｈｉｔｅ　ｒｉｃｅ"} {
		res, err := svc.Search(ctx, product.SearchFilter{Query: q})
		if err != nil || res.Total != 1 || res.Items[0].Ref.ID != rice {
			t.Errorf("Search 正規化品名／英文名 %q：%+v err=%v", q, res, err)
		}
	}
}

// TestDeployInitAIReader 以 deploy/init-ai-reader.sql 建立實際可登入的唯讀帳號（重複執行測冪等與改密碼），
// 再以該帳號連線資料庫驗證只能讀 ai_* view、讀不到 products／users 等資料表。
func TestDeployInitAIReader(t *testing.T) {
	ctx := context.Background()
	dsn := createTestDatabase(t)
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close(ctx)

	suffix := make([]byte, 4)
	_, _ = rand.Read(suffix)
	role := "diet_ai_readonly_test_" + hex.EncodeToString(suffix)

	t.Cleanup(func() {
		c, err := pgx.Connect(context.Background(), dsn)
		if err != nil {
			return
		}
		defer c.Close(context.Background())
		var dbName string
		if err := c.QueryRow(context.Background(), `SELECT current_database()`).Scan(&dbName); err == nil {
			_, _ = c.Exec(context.Background(), `REVOKE CONNECT ON DATABASE "`+dbName+`" FROM "`+role+`"`)
		}
		_, _ = c.Exec(context.Background(), `REVOKE ai_reader FROM "`+role+`"`)
		_, _ = c.Exec(context.Background(), `DROP ROLE IF EXISTS "`+role+`"`)
	})

	scriptBytes, err := os.ReadFile(filepath.Join("..", "..", "..", "deploy", "init-ai-reader.sql"))
	if err != nil {
		t.Fatal(err)
	}
	script := string(scriptBytes)

	runInit := func(password string) {
		t.Helper()
		if _, err := admin.Exec(ctx, `SELECT set_config('app.ai_user', $1, false)`, role); err != nil {
			t.Fatal(err)
		}
		if _, err := admin.Exec(ctx, `SELECT set_config('app.ai_password', $1, false)`, password); err != nil {
			t.Fatal(err)
		}
		if _, err := admin.Exec(ctx, script); err != nil {
			t.Fatalf("執行 init-ai-reader.sql：%v", err)
		}
	}

	// 連續執行兩次：第一次建立、第二次更新密碼（密碼故意含單引號測試跳脫）
	runInit("initial-pw-1")
	const finalPass = "updated'pw-2"
	runInit(finalPass)

	// 塞一筆食物與別名，用唯讀帳號實際登入查詢
	var foodID string
	if err := admin.QueryRow(ctx, `INSERT INTO foods (source, source_code, source_version, name, energy_kcal)
		VALUES ('fda_tw', 'A0100101', '2026-10-05', '白飯', 183) RETURNING id::text`).Scan(&foodID); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, `INSERT INTO food_aliases (food_id, alias, normalized, source)
		VALUES ($1, '白米飯', '白米飯', 'fda_common_name')`, foodID); err != nil {
		t.Fatal(err)
	}

	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	u.User = url.UserPassword(role, finalPass)
	roConn, err := pgx.Connect(ctx, u.String())
	if err != nil {
		t.Fatalf("唯讀帳號登入失敗：%v", err)
	}
	defer roConn.Close(ctx)

	var itemsN, aliasesN int
	if err := roConn.QueryRow(ctx, `SELECT count(*) FROM ai_food_items_v1`).Scan(&itemsN); err != nil || itemsN != 1 {
		t.Errorf("唯讀帳號讀 ai_food_items_v1：n=%d err=%v", itemsN, err)
	}
	if err := roConn.QueryRow(ctx, `SELECT count(*) FROM ai_food_aliases_v1`).Scan(&aliasesN); err != nil || aliasesN != 1 {
		t.Errorf("唯讀帳號讀 ai_food_aliases_v1：n=%d err=%v", aliasesN, err)
	}

	for _, sql := range []string{
		`SELECT 1 FROM products LIMIT 1`,
		`SELECT 1 FROM nutrition_facts LIMIT 1`,
		`SELECT 1 FROM users LIMIT 1`,
		`SELECT 1 FROM foods LIMIT 1`,
		`SELECT 1 FROM food_aliases LIMIT 1`,
		`INSERT INTO food_aliases (food_id, alias, normalized, source) VALUES ('` + foodID + `', 'y', 'y', 'manual')`,
	} {
		_, err := roConn.Exec(ctx, sql)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
			t.Errorf("唯讀帳號應無權限：%s → %v", sql, err)
		}
	}
}
