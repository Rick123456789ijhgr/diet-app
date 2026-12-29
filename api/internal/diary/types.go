package diary

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/your-org/diet-app/api/internal/product"
)

// MealType 是餐別，與 meal_entries.meal_type 的 CHECK 條件一致。
type MealType string

const (
	MealBreakfast   MealType = "breakfast"
	MealLunch       MealType = "lunch"
	MealDinner      MealType = "dinner"
	MealSnack       MealType = "snack"
	MealUnspecified MealType = "unspecified"
)

const (
	// MaxItemsPerEntry 是單筆飲食紀錄最多可包含的食物項目數。
	MaxItemsPerEntry = 50
	// DefaultListLimit 與 MaxListLimit 控制飲食紀錄列表查詢的分頁上限。
	DefaultListLimit = 50
	MaxListLimit     = 200
)

// ValidationError 是輸入驗證錯誤，供 HTTP handler 轉為 400 INVALID_REQUEST。
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string { return e.Message }

var (
	// ErrNotFound 表示找不到指定的飲食紀錄，或該紀錄不屬於目前使用者。
	ErrNotFound = errors.New("diary: 找不到指定的飲食紀錄")
	// ErrItemNotFound 表示指定的產品或食物品項不存在於資料庫。
	ErrItemNotFound = errors.New("diary: 找不到指定的食物或產品品項")
	// ErrInvalidJob 表示指定的 job_id 不存在或不屬於目前使用者。
	ErrInvalidJob = errors.New("diary: 找不到指定的辨識任務")
)

// CreateItemInput 是使用者確認單一食物品項與克數的輸入。
type CreateItemInput struct {
	ItemRef        *product.ItemRef
	DisplayName    string
	PredictedGrams string // 選填，VLM 原始估計克數（十進位字串）
	ConfirmedGrams string // 必填，使用者確認克數（正十進位字串）
}

// CreateEntryInput 是建立一筆飲食紀錄的輸入。
type CreateEntryInput struct {
	UserID             string
	EatenAt            time.Time
	MealType           MealType
	Note               string
	JobID              string
	RawRecognitionJSON json.RawMessage
	Items              []CreateItemInput
}

// UpdateEntryInput 是修改指定飲食紀錄的輸入（項目一律重新依資料庫計算八項營養素）。
type UpdateEntryInput struct {
	UserID   string
	EntryID  string
	EatenAt  *time.Time
	MealType MealType
	Note     *string
	Items    []CreateItemInput
}

// ListOptions 控制飲食紀錄列表查詢的條件與筆數上限。
type ListOptions struct {
	From  *time.Time
	To    *time.Time
	Limit int
}

// EntryItem 是一筆已計算營養素的飲食紀錄項目；空字串表示資料庫缺值（非 0）。
type EntryItem struct {
	ID             string
	ItemRef        *product.ItemRef
	DisplayName    string
	PredictedGrams string
	ConfirmedGrams string
	EnergyKcal     string
	ProteinG       string
	FatG           string
	SaturatedFatG  string
	TransFatG      string
	CarbohydrateG  string
	SugarG         string
	SodiumMg       string
}

// Entry 是一餐的完整飲食紀錄。
type Entry struct {
	ID                 string
	UserID             string
	EatenAt            time.Time
	MealType           MealType
	Note               string
	JobID              string
	RawRecognitionJSON json.RawMessage
	Items              []EntryItem
	CreatedAt          time.Time
}

// ItemLookup 是對模組三食物清單的唯讀查詢介面；正式實作為 *product.ItemService。
type ItemLookup interface {
	Item(ctx context.Context, ref product.ItemRef) (product.Item, error)
}

// Store 是飲食紀錄的持久層介面；正式實作在 pgstore，單元測試用 MemoryStore。
type Store interface {
	CreateEntry(ctx context.Context, e Entry) error
	GetEntry(ctx context.Context, id, userID string) (Entry, error)
	UpdateEntry(ctx context.Context, e Entry) error
	DeleteEntry(ctx context.Context, id, userID string) error
	ListEntries(ctx context.Context, userID string, opts ListOptions) ([]Entry, error)
}
