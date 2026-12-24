package product

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// CodedError 是帶有穩定英文錯誤代碼的領域錯誤（例如 ALIAS_EXISTS），
// 供 HTTP handler 轉成 {"code","message","field"}。
type CodedError struct {
	Code    string
	Field   string
	Message string
}

func (e *CodedError) Error() string { return e.Code + ": " + e.Message }

var (
	// ErrAliasExists 表示同一品項已有正規化後相同的別名（ALIAS_EXISTS）。
	ErrAliasExists = &CodedError{Code: "ALIAS_EXISTS", Field: "alias", Message: "這個品項已經有相同的別名"}
	// ErrInvalidAlias 表示別名空白或正規化後為空（INVALID_ALIAS）。
	ErrInvalidAlias = &CodedError{Code: "INVALID_ALIAS", Field: "alias", Message: "別名不可為空"}
	// ErrAliasNotFound 表示指定品項找不到該別名（ALIAS_NOT_FOUND）。
	ErrAliasNotFound = &CodedError{Code: "ALIAS_NOT_FOUND", Field: "alias", Message: "找不到這個別名"}
	// ErrAliasNotManual 表示該別名為食藥署匯入俗名，不可手動刪除（ALIAS_NOT_MANUAL）。
	ErrAliasNotManual = &CodedError{Code: "ALIAS_NOT_MANUAL", Field: "alias", Message: "食藥署匯入的俗名別名不可刪除，只能刪除手動別名"}
)

// FoodDataCategory 是食藥署食物的資料類別（foods.data_category）；空字串表示未標示（或為包裝產品）。
type FoodDataCategory string

const (
	DataCategorySampleBasic   FoodDataCategory = "sample_basic"   // 樣品基本資料
	DataCategorySampleAverage FoodDataCategory = "sample_average" // 樣品平均值
)

// ItemKind 是品項的種類：包裝產品（products）或食藥署食物（foods）。
// 任務書 docs/tasks/m3-product-db.md 第 2.2 節。
type ItemKind string

const (
	KindProduct ItemKind = "product"
	KindFood    ItemKind = "food"
)

// ItemRef 唯一識別一個品項；diary 等領域以它指到產品或食物。
type ItemRef struct {
	Kind ItemKind
	ID   string // UUID
}

// Per100Source 是每 100 營養值的來源；空字串表示產品沒有可用的營養標示。
type Per100Source string

const (
	SourceLabel              Per100Source = "label"                // 標示的每 100 欄
	SourceDerivedFromServing Per100Source = "derived_from_serving" // 由每份欄換算（每份值 × 100 ÷ 每份量）
	SourceFDA                Per100Source = "fda_tw"               // 食藥署食品營養成分資料
)

// Per100 是每 100 公克（或毫升，見 Item.Unit）的八項營養素。
//
// 數值是十進位字串；**空字串表示資料來源沒有這個值，不是 0**（任務書第 2.3 節）。
type Per100 struct {
	EnergyKcal    string
	ProteinG      string
	FatG          string
	SaturatedFatG string
	TransFatG     string
	CarbohydrateG string
	SugarG        string
	SodiumMg      string
}

// fields 依資料表的順序列出八項營養素，供逐欄處理。
func (n *Per100) fields() []struct {
	name string
	v    *string
} {
	return []struct {
		name string
		v    *string
	}{
		{"energy_kcal", &n.EnergyKcal}, {"protein_g", &n.ProteinG}, {"fat_g", &n.FatG},
		{"saturated_fat_g", &n.SaturatedFatG}, {"trans_fat_g", &n.TransFatG},
		{"carbohydrate_g", &n.CarbohydrateG}, {"sugar_g", &n.SugarG}, {"sodium_mg", &n.SodiumMg},
	}
}

// Missing 回傳沒有值的欄位名稱（依資料表的順序）。
func (n Per100) Missing() []string {
	var out []string
	for _, f := range n.fields() {
		if *f.v == "" {
			out = append(out, f.name)
		}
	}
	return out
}

