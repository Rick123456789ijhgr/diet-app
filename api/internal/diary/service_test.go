package diary

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/your-org/diet-app/api/internal/product"
)

const (
	testUserA = "11111111-1111-4111-8111-111111111111"
	testUserB = "22222222-2222-4222-8222-222222222222"
	testRice  = "00000000-0000-4000-9000-000000000001"
	testMilk  = "00000000-0000-4000-8000-000000000002"
)

func testCatalog(t *testing.T) *product.ItemService {
	t.Helper()
	memItems, err := product.NewMemoryItems(
		product.Item{
			Ref:          product.ItemRef{Kind: product.KindFood, ID: testRice},
			Name:         "糙米飯",
			Unit:         "g",
			Per100Source: product.SourceFDA,
			Per100: product.Per100{
				EnergyKcal:    "176",
				ProteinG:      "3.8",
				FatG:          "1.2",
				SaturatedFatG: "0.3",
				TransFatG:     "", // 資料庫缺值，不可補 0
				CarbohydrateG: "37.2",
				SugarG:        "0.4",
				SodiumMg:      "3",
			},
		},
		product.Item{
			Ref:          product.ItemRef{Kind: product.KindProduct, ID: testMilk},
			Name:         "無糖豆漿",
			GTIN:         "04710088431234",
			Unit:         "ml",
			Per100Source: product.SourceLabel,
			Per100: product.Per100{
				EnergyKcal:    "37",
				ProteinG:      "4.0",
				FatG:          "1.7",
				SaturatedFatG: "0.25",
				TransFatG:     "0",
				CarbohydrateG: "2.6",
				SugarG:        "0.52",
				SodiumMg:      "22.5",
			},
		},
	)
	if err != nil {
		t.Fatalf("NewMemoryItems 失敗: %v", err)
	}
	return product.NewItemService(memItems)
}

func TestCreateEntryNutritionTableDriven(t *testing.T) {
	itemSvc := testCatalog(t)

	cases := []struct {
		name           string
		ref            *product.ItemRef
		confirmedGrams string
		wantEnergy     string
		wantProtein    string
		wantTransFat   string
		wantSodium     string
	}{
		{
			name:           "150g 糙米飯（含缺值反式脂肪）",
			ref:            &product.ItemRef{Kind: product.KindFood, ID: testRice},
			confirmedGrams: "150",
			wantEnergy:     "264.00",
			wantProtein:    "5.70",
			wantTransFat:   "",
			wantSodium:     "4.50",
		},
		{
			name:           "33.3g 糙米飯（小數四捨五入至兩位）",
			ref:            &product.ItemRef{Kind: product.KindFood, ID: testRice},
			confirmedGrams: "33.3",
			wantEnergy:     "58.61",
			wantProtein:    "1.27",
			wantTransFat:   "",
			wantSodium:     "1.00",
		},
		{
			name:           "250ml 無糖豆漿（反式脂肪為 0 非缺值）",
			ref:            &product.ItemRef{Kind: product.KindProduct, ID: testMilk},
			confirmedGrams: "250",
			wantEnergy:     "92.50",
			wantProtein:    "10.00",
			wantTransFat:   "0.00",
			wantSodium:     "56.25",
		},
		{
			name:           "未對齊自訂品項（不計算營養素）",
			ref:            nil,
			confirmedGrams: "120",
			wantEnergy:     "",
			wantProtein:    "",
			wantTransFat:   "",
			wantSodium:     "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := NewService(NewMemoryStore(), itemSvc)
			entry, err := svc.CreateEntry(context.Background(), CreateEntryInput{
				UserID:   testUserA,
				MealType: MealLunch,
				Items: []CreateItemInput{
					{
						ItemRef:        tc.ref,
						DisplayName:    tc.name,
						PredictedGrams: "180",
						ConfirmedGrams: tc.confirmedGrams,
					},
				},
			})
			if err != nil {
				t.Fatalf("CreateEntry 失敗: %v", err)
			}
			it := entry.Items[0]
			if it.EnergyKcal != tc.wantEnergy {
				t.Errorf("EnergyKcal = %q, want %q", it.EnergyKcal, tc.wantEnergy)
			}
			if it.ProteinG != tc.wantProtein {
				t.Errorf("ProteinG = %q, want %q", it.ProteinG, tc.wantProtein)
			}
			if it.TransFatG != tc.wantTransFat {
				t.Errorf("TransFatG = %q, want %q", it.TransFatG, tc.wantTransFat)
			}
			if it.SodiumMg != tc.wantSodium {
				t.Errorf("SodiumMg = %q, want %q", it.SodiumMg, tc.wantSodium)
			}
		})
	}
}

