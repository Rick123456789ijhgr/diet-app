package product

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const (
	productID = "00000000-0000-4000-8000-0000000000aa"
	foodID    = "00000000-0000-4000-9000-0000000000aa"
)

func full(v string) Per100 { return Per100{v, v, v, v, v, v, v, v} }

func validProduct() Item {
	return Item{Ref: ItemRef{KindProduct, productID}, Name: "測試產品", GTIN: "00000000000017", Unit: "g"}
}

func validFood() Item {
	return Item{Ref: ItemRef{KindFood, foodID}, Name: "測試食物", Unit: "g", Per100Source: SourceFDA}
}

func TestItemValidate(t *testing.T) {
	tests := []struct {
		name   string
		edit   func(*Item)
		food   bool
		wantOK bool
	}{
		{"產品沒有標示", func(*Item) {}, false, true},
		{"產品標示每 100、ml", func(it *Item) { it.Unit, it.Per100Source, it.Per100 = "ml", SourceLabel, full("1") }, false, true},
		{"產品由每份換算", func(it *Item) { it.Per100Source, it.ServingSize, it.Per100 = SourceDerivedFromServing, "25", full("1") }, false, true},
		{"食物有缺值", func(it *Item) { it.Per100 = Per100{EnergyKcal: "183"} }, true, true},
		{"食物含英文名與廢棄率與類別", func(it *Item) {
			it.NameEn, it.RefuseRate, it.DataCategory = "Banana", "38.5", DataCategorySampleBasic
		}, true, true},
		{"食物為樣品平均值", func(it *Item) { it.DataCategory = DataCategorySampleAverage }, true, true},
		{"食物廢棄率超過 100", func(it *Item) { it.RefuseRate = "100.1" }, true, false},
		{"食物廢棄率為負", func(it *Item) { it.RefuseRate = "-1" }, true, false},
		{"食物資料類別不明", func(it *Item) { it.DataCategory = "other" }, true, false},
		{"產品不可有英文名", func(it *Item) { it.NameEn = "Tea" }, false, false},
		{"產品不可有廢棄率", func(it *Item) { it.RefuseRate = "5" }, false, false},
		{"產品不可有資料類別", func(it *Item) { it.DataCategory = DataCategorySampleBasic }, false, false},
		{"種類不明", func(it *Item) { it.Ref.Kind = "dish" }, false, false},
		{"ID 不是 UUID", func(it *Item) { it.Ref.ID = "p1" }, false, false},
		{"ID 大寫", func(it *Item) { it.Ref.ID = strings.ToUpper(productID) }, false, false},
		{"品名空白", func(it *Item) { it.Name = "" }, false, false},
		{"單位不明", func(it *Item) { it.Unit = "kg" }, false, false},
		{"數值為負", func(it *Item) { it.Per100Source, it.Per100.ProteinG = SourceLabel, "-1" }, false, false},
		{"每份量為 0", func(it *Item) { it.ServingSize = "0.00" }, false, false},
		{"產品沒有 GTIN", func(it *Item) { it.GTIN = "" }, false, false},
		{"GTIN 不是 14 碼", func(it *Item) { it.GTIN = "4710000000000" }, false, false},
		{"產品有分類", func(it *Item) { it.Category = "飲料類" }, false, false},
		{"產品來源為 fda_tw", func(it *Item) { it.Per100Source, it.Per100 = SourceFDA, full("1") }, false, false},
		{"換算缺每份量", func(it *Item) { it.Per100Source, it.Per100 = SourceDerivedFromServing, full("1") }, false, false},
		{"沒有標示卻有數值", func(it *Item) { it.Per100.EnergyKcal = "1" }, false, false},
		{"來源不明", func(it *Item) { it.Per100Source = "guess" }, false, false},
		{"食物有品牌", func(it *Item) { it.Brand = "某牌" }, true, false},
		{"食物有 GTIN", func(it *Item) { it.GTIN = "00000000000017" }, true, false},
		{"食物單位 ml", func(it *Item) { it.Unit = "ml" }, true, false},
		{"食物來源為 label", func(it *Item) { it.Per100Source = SourceLabel }, true, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			it := validProduct()
			if tt.food {
				it = validFood()
			}
			tt.edit(&it)
			if err := it.Validate(); (err == nil) != tt.wantOK {
				t.Errorf("Validate() = %v, 預期通過 = %v", err, tt.wantOK)
			}
		})
	}
}

func TestItemServiceCanonicalizes(t *testing.T) {
	it := validProduct()
	it.Per100Source, it.ServingSize = SourceDerivedFromServing, "25.00"
	it.Per100 = Per100{EnergyKcal: "480.00", ProteinG: "2.10", FatG: "0"}
	repo, err := NewMemoryItems(it)
	if err != nil {
		t.Fatal(err)
	}
	got, err := NewItemService(repo).Item(context.Background(), it.Ref)
	if err != nil {
		t.Fatal(err)
	}
	if got.ServingSize != "25" || got.Per100.EnergyKcal != "480" || got.Per100.ProteinG != "2.1" || got.Per100.FatG != "0" {
		t.Errorf("數值未整理：%+v", got)
	}
	// 缺值維持空字串，不變成 0
	if want := []string{"saturated_fat_g", "trans_fat_g", "carbohydrate_g", "sugar_g", "sodium_mg"}; !slices.Equal(got.Per100.Missing(), want) {
		t.Errorf("Missing() = %v, want %v", got.Per100.Missing(), want)
	}
}