// Item 是食物清單中的一個品項，欄位與 view ai_food_items_v1 及 Python 的 dietai.domain.food.FoodItem 一一對應。
//
// Brand、Category、GTIN、ServingSize、NameEn、RefuseRate、DataCategory 空字串表示沒有；
// Aliases 是全部別名原樣，ManualAliases 僅含可手動刪除的別名（source = 'manual'）。
type Item struct {
	Ref           ItemRef
	Name          string
	NameEn        string           // 食物才有（樣品英文名稱）
	Brand         string           // 產品才有
	Category      string           // 食物才有
	DataCategory  FoodDataCategory // 食物才有（sample_basic／sample_average）
	GTIN          string           // 產品才有，14 碼
	Unit          string           // g 或 ml；食物一律 g
	ServingSize   string
	RefuseRate    string // 食物才有，廢棄率百分比 0–100
	Per100        Per100
	Per100Source  Per100Source
	Aliases       []string
	ManualAliases []string
}

var uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// Validate 檢查 ref 的種類與 ID 格式。
func (r ItemRef) Validate() error {
	if r.Kind != KindProduct && r.Kind != KindFood {
		return fmt.Errorf("品項種類 %q 不明", r.Kind)
	}
	if !uuidPattern.MatchString(r.ID) {
		return fmt.Errorf("品項 ID %q 不是小寫 UUID", r.ID)
	}
	return nil
}

// Validate 檢查品項的欄位規則，與 Python FoodItem 的驗證器相同。
func (it Item) Validate() error {
	if err := it.Ref.Validate(); err != nil {
		return err
	}
	if it.Name == "" {
		return errors.New("品名不可為空")
	}
	if it.Unit != "g" && it.Unit != "ml" {
		return fmt.Errorf("單位 %q 須為 g 或 ml", it.Unit)
	}
	if it.GTIN != "" && !gtinPattern.MatchString(it.GTIN) {
		return fmt.Errorf("GTIN %q 須為 14 碼數字", it.GTIN)
	}
	if it.ServingSize != "" && (!decimalPattern.MatchString(it.ServingSize) || isZero(it.ServingSize)) {
		return fmt.Errorf("每份量 %q 須為正的十進位數字", it.ServingSize)
	}
	if it.RefuseRate != "" && (!decimalPattern.MatchString(it.RefuseRate) || decimalGreaterThan100(it.RefuseRate)) {
		return fmt.Errorf("廢棄率 %q 須為 0–100 的十進位數字", it.RefuseRate)
	}
	if it.DataCategory != "" && it.DataCategory != DataCategorySampleBasic && it.DataCategory != DataCategorySampleAverage {
		return fmt.Errorf("資料類別 %q 不明（須為 sample_basic 或 sample_average）", it.DataCategory)
	}
	n := it.Per100
	for _, f := range n.fields() {
		if *f.v != "" && !decimalPattern.MatchString(*f.v) {
			return fmt.Errorf("欄位 %s 的值 %q 不是非負十進位數字", f.name, *f.v)
		}
	}
	if it.Ref.Kind == KindFood {
		if it.Brand != "" || it.GTIN != "" {
			return errors.New("食物沒有品牌、GTIN")
		}
		if it.Unit != "g" || it.Per100Source != SourceFDA {
			return errors.New("食物的單位須為 g、來源須為 fda_tw")
		}
		return nil
	}
	switch {
	case it.GTIN == "":
		return errors.New("產品須有 GTIN")
	case it.Category != "":
		return errors.New("產品沒有分類")
	case it.NameEn != "" || it.RefuseRate != "" || it.DataCategory != "":
		return errors.New("產品沒有食物專用欄位（name_en、refuse_rate、data_category）")
	case it.Per100Source == SourceFDA:
		return errors.New("產品的來源不可為 fda_tw")
	case it.Per100Source == SourceDerivedFromServing && it.ServingSize == "":
		return errors.New("由每份換算須有每份量")
	case it.Per100Source == "" && len(n.Missing()) < len(n.fields()):
		return errors.New("沒有可用的標示時八項須皆為空")
	case it.Per100Source != "" && it.Per100Source != SourceLabel && it.Per100Source != SourceDerivedFromServing:
		return fmt.Errorf("每 100 的來源 %q 不明", it.Per100Source)
	}
	return nil
}

