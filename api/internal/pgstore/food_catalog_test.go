package pgstore_test

import (
	"context"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// 000003_food_catalog：ai_food_items_v1 的每 100 換算與來源、缺值、被取代的資料，
// ai_food_aliases_v1，以及 ai_reader 只能讀 view。
func TestFoodCatalogViews(t *testing.T) {
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, createTestDatabase(t))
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
	id := func(sql string, args ...any) string {
		t.Helper()
		var v string
		if err := conn.QueryRow(ctx, sql+" RETURNING id::text", args...).Scan(&v); err != nil {
			t.Fatalf("%s：%v", sql, err)
		}
		return v
	}

	user := id(`INSERT INTO users (username, password_hash, display_name) VALUES ('tester', 'x', '測試')`)
	product := func(gtin, unit string, serving *string) string {
		return id(`INSERT INTO products (gtin, barcode, name, content_unit, serving_size, source, created_by)
			VALUES ($1, $1, '測試產品', $2, $3::text::numeric, 'coldstart', $4)`, gtin, unit, serving, user)
	}
	facts := func(p, basis, v string, superseded bool) {
		sql := `INSERT INTO nutrition_facts (product_id, basis, energy_kcal, protein_g, fat_g, saturated_fat_g,
			trans_fat_g, carbohydrate_g, sugar_g, sodium_mg, confirmed_by, superseded_at)
			VALUES ($1, $2, $3::text::numeric, $3::text::numeric, $3::text::numeric, $3::text::numeric,
			$3::text::numeric, $3::text::numeric, $3::text::numeric, $3::text::numeric, $4, CASE WHEN $5::bool THEN now() END)`
		exec(sql, p, basis, v, user, superseded)
	}

	label := product("00000000000017", "ml", s("200"))
	facts(label, "per_100", "9", true) // 舊版，不採用
	facts(label, "per_100", "2.1", false)
	facts(label, "per_serving", "4.2", false) // 有每 100 時不用每份換算
	derived := product("00000000000024", "g", s("25"))
	facts(derived, "per_serving", "120", false)
	noServing := product("00000000000031", "g", nil) // 只有每份、沒有每份量：無法換算
	facts(noServing, "per_serving", "1", false)
	bare := product("00000000000048", "g", nil)

	food := id(`INSERT INTO foods (source, source_code, source_version, name, name_en, category, data_category, refuse_rate, energy_kcal, protein_g, trans_fat_g)
		VALUES ('fda_tw', 'A0100101', '2026-10-05', '白飯', 'White rice', '穀物類', 'sample_basic', 0, 183, 3.1, 0.015)`)
	oldFood := id(`INSERT INTO foods (source, source_code, source_version, name, energy_kcal, superseded_at)
		VALUES ('fda_tw', 'A0100101', '2026-07-01', '白飯', 180, now())`)
	exec(`INSERT INTO food_aliases (product_id, alias, normalized, source, created_by) VALUES ($1, '優酪乳', '優酪乳', 'manual', $2)`, label, user)
	exec(`INSERT INTO food_aliases (food_id, alias, normalized, source) VALUES ($1, '白米飯', '白米飯', 'fda_common_name')`, food)
	exec(`INSERT INTO food_aliases (food_id, alias, normalized, source) VALUES ($1, '舊名', '舊名', 'fda_common_name')`, oldFood)

	type row struct {
		kind, unit                       string
		energy, trans, sugar             *string
		source                           *string
		nameEn, refuseRate, dataCategory *string
	}
	rows, err := conn.Query(ctx, `SELECT item_kind, item_id::text, unit, energy_kcal::text, trans_fat_g::text,
		sugar_g::text, per_100_source, name_en, refuse_rate::text, data_category FROM ai_food_items_v1`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	got := map[string]row{}
	for rows.Next() {
		var r row
		var itemID string
		if err := rows.Scan(&r.kind, &itemID, &r.unit, &r.energy, &r.trans, &r.sugar, &r.source, &r.nameEn, &r.refuseRate, &r.dataCategory); err != nil {
			t.Fatal(err)
		}
		got[itemID] = r
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(got) != 5 {
		t.Fatalf("品項數 = %d, want 5（被取代的食物不列出）：%v", len(got), got)
	}

	tests := []struct {
		name, id, kind, unit string
		source, energy       string // 空字串表示 NULL
	}{
		{"標示每 100", label, "product", "ml", "label", "2.1"},
		{"每份換算", derived, "product", "g", "derived_from_serving", "480"},
		{"沒有每份量", noServing, "product", "g", "", ""},
		{"沒有標示", bare, "product", "g", "", ""},
		{"食物", food, "food", "g", "fda_tw", "183"},
	}
	for _, tt := range tests {
		r := got[tt.id]
		if r.kind != tt.kind || r.unit != tt.unit || str(r.source) != tt.source || !sameNumber(t, r.energy, tt.energy) {
			t.Errorf("%s：得到 kind=%s unit=%s source=%q energy=%q", tt.name, r.kind, r.unit, str(r.source), str(r.energy))
		}
	}
	if r := got[food]; r.sugar != nil || !sameNumber(t, r.trans, "0.015") ||
		str(r.nameEn) != "White rice" || !sameNumber(t, r.refuseRate, "0") || str(r.dataCategory) != "sample_basic" {
		t.Errorf("食物缺值與新增欄位不符：sugar=%q trans=%q name_en=%q refuse=%q data_category=%q",
			str(r.sugar), str(r.trans), str(r.nameEn), str(r.refuseRate), str(r.dataCategory))
	}
	if r := got[label]; r.nameEn != nil || r.refuseRate != nil || r.dataCategory != nil {
		t.Errorf("產品不應有食物專用欄位：%+v", r)
	}

	var aliases []string
	arows, err := conn.Query(ctx, `SELECT item_kind || ':' || alias FROM ai_food_aliases_v1 ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	defer arows.Close()
	for arows.Next() {
		var a string
		if err := arows.Scan(&a); err != nil {
			t.Fatal(err)
		}
		aliases = append(aliases, a)
	}
	if err := arows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(aliases) != 2 || aliases[0] != "food:白米飯" || aliases[1] != "product:優酪乳" {
		t.Errorf("別名 = %v（被取代的食物的別名不列出）", aliases)
	}

	// 限制：別名須恰好指到一個品項；同一品項的正規化別名不重複
	for _, sql := range []string{
		`INSERT INTO food_aliases (alias, normalized, source) VALUES ('x', 'x', 'manual')`,
		`INSERT INTO food_aliases (product_id, food_id, alias, normalized, source) VALUES ('` + label + `', '` + food + `', 'x', 'x', 'manual')`,
		`INSERT INTO food_aliases (food_id, alias, normalized, source) VALUES ('` + food + `', '白 米 飯', '白米飯', 'manual')`,
		`INSERT INTO foods (source, source_code, source_version, name, energy_kcal) VALUES ('fda_tw', 'A0100101', 'v3', '白飯', 1)`,
		`INSERT INTO foods (source, source_code, source_version, name, energy_kcal) VALUES ('fda_tw', 'B1', 'v1', '負數', -1)`,
		`INSERT INTO foods (source, source_code, source_version, name, data_category) VALUES ('fda_tw', 'B2', 'v1', '錯類別', 'other')`,
	} {
		if _, err := conn.Exec(ctx, sql); err == nil {
			t.Errorf("應被拒絕：%s", sql)
		}
	}

	// ai_reader 只能讀 ai_* view
	exec(`SET ROLE ai_reader`)
	var n int
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM ai_food_items_v1`).Scan(&n); err != nil || n != 5 {
		t.Errorf("ai_reader 讀 ai_food_items_v1：n=%d err=%v", n, err)
	}
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM ai_food_aliases_v1`).Scan(&n); err != nil || n != 2 {
		t.Errorf("ai_reader 讀 ai_food_aliases_v1：n=%d err=%v", n, err)
	}
	for _, sql := range []string{
		`SELECT 1 FROM products LIMIT 1`,
		`SELECT 1 FROM nutrition_facts LIMIT 1`,
		`SELECT 1 FROM users LIMIT 1`,
		`SELECT 1 FROM foods LIMIT 1`,
		`INSERT INTO food_aliases (food_id, alias, normalized, source) VALUES ('` + food + `', 'y', 'y', 'manual')`,
	} {
		_, err := conn.Exec(ctx, sql)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
			t.Errorf("ai_reader 應無權限：%s → %v", sql, err)
		}
	}
	exec(`RESET ROLE`)
}

// down 可執行，且之後能再套用 up（依反序回滾所有 >= 000003 的 migration 再依序升版，
// 確保較新 migration 建立的外鍵／view 依賴先被移除，且角色重複建立不會失敗）。
func TestFoodCatalogDownUp(t *testing.T) {
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, createTestDatabase(t))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)

	dir := filepath.Join("..", "..", "..", "db", "migrations")
	downPaths, err := filepath.Glob(filepath.Join(dir, "*.down.sql"))
	if err != nil {
		t.Fatal(err)
	}
	upPaths, err := filepath.Glob(filepath.Join(dir, "*.up.sql"))
	if err != nil {
		t.Fatal(err)
	}

	var downs, ups []string
	for _, p := range downPaths {
		if base := filepath.Base(p); base >= "000003_" {
			downs = append(downs, base)
		}
	}
	for _, p := range upPaths {
		if base := filepath.Base(p); base >= "000003_" {
			ups = append(ups, base)
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(downs)))
	sort.Strings(ups)

	if len(downs) == 0 || len(downs) != len(ups) {
		t.Fatalf("migration 數量不對稱：downs=%v, ups=%v", downs, ups)
	}

	steps := append(downs, ups...)
	for _, f := range steps {
		b, err := os.ReadFile(filepath.Join(dir, f))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := conn.Exec(ctx, string(b)); err != nil {
			t.Fatalf("%s：%v", f, err)
		}
	}
	var n int
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM ai_food_items_v1 WHERE data_category IS NULL`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM ai_portion_observations_v1`).Scan(&n); err != nil {
		t.Fatal(err)
	}
}

func str(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// sameNumber 以數值比較 NUMERIC 的文字（"480.0000000000000000" 與 "480" 相同）；want 為空字串表示 NULL。
func sameNumber(t *testing.T, got *string, want string) bool {
	t.Helper()
	if want == "" || got == nil {
		return want == "" && got == nil
	}
	g, ok1 := new(big.Rat).SetString(*got)
	w, ok2 := new(big.Rat).SetString(want)
	if !ok1 || !ok2 {
		t.Fatalf("無法解析數值 %q、%q", *got, want)
	}
	return g.Cmp(w) == 0
}