func TestCreateEntryRejectsInvalidInput(t *testing.T) {
	svc := NewService(NewMemoryStore(), testCatalog(t))

	tooMany := make([]CreateItemInput, MaxItemsPerEntry+1)
	for i := range tooMany {
		tooMany[i] = CreateItemInput{DisplayName: "白飯", ConfirmedGrams: "100"}
	}

	cases := []struct {
		name string
		in   CreateEntryInput
	}{
		{name: "缺少 userID", in: CreateEntryInput{Items: []CreateItemInput{{DisplayName: "白飯", ConfirmedGrams: "100"}}}},
		{name: "非法 userID", in: CreateEntryInput{UserID: "not-a-uuid", Items: []CreateItemInput{{DisplayName: "白飯", ConfirmedGrams: "100"}}}},
		{name: "空項目", in: CreateEntryInput{UserID: testUserA}},
		{name: "超過 50 項", in: CreateEntryInput{UserID: testUserA, Items: tooMany}},
		{name: "不合法餐別", in: CreateEntryInput{
			UserID:   testUserA,
			MealType: "midnight",
			Items:    []CreateItemInput{{DisplayName: "白飯", ConfirmedGrams: "100"}},
		}},
		{name: "非法 jobID", in: CreateEntryInput{
			UserID: testUserA,
			JobID:  "bad-job-id",
			Items:  []CreateItemInput{{DisplayName: "白飯", ConfirmedGrams: "100"}},
		}},
		{name: "負數克數", in: CreateEntryInput{
			UserID: testUserA,
			Items:  []CreateItemInput{{DisplayName: "白飯", ConfirmedGrams: "-50"}},
		}},
		{name: "零克數", in: CreateEntryInput{
			UserID: testUserA,
			Items:  []CreateItemInput{{DisplayName: "白飯", ConfirmedGrams: "0"}},
		}},
		{name: "底線數字格式", in: CreateEntryInput{
			UserID: testUserA,
			Items:  []CreateItemInput{{DisplayName: "白飯", ConfirmedGrams: "1_000"}},
		}},
		{name: "科學記號格式", in: CreateEntryInput{
			UserID: testUserA,
			Items:  []CreateItemInput{{DisplayName: "白飯", ConfirmedGrams: "1e308"}},
		}},
		{name: "超過克數上限", in: CreateEntryInput{
			UserID: testUserA,
			Items:  []CreateItemInput{{DisplayName: "白飯", ConfirmedGrams: "100001"}},
		}},
		{name: "無效估計克數", in: CreateEntryInput{
			UserID: testUserA,
			Items:  []CreateItemInput{{DisplayName: "白飯", PredictedGrams: "NaN", ConfirmedGrams: "100"}},
		}},
		{name: "空白品名", in: CreateEntryInput{
			UserID: testUserA,
			Items:  []CreateItemInput{{DisplayName: "   ", ConfirmedGrams: "100"}},
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := svc.CreateEntry(context.Background(), tc.in)
			var ve *ValidationError
			if !errors.As(err, &ve) {
				t.Fatalf("預期 ValidationError，實際 %v", err)
			}
		})
	}
}