func isZero(v string) bool {
	for _, c := range v {
		if c != '0' && c != '.' {
			return false
		}
	}
	return true
}

// decimalGreaterThan100 以純字串判斷符合 decimalPattern 的非負十進位數字是否大於 100。
func decimalGreaterThan100(v string) bool {
	intPart := v
	fracPart := ""
	if dot := strings.IndexByte(v, '.'); dot >= 0 {
		intPart = v[:dot]
		fracPart = strings.TrimRight(v[dot+1:], "0")
	}
	intPart = strings.TrimLeft(intPart, "0")
	if intPart == "" {
		return false
	}
	if len(intPart) > 3 {
		return true
	}
	if len(intPart) < 3 {
		return false
	}
	if intPart > "100" {
		return true
	}
	return intPart == "100" && fracPart != ""
}

// SearchFilter 是搜尋品項的條件；Kind 空字串表示全部種類，Query 空字串表示列出前 Limit 筆。
type SearchFilter struct {
	Query string
	Kind  ItemKind // 空字串、KindProduct 或 KindFood
	Limit int      // <= 0 時由 Service 設預設 50，上限 200
}

// SearchResult 是搜尋品項的結果。
type SearchResult struct {
	Items []Item
	Total int
}

const (
	defaultSearchLimit = 50
	maxSearchLimit     = 200
)

// ItemRepository 讀取品項與寫入別名；正式實作在 internal/pgstore（DB.Items）。
// 開發與測試用 MemoryItems。
type ItemRepository interface {
	// Item 回傳目前有效的品項；找不到時回傳 ErrNotFound。
	Item(ctx context.Context, ref ItemRef) (Item, error)
	// Search 依關鍵字與種類搜尋目前有效的品項；normalizedQuery 為 NormalizeAlias(filter.Query)。
	Search(ctx context.Context, filter SearchFilter, normalizedQuery string) (SearchResult, error)
	// AddAlias 為目前有效的品項新增一筆手動別名（source = 'manual'）。
	// 找不到品項（含已被取代的食物）時回傳 ErrNotFound；同一品項已有相同的 normalized 時回傳 ErrAliasExists。
	// by 為建立者使用者 UUID，空字串表示無指定建立者（NULL）。
	AddAlias(ctx context.Context, ref ItemRef, alias, normalized, by string) error
	// DeleteAlias 刪除目前有效品項的一筆手動別名（僅限 source = 'manual'）。
	// 找不到品項回傳 ErrNotFound；找不到別名回傳 ErrAliasNotFound；非手動別名回傳 ErrAliasNotManual。
	DeleteAlias(ctx context.Context, ref ItemRef, normalized string) error
}

// ItemService 是 diary、nutrition、profile 與工作台存取品項與別名的入口。
type ItemService struct {
	repo ItemRepository
}

func NewItemService(repo ItemRepository) *ItemService {
	return &ItemService{repo: repo}
}

// Item 以 ref 取得品項；ref 格式不對時視為找不到。
//
// 回傳前把十進位字串整理成最短形式（"2.10" → "2.1"），並以 Item.Validate 檢查；
// 資料不符合規則時回傳錯誤，不猜。
func (s *ItemService) Item(ctx context.Context, ref ItemRef) (Item, error) {
	if ref.Validate() != nil {
		return Item{}, ErrNotFound
	}
	it, err := s.repo.Item(ctx, ref)
	if err != nil {
		return Item{}, fmt.Errorf("product: 品項 %s %s: %w", ref.Kind, ref.ID, err)
	}
	if err := canonicalizeItem(&it); err != nil {
		return Item{}, fmt.Errorf("product: 品項 %s %s: %w", ref.Kind, ref.ID, err)
	}
	return it, nil
}