func TestItemServiceNotFound(t *testing.T) {
	repo, _ := NewMemoryItems(validFood())
	svc := NewItemService(repo)
	for _, ref := range []ItemRef{
		{KindProduct, foodID},  // 同一個 ID、不同種類
		{KindFood, "not-uuid"}, // 格式不對視為找不到
		{"dish", foodID},
	} {
		if _, err := svc.Item(context.Background(), ref); !errors.Is(err, ErrNotFound) {
			t.Errorf("%+v: err = %v, want ErrNotFound", ref, err)
		}
	}
}

type badRepo struct{ it Item }

func (b badRepo) Item(context.Context, ItemRef) (Item, error) { return b.it, nil }
func (b badRepo) Search(context.Context, SearchFilter, string) (SearchResult, error) {
	return SearchResult{Items: []Item{b.it}, Total: 1}, nil
}
func (b badRepo) AddAlias(context.Context, ItemRef, string, string, string) error { return nil }
func (b badRepo) DeleteAlias(context.Context, ItemRef, string) error              { return nil }

func TestItemServiceRejectsBadData(t *testing.T) {
	it := validFood()
	it.Per100.SodiumMg = "abc"
	if _, err := NewItemService(badRepo{it}).Item(context.Background(), it.Ref); err == nil || errors.Is(err, ErrNotFound) {
		t.Errorf("資料庫回傳非預期格式時應回傳錯誤，得到 %v", err)
	}
}

func TestMemoryItemsDuplicate(t *testing.T) {
	if _, err := NewMemoryItems(validFood(), validFood()); err == nil || !strings.Contains(err.Error(), "品項重複") {
		t.Errorf("err = %v", err)
	}
}