func TestListEntriesIsolatesUsersAndLimits(t *testing.T) {
	store := NewMemoryStore()
	svc := NewService(store, testCatalog(t))
	base := time.Date(2026, 12, 29, 8, 0, 0, 0, time.UTC)

	for i, uid := range []string{testUserA, testUserA, testUserB} {
		_, err := svc.CreateEntry(context.Background(), CreateEntryInput{
			UserID:   uid,
			EatenAt:  base.Add(time.Duration(i) * time.Hour),
			MealType: MealLunch,
			Items:    []CreateItemInput{{DisplayName: "白飯", ConfirmedGrams: "150"}},
		})
		if err != nil {
			t.Fatalf("CreateEntry[%d]: %v", i, err)
		}
	}

	// 只回傳 userA 的資料且套用 Limit
	gotA, err := svc.ListEntries(context.Background(), testUserA, ListOptions{Limit: 1})
	if err != nil {
		t.Fatalf("ListEntries userA: %v", err)
	}
	if len(gotA) != 1 || gotA[0].UserID != testUserA {
		t.Fatalf("預期 1 筆 userA 紀錄，實際 %+v", gotA)
	}

	// 空 userID 與非法區間都拒絕（fail-closed）
	if _, err := svc.ListEntries(context.Background(), "", ListOptions{}); err == nil {
		t.Fatal("空 userID 必須失敗")
	}
	later := base.Add(2 * time.Hour)
	if _, err := svc.ListEntries(context.Background(), testUserA, ListOptions{From: &later, To: &base}); err == nil {
		t.Fatal("from > to 必須失敗")
	}
	if _, err := svc.ListEntries(context.Background(), testUserA, ListOptions{Limit: MaxListLimit + 1}); err == nil {
		t.Fatal("limit 超過上限必須失敗")
	}
}

func TestUpdateAndDeleteEntryRecomputesNutrientsAndIsolatesUsers(t *testing.T) {
	store := NewMemoryStore()
	svc := NewService(store, testCatalog(t))

	created, err := svc.CreateEntry(context.Background(), CreateEntryInput{
		UserID:   testUserA,
		MealType: MealLunch,
		Note:     "原本備註",
		Items: []CreateItemInput{
			{
				ItemRef:        &product.ItemRef{Kind: product.KindFood, ID: testRice},
				DisplayName:    "糙米飯",
				ConfirmedGrams: "100",
			},
		},
	})
	if err != nil {
		t.Fatalf("CreateEntry: %v", err)
	}

	// userB 不可修改或刪除 userA 的紀錄
	if _, err := svc.UpdateEntry(context.Background(), UpdateEntryInput{
		UserID:  testUserB,
		EntryID: created.ID,
		Items:   []CreateItemInput{{DisplayName: "白飯", ConfirmedGrams: "200"}},
	}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("跨使用者 UpdateEntry 預期 ErrNotFound，實際 %v", err)
	}
	if err := svc.DeleteEntry(context.Background(), testUserB, created.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("跨使用者 DeleteEntry 預期 ErrNotFound，實際 %v", err)
	}

	// userA 更新克數 100g → 200g 與餐別／備註，Go 重新計算八項營養素
	newNote := "飯加量"
	updated, err := svc.UpdateEntry(context.Background(), UpdateEntryInput{
		UserID:   testUserA,
		EntryID:  created.ID,
		MealType: MealDinner,
		Note:     &newNote,
		Items: []CreateItemInput{
			{
				ItemRef:        &product.ItemRef{Kind: product.KindFood, ID: testRice},
				DisplayName:    "糙米飯",
				ConfirmedGrams: "200",
			},
		},
	})
	if err != nil {
		t.Fatalf("UpdateEntry: %v", err)
	}
	if updated.MealType != MealDinner || updated.Note != "飯加量" {
		t.Fatalf("餐別或備註未更新: %+v", updated)
	}
	if len(updated.Items) != 1 || updated.Items[0].EnergyKcal != "352.00" {
		t.Fatalf("更新後熱量應重算為 352.00，實際 %+v", updated.Items)
	}

	// userA 刪除成功後，列表應為空且重複刪除回 ErrNotFound
	if err := svc.DeleteEntry(context.Background(), testUserA, created.ID); err != nil {
		t.Fatalf("DeleteEntry: %v", err)
	}
	if err := svc.DeleteEntry(context.Background(), testUserA, created.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("重複刪除預期 ErrNotFound，實際 %v", err)
	}
	remaining, err := svc.ListEntries(context.Background(), testUserA, ListOptions{})
	if err != nil || len(remaining) != 0 {
		t.Fatalf("刪除後應無紀錄，實際 %+v err=%v", remaining, err)
	}
}