// Search 依名稱、品牌、條碼、分類或別名搜尋目前有效的品項。
//
// filter.Kind 非空且不是 product／food 時回傳 INVALID_PARAMS；Limit 落在 1–200（預設 50）。
// 每筆結果都會整理十進位字串並以 Item.Validate 檢查。
func (s *ItemService) Search(ctx context.Context, filter SearchFilter) (SearchResult, error) {
	if filter.Kind != "" && filter.Kind != KindProduct && filter.Kind != KindFood {
		return SearchResult{}, &CodedError{
			Code:    "INVALID_PARAMS",
			Field:   "kind",
			Message: fmt.Sprintf("未知的品項種類 %q（須為 product 或 food）", filter.Kind),
		}
	}
	filter.Query = strings.TrimSpace(filter.Query)
	switch {
	case filter.Limit <= 0:
		filter.Limit = defaultSearchLimit
	case filter.Limit > maxSearchLimit:
		filter.Limit = maxSearchLimit
	}
	res, err := s.repo.Search(ctx, filter, NormalizeAlias(filter.Query))
	if err != nil {
		return SearchResult{}, fmt.Errorf("product: 搜尋品項: %w", err)
	}
	for i := range res.Items {
		if err := canonicalizeItem(&res.Items[i]); err != nil {
			return SearchResult{}, fmt.Errorf("product: 品項 %s %s: %w", res.Items[i].Ref.Kind, res.Items[i].Ref.ID, err)
		}
	}
	return res, nil
}

// AddAlias 為品項新增手動別名，並以 NormalizeAlias 計算正規化值。
//
// alias 頭尾空白會先去掉；空白或正規化後為空回傳 ErrInvalidAlias（INVALID_ALIAS）；
// ref 格式不對或品項不存在回傳 ErrNotFound；同一品項重複回傳 ErrAliasExists（ALIAS_EXISTS）。
// by 為建立者使用者 UUID，可為空字串。
func (s *ItemService) AddAlias(ctx context.Context, ref ItemRef, alias, by string) error {
	trimmed := strings.TrimSpace(alias)
	normalized := NormalizeAlias(trimmed)
	if trimmed == "" || normalized == "" {
		return ErrInvalidAlias
	}
	if ref.Validate() != nil {
		return ErrNotFound
	}
	if by != "" && !uuidPattern.MatchString(by) {
		return fmt.Errorf("product: 建立者 ID %q 不是小寫 UUID", by)
	}
	if err := s.repo.AddAlias(ctx, ref, trimmed, normalized, by); err != nil {
		return fmt.Errorf("product: 新增別名 %s %s: %w", ref.Kind, ref.ID, err)
	}
	return nil
}

// DeleteAlias 刪除品項的一筆手動別名（僅限 source = 'manual'）。
//
// alias 空白或正規化後為空回傳 ErrInvalidAlias；ref 格式不對或品項不存在回傳 ErrNotFound；
// 別名不存在回傳 ErrAliasNotFound；食藥署匯入的俗名別名回傳 ErrAliasNotManual。
func (s *ItemService) DeleteAlias(ctx context.Context, ref ItemRef, alias string) error {
	normalized := NormalizeAlias(strings.TrimSpace(alias))
	if normalized == "" {
		return ErrInvalidAlias
	}
	if ref.Validate() != nil {
		return ErrNotFound
	}
	if err := s.repo.DeleteAlias(ctx, ref, normalized); err != nil {
		return fmt.Errorf("product: 刪除別名 %s %s: %w", ref.Kind, ref.ID, err)
	}
	return nil
}

func canonicalizeItem(it *Item) error {
	if err := it.Validate(); err != nil {
		return err
	}
	if it.ServingSize != "" {
		if err := canonicalDecimal("serving_size", &it.ServingSize); err != nil {
			return err
		}
	}
	if it.RefuseRate != "" {
		if err := canonicalDecimal("refuse_rate", &it.RefuseRate); err != nil {
			return err
		}
	}
	for _, f := range it.Per100.fields() {
		if *f.v == "" {
			continue
		}
		if err := canonicalDecimal(f.name, f.v); err != nil {
			return err
		}
	}
	it.Aliases = append([]string(nil), it.Aliases...)
	it.ManualAliases = append([]string(nil), it.ManualAliases...)
	return nil
}