// Python 的示範資料必須也能被 Go 讀入並通過相同的驗證規則。
func TestLoadMemoryItemsPythonSample(t *testing.T) {
	f, err := os.Open(filepath.Join("..", "..", "..", "ai", "src", "dietai", "adapters", "db", "sample_catalog.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	repo, err := LoadMemoryItems(f)
	if err != nil {
		t.Fatal(err)
	}
	if len(repo.items) != 20 {
		t.Errorf("品項數 = %d, want 20", len(repo.items))
	}
	rice, err := NewItemService(repo).Item(context.Background(), ItemRef{KindFood, "00000000-0000-4000-9000-000000000001"})
	if err != nil {
		t.Fatal(err)
	}
	if rice.Name != "白飯" || rice.Per100.EnergyKcal != "183" || !slices.Contains(rice.Aliases, "白米飯") {
		t.Errorf("白飯 = %+v", rice)
	}
	banana, _ := repo.Item(context.Background(), ItemRef{KindFood, "00000000-0000-4000-9000-000000000003"})
	if banana.Per100.TransFatG != "" {
		t.Errorf("缺值（null）應為空字串，得到 %q", banana.Per100.TransFatG)
	}
}

func TestLoadMemoryItemsRejectsUnknownNutrient(t *testing.T) {
	doc := `{"items":[{"kind":"food","id":"` + foodID + `","name":"x","unit":"g","per_100_source":"fda_tw","per_100":{"fiber_g":"1"}}]}`
	if _, err := LoadMemoryItems(strings.NewReader(doc)); err == nil {
		t.Error("未知的營養素欄位應回傳錯誤")
	}
}

func TestItemServiceAddAlias(t *testing.T) {
	const userID = "00000000-0000-4000-8000-000000000001"
	food := validFood()
	food.Aliases = []string{"白米飯"}
	repo, err := NewMemoryItems(validProduct(), food)
	if err != nil {
		t.Fatal(err)
	}
	svc := NewItemService(repo)
	ctx := context.Background()

	// 正常新增（會去掉頭尾空白）
	if err := svc.AddAlias(ctx, food.Ref, "  米飯  ", userID); err != nil {
		t.Fatalf("新增別名：%v", err)
	}
	got, err := svc.Item(ctx, food.Ref)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got.Aliases, []string{"白米飯", "米飯"}) {
		t.Errorf("Aliases = %v, want [白米飯 米飯]", got.Aliases)
	}

	// 正規化後與既有別名重複（含全形空白與大小寫）：回 ALIAS_EXISTS
	if err := svc.AddAlias(ctx, validProduct().Ref, "Coca Cola", ""); err != nil {
		t.Fatalf("新增產品別名：%v", err)
	}
	for _, tc := range []struct {
		ref   ItemRef
		alias string
	}{
		{food.Ref, "白　米 飯"},
		{validProduct().Ref, "ＣＯＣＡ　ｃｏｌａ"},
	} {
		err := svc.AddAlias(ctx, tc.ref, tc.alias, userID)
		var coded *CodedError
		if !errors.Is(err, ErrAliasExists) || !errors.As(err, &coded) || coded.Code != "ALIAS_EXISTS" {
			t.Errorf("重複別名 %q：err = %v，want ALIAS_EXISTS", tc.alias, err)
		}
	}

	// 空白或正規化後為空：回 INVALID_ALIAS
	for _, blank := range []string{"", "   ", "\u3000\t\n"} {
		err := svc.AddAlias(ctx, food.Ref, blank, userID)
		var coded *CodedError
		if !errors.Is(err, ErrInvalidAlias) || !errors.As(err, &coded) || coded.Code != "INVALID_ALIAS" {
			t.Errorf("空白別名 %q：err = %v，want INVALID_ALIAS", blank, err)
		}
	}

	// 找不到品項或 ref 格式錯誤
	for _, ref := range []ItemRef{
		{KindProduct, foodID},
		{KindFood, "not-uuid"},
	} {
		if err := svc.AddAlias(ctx, ref, "別名", userID); !errors.Is(err, ErrNotFound) {
			t.Errorf("%+v：err = %v，want ErrNotFound", ref, err)
		}
	}

	// 建立者 ID 格式不對
	if err := svc.AddAlias(ctx, food.Ref, "新別名", "not-a-uuid"); err == nil || errors.Is(err, ErrNotFound) {
		t.Errorf("建立者 ID 不合法應回傳錯誤，得到 %v", err)
	}

	// 刪除手動別名成功（可用不同空白寫法比對）
	if err := svc.DeleteAlias(ctx, food.Ref, " 米 飯 "); err != nil {
		t.Fatalf("刪除手動別名：%v", err)
	}
	gotAfter, _ := svc.Item(ctx, food.Ref)
	if !slices.Equal(gotAfter.Aliases, []string{"白米飯"}) || len(gotAfter.ManualAliases) != 0 {
		t.Errorf("刪除後別名 = %v manual=%v", gotAfter.Aliases, gotAfter.ManualAliases)
	}

	// 刪除食藥署俗名別名 → ErrAliasNotManual
	if err := svc.DeleteAlias(ctx, food.Ref, "白米飯"); !errors.Is(err, ErrAliasNotManual) {
		t.Errorf("刪除食藥署俗名應回 ErrAliasNotManual，得到 %v", err)
	}
	// 刪除不存在的別名 → ErrAliasNotFound
	if err := svc.DeleteAlias(ctx, food.Ref, "不存在別名"); !errors.Is(err, ErrAliasNotFound) {
		t.Errorf("刪除不存在別名應回 ErrAliasNotFound，得到 %v", err)
	}
	// 空白別名 → ErrInvalidAlias
	if err := svc.DeleteAlias(ctx, food.Ref, "   "); !errors.Is(err, ErrInvalidAlias) {
		t.Errorf("空白刪除應回 ErrInvalidAlias，得到 %v", err)
	}
}

func TestItemServiceSearch(t *testing.T) {
	f, err := os.Open(filepath.Join("..", "..", "..", "ai", "src", "dietai", "adapters", "db", "sample_catalog.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	repo, err := LoadMemoryItems(f)
	if err != nil {
		t.Fatal(err)
	}
	svc := NewItemService(repo)
	ctx := context.Background()

	// 全部與 limit / total
	all, err := svc.Search(ctx, SearchFilter{Limit: 5})
	if err != nil || all.Total != 20 || len(all.Items) != 5 {
		t.Fatalf("Search 全部：total=%d len=%d err=%v", all.Total, len(all.Items), err)
	}
	// 只看產品
	prods, err := svc.Search(ctx, SearchFilter{Kind: KindProduct})
	if err != nil || prods.Total != 8 || len(prods.Items) != 8 {
		t.Errorf("Search 產品：total=%d len=%d err=%v", prods.Total, len(prods.Items), err)
	}
	// 以正規化別名搜尋（全形大小寫＋空白）
	tuna, err := svc.Search(ctx, SearchFilter{Query: "ｔｕｎａ　罐頭"})
	if err != nil || tuna.Total != 1 || tuna.Items[0].Name != "水煮鮪魚罐頭" {
		t.Errorf("Search 別名：%+v err=%v", tuna, err)
	}
	// 不合法的種類
	var coded *CodedError
	if _, err := svc.Search(ctx, SearchFilter{Kind: "dish"}); !errors.As(err, &coded) || coded.Code != "INVALID_PARAMS" {
		t.Errorf("不合法種類應回 INVALID_PARAMS，得到 %v", err)
	}
}

func TestNormalizeAliasSharedVectors(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "testdata", "food_alias_normalize.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Cases []struct {
			Input string `json:"input"`
			Want  string `json:"want"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Cases) == 0 {
		t.Fatal("沒有測試向量")
	}
	for _, c := range doc.Cases {
		if got := NormalizeAlias(c.Input); got != c.Want {
			t.Errorf("NormalizeAlias(%q) = %q, want %q", c.Input, got, c.Want)
		}
		if again := NormalizeAlias(c.Want); again != c.Want {
			t.Errorf("NormalizeAlias 不冪等：%q → %q", c.Want, again)
		}
	}
}
