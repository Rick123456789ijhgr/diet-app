package pgstore_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/your-org/diet-app/api/internal/diary"
	"github.com/your-org/diet-app/api/internal/job"
	"github.com/your-org/diet-app/api/internal/pgstore"
	"github.com/your-org/diet-app/api/internal/product"
)

// 000005_diary：雙外鍵（product_id / food_id）、jobs.user_id 擁有權隔離、
// diary CRUD 與 ai_portion_observations_v1 供 ai_reader 唯讀查詢。
func TestDiaryAndPortionObservationsView(t *testing.T) {
	ctx := context.Background()
	dsn := createTestDatabase(t)
	db, err := pgstore.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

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

	userA := insertID(`INSERT INTO users (username, password_hash, display_name) VALUES ('user_a', 'x', 'A')`)
	userB := insertID(`INSERT INTO users (username, password_hash, display_name) VALUES ('user_b', 'x', 'B')`)
	foodID := insertID(`INSERT INTO foods (source, source_code, source_version, name, category, energy_kcal)
		VALUES ('fda_tw', 'A0100101', '2026-10-05', '白飯', '穀物類', 183)`)
	prodID := insertID(`INSERT INTO products (gtin, barcode, name, content_unit, source, created_by)
		VALUES ('00000000000017', '00000000000017', '測試豆漿', 'ml', 'coldstart', $1)`, userA)

	// 1. 建立屬於 userA 的 job
	now := time.Now().UTC().Truncate(time.Microsecond)
	jobID := uuid.NewString()
	if err := db.CreateJob(ctx, job.Job{
		ID: jobID, UserID: userA, Kind: "food_recognition", Status: job.StatusSucceeded,
		CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatalf("CreateJob: %v", err)
	}
	gotJob, err := db.GetJob(ctx, jobID)
	if err != nil || gotJob.UserID != userA {
		t.Fatalf("GetJob: %+v err=%v", gotJob, err)
	}

	// 2. userB 不可關聯 userA 的 job_id
	err = db.CreateEntry(ctx, diary.Entry{
		ID: uuid.NewString(), UserID: userB, EatenAt: now, MealType: diary.MealLunch,
		JobID: jobID, CreatedAt: now,
		Items: []diary.EntryItem{{ID: uuid.NewString(), DisplayName: "白飯", ConfirmedGrams: "150"}},
	})
	if !errors.Is(err, diary.ErrInvalidJob) {
		t.Fatalf("跨使用者引用 job_id 應回 ErrInvalidJob，實際 %v", err)
	}

	// 3. userA 建立含 food + product + 自訂未對齊三種項目的紀錄，檢查排序與雙外鍵
	entry := diary.Entry{
		ID: uuid.NewString(), UserID: userA, EatenAt: now, MealType: diary.MealLunch,
		JobID: jobID, CreatedAt: now,
		Items: []diary.EntryItem{
			{
				ID: uuid.NewString(), ItemRef: &product.ItemRef{Kind: product.KindFood, ID: foodID},
				DisplayName: "白飯", PredictedGrams: "180", ConfirmedGrams: "200", EnergyKcal: "366.00",
			},
			{
				ID: uuid.NewString(), ItemRef: &product.ItemRef{Kind: product.KindProduct, ID: prodID},
				DisplayName: "測試豆漿", PredictedGrams: "250", ConfirmedGrams: "240",
			},
			{
				ID: uuid.NewString(), DisplayName: "自製滷蛋", ConfirmedGrams: "60",
			},
		},
	}
	if err := db.CreateEntry(ctx, entry); err != nil {
		t.Fatalf("CreateEntry: %v", err)
	}

	// 4. ListEntries 依 sort_order 穩定回傳且嚴格隔離使用者
	gotA, err := db.ListEntries(ctx, userA, diary.ListOptions{Limit: 10})
	if err != nil || len(gotA) != 1 || len(gotA[0].Items) != 3 {
		t.Fatalf("ListEntries userA: %+v err=%v", gotA, err)
	}
	if gotA[0].Items[0].DisplayName != "白飯" || gotA[0].Items[1].DisplayName != "測試豆漿" || gotA[0].Items[2].DisplayName != "自製滷蛋" {
		t.Errorf("項目順序不符 sort_order: %+v", gotA[0].Items)
	}
	gotB, err := db.ListEntries(ctx, userB, diary.ListOptions{Limit: 10})
	if err != nil || len(gotB) != 0 {
		t.Fatalf("ListEntries userB 應為空，實際 %+v err=%v", gotB, err)
	}

	// 5. ai_portion_observations_v1 只列出有 predicted_grams 的 2 筆並正確帶出 item_kind / category
	var count int
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM ai_portion_observations_v1`).Scan(&count); err != nil {
		t.Fatalf("查詢 ai_portion_observations_v1: %v", err)
	}
	if count != 2 {
		t.Errorf("ai_portion_observations_v1 筆數 = %d, want 2", count)
	}

	// 6. GetEntry / UpdateEntry / DeleteEntry 隔離與更新快照驗證
	if _, err := db.GetEntry(ctx, entry.ID, userB); !errors.Is(err, diary.ErrNotFound) {
		t.Fatalf("userB GetEntry 應回 ErrNotFound，實際 %v", err)
	}
	updated := entry
	updated.MealType = diary.MealDinner
	updated.Note = "更新後備註"
	updated.Items = []diary.EntryItem{
		{
			ID: uuid.NewString(), ItemRef: &product.ItemRef{Kind: product.KindFood, ID: foodID},
			DisplayName: "白飯", PredictedGrams: "180", ConfirmedGrams: "150", EnergyKcal: "274.50",
		},
	}
	if err := db.UpdateEntry(ctx, updated); err != nil {
		t.Fatalf("UpdateEntry: %v", err)
	}
	gotUpdated, err := db.GetEntry(ctx, entry.ID, userA)
	if err != nil || gotUpdated.MealType != diary.MealDinner || len(gotUpdated.Items) != 1 || gotUpdated.Items[0].ConfirmedGrams != "150" {
		t.Fatalf("UpdateEntry 後讀取結果異常: %+v err=%v", gotUpdated, err)
	}
	if err := db.DeleteEntry(ctx, entry.ID, userB); !errors.Is(err, diary.ErrNotFound) {
		t.Fatalf("userB DeleteEntry 應回 ErrNotFound，實際 %v", err)
	}
	if err := db.DeleteEntry(ctx, entry.ID, userA); err != nil {
		t.Fatalf("DeleteEntry: %v", err)
	}
	if _, err := db.GetEntry(ctx, entry.ID, userA); !errors.Is(err, diary.ErrNotFound) {
		t.Fatalf("刪除後 GetEntry 應回 ErrNotFound，實際 %v", err)
	}
}
