package diary

import (
	"context"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/your-org/diet-app/api/internal/nutrition"
	"github.com/your-org/diet-app/api/internal/product"
)

const maxGramsPerItem = 100000.0

// decimalPattern 只接受正規十進位非負數（不含底線、科學記號、正負號），
// 確保通過驗證的字串可直接安全寫入 PostgreSQL NUMERIC 並以 float64 計算。
var decimalPattern = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?$`)

// Service 管理飲食紀錄的驗證、確定性營養計算與讀寫。
type Service struct {
	store Store
	items ItemLookup
	now   func() time.Time
}

// NewService 建立飲食紀錄服務。
func NewService(store Store, items ItemLookup) *Service {
	return &Service{
		store: store,
		items: items,
		now:   func() time.Time { return time.Now().UTC() },
	}
}

// CreateEntry 驗證輸入、依資料庫每 100 營養值與確認克數以 internal/nutrition 計算八項營養素並寫入。
// 嚴格遵守規則 1：絕不採用任何來自 LLM 的營養素或熱量數字。
func (s *Service) CreateEntry(ctx context.Context, in CreateEntryInput) (Entry, error) {
	userID := strings.TrimSpace(in.UserID)
	if _, err := uuid.Parse(userID); err != nil {
		return Entry{}, &ValidationError{Field: "user_id", Message: "使用者識別碼無效"}
	}
	if len(in.Items) == 0 {
		return Entry{}, &ValidationError{Field: "items", Message: "至少須包含一筆食物項目"}
	}
	if len(in.Items) > MaxItemsPerEntry {
		return Entry{}, &ValidationError{
			Field:   "items",
			Message: fmt.Sprintf("單筆飲食紀錄最多包含 %d 項食物", MaxItemsPerEntry),
		}
	}
	mealType := in.MealType
	if mealType == "" {
		mealType = MealUnspecified
	}
	if !validMealType(mealType) {
		return Entry{}, &ValidationError{Field: "meal_type", Message: fmt.Sprintf("不支援的餐別：%s", mealType)}
	}
	jobID := strings.TrimSpace(in.JobID)
	if jobID != "" {
		if _, err := uuid.Parse(jobID); err != nil {
			return Entry{}, &ValidationError{Field: "job_id", Message: "job_id 須為合法 UUID"}
		}
	}

	eatenAt := in.EatenAt
	if eatenAt.IsZero() {
		eatenAt = s.now()
	}

	built, err := s.buildItems(ctx, in.Items)
	if err != nil {
		return Entry{}, err
	}

	entry := Entry{
		ID:                 uuid.NewString(),
		UserID:             userID,
		EatenAt:            eatenAt,
		MealType:           mealType,
		Note:               strings.TrimSpace(in.Note),
		JobID:              jobID,
		RawRecognitionJSON: in.RawRecognitionJSON,
		Items:              built,
		CreatedAt:          s.now(),
	}
	if err := s.store.CreateEntry(ctx, entry); err != nil {
		if errors.Is(err, ErrInvalidJob) || errors.Is(err, ErrItemNotFound) {
			return Entry{}, err
		}
		return Entry{}, fmt.Errorf("diary: 儲存飲食紀錄失敗: %w", err)
	}
	return entry, nil
}

// UpdateEntry 驗證擁有權與輸入，依資料庫每 100 含量與確認克數重新計算八項營養素並寫回。
func (s *Service) UpdateEntry(ctx context.Context, in UpdateEntryInput) (Entry, error) {
	userID := strings.TrimSpace(in.UserID)
	if _, err := uuid.Parse(userID); err != nil {
		return Entry{}, &ValidationError{Field: "user_id", Message: "使用者識別碼無效"}
	}
	entryID := strings.TrimSpace(in.EntryID)
	if _, err := uuid.Parse(entryID); err != nil {
		return Entry{}, &ValidationError{Field: "id", Message: "紀錄識別碼無效"}
	}
	if len(in.Items) == 0 {
		return Entry{}, &ValidationError{Field: "items", Message: "至少須包含一筆食物項目"}
	}
	if len(in.Items) > MaxItemsPerEntry {
		return Entry{}, &ValidationError{
			Field:   "items",
			Message: fmt.Sprintf("單筆飲食紀錄最多包含 %d 項食物", MaxItemsPerEntry),
		}
	}
	if in.MealType != "" && !validMealType(in.MealType) {
		return Entry{}, &ValidationError{Field: "meal_type", Message: fmt.Sprintf("不支援的餐別：%s", in.MealType)}
	}

	existing, err := s.store.GetEntry(ctx, entryID, userID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return Entry{}, ErrNotFound
		}
		return Entry{}, fmt.Errorf("diary: 查詢飲食紀錄失敗: %w", err)
	}

	built, err := s.buildItems(ctx, in.Items)
	if err != nil {
		return Entry{}, err
	}

	updated := existing
	if in.EatenAt != nil && !in.EatenAt.IsZero() {
		updated.EatenAt = *in.EatenAt
	}
	if in.MealType != "" {
		updated.MealType = in.MealType
	}
	if in.Note != nil {
		updated.Note = strings.TrimSpace(*in.Note)
	}
	updated.Items = built

	if err := s.store.UpdateEntry(ctx, updated); err != nil {
		if errors.Is(err, ErrNotFound) || errors.Is(err, ErrItemNotFound) {
			return Entry{}, err
		}
		return Entry{}, fmt.Errorf("diary: 更新飲食紀錄失敗: %w", err)
	}
	return updated, nil
}

// DeleteEntry 刪除屬於指定使用者的飲食紀錄；不存在或非本人所有時回傳 ErrNotFound。
func (s *Service) DeleteEntry(ctx context.Context, userID, entryID string) error {
	uid := strings.TrimSpace(userID)
	if _, err := uuid.Parse(uid); err != nil {
		return &ValidationError{Field: "user_id", Message: "使用者識別碼無效"}
	}
	eid := strings.TrimSpace(entryID)
	if _, err := uuid.Parse(eid); err != nil {
		return &ValidationError{Field: "id", Message: "紀錄識別碼無效"}
	}
	if err := s.store.DeleteEntry(ctx, eid, uid); err != nil {
		if errors.Is(err, ErrNotFound) {
			return ErrNotFound
		}
		return fmt.Errorf("diary: 刪除飲食紀錄失敗: %w", err)
	}
	return nil
}

func (s *Service) buildItems(ctx context.Context, rawItems []CreateItemInput) ([]EntryItem, error) {
	// 同筆紀錄內多個項目參照同一品項時只查一次資料庫，避免重複查詢
	itemCache := make(map[product.ItemRef]product.Item)

	built := make([]EntryItem, 0, len(rawItems))
	for i, it := range rawItems {
		name := strings.TrimSpace(it.DisplayName)
		if name == "" {
			return nil, &ValidationError{Field: fmt.Sprintf("items[%d].display_name", i), Message: "品名不可為空"}
		}
		confStr := strings.TrimSpace(it.ConfirmedGrams)
		grams, err := parsePositiveDecimal(confStr)
		if err != nil {
			return nil, &ValidationError{
				Field:   fmt.Sprintf("items[%d].confirmed_grams", i),
				Message: "確認克數須為大於 0 且不超過 100000 的十進位數字",
			}
		}
		predStr := strings.TrimSpace(it.PredictedGrams)
		if predStr != "" {
			if _, err := parsePositiveDecimal(predStr); err != nil {
				return nil, &ValidationError{
					Field:   fmt.Sprintf("items[%d].predicted_grams", i),
					Message: "估計克數須為大於 0 且不超過 100000 的十進位數字",
				}
			}
		}

		ei := EntryItem{
			ID:             uuid.NewString(),
			ItemRef:        it.ItemRef,
			DisplayName:    name,
			PredictedGrams: predStr,
			ConfirmedGrams: confStr,
		}

		if it.ItemRef != nil {
			if it.ItemRef.Kind != product.KindProduct && it.ItemRef.Kind != product.KindFood {
				return nil, &ValidationError{
					Field:   fmt.Sprintf("items[%d].item_kind", i),
					Message: fmt.Sprintf("不支援的品項種類：%s", it.ItemRef.Kind),
				}
			}
			if _, err := uuid.Parse(it.ItemRef.ID); err != nil {
				return nil, &ValidationError{
					Field:   fmt.Sprintf("items[%d].item_id", i),
					Message: "item_id 須為合法 UUID",
				}
			}
			if s.items == nil {
				return nil, fmt.Errorf("diary: 未設定品項查詢服務")
			}
			dbItem, ok := itemCache[*it.ItemRef]
			if !ok {
				dbItem, err = s.items.Item(ctx, *it.ItemRef)
				if err != nil {
					if errors.Is(err, product.ErrNotFound) {
						return nil, fmt.Errorf("%w (%s/%s)", ErrItemNotFound, it.ItemRef.Kind, it.ItemRef.ID)
					}
					return nil, fmt.Errorf("diary: 查詢品項失敗: %w", err)
				}
				itemCache[*it.ItemRef] = dbItem
			}
			if dbItem.Per100Source != "" {
				if err := applyNutrients(&ei, dbItem.Per100, grams); err != nil {
					return nil, fmt.Errorf("diary: 計算營養素失敗: %w", err)
				}
			}
		}
		built = append(built, ei)
	}
	return built, nil
}

// ListEntries 依使用者與時間範圍查詢飲食紀錄；強制要求合法的 userID（fail-closed）。
func (s *Service) ListEntries(ctx context.Context, userID string, opts ListOptions) ([]Entry, error) {
	uid := strings.TrimSpace(userID)
	if _, err := uuid.Parse(uid); err != nil {
		return nil, &ValidationError{Field: "user_id", Message: "使用者識別碼無效"}
	}
	if opts.From != nil && opts.To != nil && opts.From.After(*opts.To) {
		return nil, &ValidationError{Field: "from", Message: "起始時間不可晚於結束時間"}
	}
	limit := opts.Limit
	if limit == 0 {
		limit = DefaultListLimit
	}
	if limit < 1 || limit > MaxListLimit {
		return nil, &ValidationError{
			Field:   "limit",
			Message: fmt.Sprintf("limit 須介於 1 與 %d 之間", MaxListLimit),
		}
	}
	opts.Limit = limit
	return s.store.ListEntries(ctx, uid, opts)
}

// applyNutrients 依 per100 與克數呼叫純函式 nutrition.FromPer100g 計算八項營養素。
// 資料庫欄位為空字串（缺值）時，輸出亦維持空字串，絕不補 0。
func applyNutrients(dst *EntryItem, per100 product.Per100, grams float64) error {
	var in nutrition.Nutrients
	hasEnergy, vEnergy, err := parseOptionalNonNeg(per100.EnergyKcal)
	if err != nil {
		return err
	}
	hasProtein, vProtein, err := parseOptionalNonNeg(per100.ProteinG)
	if err != nil {
		return err
	}
	hasFat, vFat, err := parseOptionalNonNeg(per100.FatG)
	if err != nil {
		return err
	}
	hasSatFat, vSatFat, err := parseOptionalNonNeg(per100.SaturatedFatG)
	if err != nil {
		return err
	}
	hasTransFat, vTransFat, err := parseOptionalNonNeg(per100.TransFatG)
	if err != nil {
		return err
	}
	hasCarb, vCarb, err := parseOptionalNonNeg(per100.CarbohydrateG)
	if err != nil {
		return err
	}
	hasSugar, vSugar, err := parseOptionalNonNeg(per100.SugarG)
	if err != nil {
		return err
	}
	hasSodium, vSodium, err := parseOptionalNonNeg(per100.SodiumMg)
	if err != nil {
		return err
	}

	in = nutrition.Nutrients{
		EnergyKcal: vEnergy,
		ProteinG:   vProtein,
		FatG:       vFat,
		SatFatG:    vSatFat,
		TransFatG:  vTransFat,
		CarbG:      vCarb,
		SugarG:     vSugar,
		SodiumMg:   vSodium,
	}
	out, err := nutrition.FromPer100g(in, grams)
	if err != nil {
		return err
	}
	if hasEnergy {
		dst.EnergyKcal = format2(out.EnergyKcal)
	}
	if hasProtein {
		dst.ProteinG = format2(out.ProteinG)
	}
	if hasFat {
		dst.FatG = format2(out.FatG)
	}
	if hasSatFat {
		dst.SaturatedFatG = format2(out.SatFatG)
	}
	if hasTransFat {
		dst.TransFatG = format2(out.TransFatG)
	}
	if hasCarb {
		dst.CarbohydrateG = format2(out.CarbG)
	}
	if hasSugar {
		dst.SugarG = format2(out.SugarG)
	}
	if hasSodium {
		dst.SodiumMg = format2(out.SodiumMg)
	}
	return nil
}

func format2(v float64) string {
	return strconv.FormatFloat(math.Round(v*100)/100, 'f', 2, 64)
}

func parsePositiveDecimal(s string) (float64, error) {
	if !decimalPattern.MatchString(s) {
		return 0, errors.New("must be canonical positive decimal")
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 || v > maxGramsPerItem {
		return 0, errors.New("must be positive finite number within bounds")
	}
	return v, nil
}

func parseOptionalNonNeg(s string) (bool, float64, error) {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return false, 0, nil
	}
	if !decimalPattern.MatchString(trimmed) {
		return false, 0, fmt.Errorf("無效的營養素數值 %q", s)
	}
	v, err := strconv.ParseFloat(trimmed, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return false, 0, fmt.Errorf("無效的營養素數值 %q", s)
	}
	return true, v, nil
}

func validMealType(m MealType) bool {
	switch m {
	case MealBreakfast, MealLunch, MealDinner, MealSnack, MealUnspecified:
		return true
	default:
		return false
	}
}
