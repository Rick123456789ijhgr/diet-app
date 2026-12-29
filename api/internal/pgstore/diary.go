package pgstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/your-org/diet-app/api/internal/diary"
	"github.com/your-org/diet-app/api/internal/job"
	"github.com/your-org/diet-app/api/internal/product"
)

// ---------------------------------------------------------------- job.Store

// CreateJob 寫入一筆新的長時間任務紀錄（資料表 jobs）。
func (db *DB) CreateJob(ctx context.Context, j job.Job) error {
	if !validID(j.ID) {
		return fmt.Errorf("pgstore: CreateJob: 無效的任務 ID %q", j.ID)
	}
	var userID any
	if j.UserID != "" {
		if !validID(j.UserID) {
			return fmt.Errorf("pgstore: CreateJob: 無效的使用者 ID %q", j.UserID)
		}
		userID = j.UserID
	}
	_, err := db.pool.Exec(ctx, `
		INSERT INTO jobs (id, user_id, kind, status, result, error, request_id, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
		j.ID, userID, j.Kind, string(j.Status), nullableJSON(j.Result), nullableString(j.Error),
		nullableString(j.RequestID), j.CreatedAt, j.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("pgstore: CreateJob: %w", err)
	}
	return nil
}

// GetJob 依 UUID 查詢任務狀態。
func (db *DB) GetJob(ctx context.Context, id string) (job.Job, error) {
	if !validID(id) {
		return job.Job{}, job.ErrNotFound
	}
	var (
		j      job.Job
		userID sql.NullString
		status string
		result []byte
		errMsg sql.NullString
		reqID  sql.NullString
	)
	err := db.pool.QueryRow(ctx, `
		SELECT id::text, user_id::text, kind, status, result, error, request_id, created_at, updated_at
		FROM jobs WHERE id = $1`, id,
	).Scan(&j.ID, &userID, &j.Kind, &status, &result, &errMsg, &reqID, &j.CreatedAt, &j.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return job.Job{}, job.ErrNotFound
	}
	if err != nil {
		return job.Job{}, fmt.Errorf("pgstore: GetJob: %w", err)
	}
	j.UserID = userID.String
	j.Status = job.Status(status)
	if len(result) > 0 {
		j.Result = json.RawMessage(result)
	}
	j.Error = errMsg.String
	j.RequestID = reqID.String
	return j, nil
}

// UpdateJob 更新任務狀態、結果或錯誤訊息。
func (db *DB) UpdateJob(ctx context.Context, j job.Job) error {
	if !validID(j.ID) {
		return job.ErrNotFound
	}
	tag, err := db.pool.Exec(ctx, `
		UPDATE jobs
		SET status = $2, result = $3, error = $4, updated_at = $5
		WHERE id = $1`,
		j.ID, string(j.Status), nullableJSON(j.Result), nullableString(j.Error), j.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("pgstore: UpdateJob: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return job.ErrNotFound
	}
	return nil
}

// ---------------------------------------------------------------- diary.Store

// CreateEntry 在單一交易內寫入 meal_entries 與所有 meal_entry_items（雙外鍵 product_id / food_id）。
func (db *DB) CreateEntry(ctx context.Context, e diary.Entry) error {
	if !validID(e.UserID) {
		return fmt.Errorf("pgstore: CreateEntry: 無效的使用者 ID")
	}
	var jobID any
	if e.JobID != "" {
		if !validID(e.JobID) {
			return diary.ErrInvalidJob
		}
		jobID = e.JobID
	}

	tx, err := db.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("pgstore: CreateEntry begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// 若關聯了辨識任務，確認該任務存在且屬於同一使用者（避免跨用戶引用他人 job_id）
	if jobID != nil {
		var owner sql.NullString
		err := tx.QueryRow(ctx, `SELECT user_id::text FROM jobs WHERE id = $1`, jobID).Scan(&owner)
		if errors.Is(err, pgx.ErrNoRows) || !owner.Valid || owner.String != e.UserID {
			return diary.ErrInvalidJob
		}
		if err != nil {
			return fmt.Errorf("pgstore: verify job ownership: %w", err)
		}
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO meal_entries (id, user_id, eaten_at, meal_type, note, job_id, raw_recognition_json, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		e.ID, e.UserID, e.EatenAt, string(e.MealType),
		nullableString(e.Note), jobID, nullableJSON(e.RawRecognitionJSON), e.CreatedAt,
	)
	if err != nil {
		if isForeignKeyViolation(err, "meal_entries_job_id_fkey") {
			return diary.ErrInvalidJob
		}
		return fmt.Errorf("pgstore: insert meal_entries: %w", err)
	}

	for sortOrder, it := range e.Items {
		var productID, foodID any
		if it.ItemRef != nil {
			switch it.ItemRef.Kind {
			case product.KindProduct:
				productID = it.ItemRef.ID
			case product.KindFood:
				foodID = it.ItemRef.ID
			}
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO meal_entry_items (
				id, entry_id, sort_order, product_id, food_id, display_name,
				predicted_grams, confirmed_grams,
				energy_kcal, protein_g, fat_g, saturated_fat_g,
				trans_fat_g, carbohydrate_g, sugar_g, sodium_mg
			) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)`,
			it.ID, e.ID, sortOrder, productID, foodID, it.DisplayName,
			nullableString(it.PredictedGrams), it.ConfirmedGrams,
			nullableString(it.EnergyKcal), nullableString(it.ProteinG),
			nullableString(it.FatG), nullableString(it.SaturatedFatG),
			nullableString(it.TransFatG), nullableString(it.CarbohydrateG),
			nullableString(it.SugarG), nullableString(it.SodiumMg),
		)
		if err != nil {
			if isForeignKeyViolation(err, "meal_entry_items_product_id_fkey") ||
				isForeignKeyViolation(err, "meal_entry_items_food_id_fkey") {
				return diary.ErrItemNotFound
			}
			return fmt.Errorf("pgstore: insert meal_entry_items: %w", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("pgstore: CreateEntry commit: %w", err)
	}
	return nil
}

// GetEntry 查詢屬於指定使用者的單筆飲食紀錄（含項目）；不存在或非本人所有時回傳 diary.ErrNotFound。
func (db *DB) GetEntry(ctx context.Context, id, userID string) (diary.Entry, error) {
	if !validID(id) || !validID(userID) {
		return diary.Entry{}, diary.ErrNotFound
	}
	tx, err := db.pool.BeginTx(ctx, pgx.TxOptions{
		IsoLevel:   pgx.RepeatableRead,
		AccessMode: pgx.ReadOnly,
	})
	if err != nil {
		return diary.Entry{}, fmt.Errorf("pgstore: GetEntry begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var (
		e        diary.Entry
		mealType string
	)
	err = tx.QueryRow(ctx, `
		SELECT id::text, user_id::text, eaten_at, meal_type,
		       COALESCE(note, ''), COALESCE(job_id::text, ''), created_at
		FROM meal_entries
		WHERE id = $1 AND user_id = $2`,
		id, userID,
	).Scan(&e.ID, &e.UserID, &e.EatenAt, &mealType, &e.Note, &e.JobID, &e.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return diary.Entry{}, diary.ErrNotFound
	}
	if err != nil {
		return diary.Entry{}, fmt.Errorf("pgstore: GetEntry: %w", err)
	}
	e.MealType = diary.MealType(mealType)

	itemRows, err := tx.Query(ctx, `
		SELECT id::text,
		       COALESCE(product_id::text, ''), COALESCE(food_id::text, ''),
		       display_name, COALESCE(predicted_grams::text, ''), confirmed_grams::text,
		       COALESCE(energy_kcal::text, ''), COALESCE(protein_g::text, ''),
		       COALESCE(fat_g::text, ''), COALESCE(saturated_fat_g::text, ''),
		       COALESCE(trans_fat_g::text, ''), COALESCE(carbohydrate_g::text, ''),
		       COALESCE(sugar_g::text, ''), COALESCE(sodium_mg::text, '')
		FROM meal_entry_items
		WHERE entry_id = $1
		ORDER BY sort_order ASC, id ASC`, e.ID,
	)
	if err != nil {
		return diary.Entry{}, fmt.Errorf("pgstore: GetEntry items: %w", err)
	}
	defer itemRows.Close()

	for itemRows.Next() {
		var (
			it        diary.EntryItem
			productID string
			foodID    string
		)
		if err := itemRows.Scan(
			&it.ID, &productID, &foodID,
			&it.DisplayName, &it.PredictedGrams, &it.ConfirmedGrams,
			&it.EnergyKcal, &it.ProteinG, &it.FatG, &it.SaturatedFatG,
			&it.TransFatG, &it.CarbohydrateG, &it.SugarG, &it.SodiumMg,
		); err != nil {
			return diary.Entry{}, fmt.Errorf("pgstore: scan meal_entry_items: %w", err)
		}
		switch {
		case productID != "":
			it.ItemRef = &product.ItemRef{Kind: product.KindProduct, ID: productID}
		case foodID != "":
			it.ItemRef = &product.ItemRef{Kind: product.KindFood, ID: foodID}
		}
		e.Items = append(e.Items, it)
	}
	if err := itemRows.Err(); err != nil {
		return diary.Entry{}, fmt.Errorf("pgstore: GetEntry itemRows: %w", err)
	}
	return e, nil
}

// UpdateEntry 在單一交易內更新屬於使用者的飲食紀錄並取代其食物項目快照。
func (db *DB) UpdateEntry(ctx context.Context, e diary.Entry) error {
	if !validID(e.ID) || !validID(e.UserID) {
		return diary.ErrNotFound
	}
	tx, err := db.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("pgstore: UpdateEntry begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	tag, err := tx.Exec(ctx, `
		UPDATE meal_entries
		SET eaten_at = $3, meal_type = $4, note = $5
		WHERE id = $1 AND user_id = $2`,
		e.ID, e.UserID, e.EatenAt, string(e.MealType), nullableString(e.Note),
	)
	if err != nil {
		return fmt.Errorf("pgstore: update meal_entries: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return diary.ErrNotFound
	}

	if _, err := tx.Exec(ctx, `DELETE FROM meal_entry_items WHERE entry_id = $1`, e.ID); err != nil {
		return fmt.Errorf("pgstore: delete old meal_entry_items: %w", err)
	}
	for sortOrder, it := range e.Items {
		var productID, foodID any
		if it.ItemRef != nil {
			switch it.ItemRef.Kind {
			case product.KindProduct:
				productID = it.ItemRef.ID
			case product.KindFood:
				foodID = it.ItemRef.ID
			}
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO meal_entry_items (
				id, entry_id, sort_order, product_id, food_id, display_name,
				predicted_grams, confirmed_grams,
				energy_kcal, protein_g, fat_g, saturated_fat_g,
				trans_fat_g, carbohydrate_g, sugar_g, sodium_mg
			) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)`,
			it.ID, e.ID, sortOrder, productID, foodID, it.DisplayName,
			nullableString(it.PredictedGrams), it.ConfirmedGrams,
			nullableString(it.EnergyKcal), nullableString(it.ProteinG),
			nullableString(it.FatG), nullableString(it.SaturatedFatG),
			nullableString(it.TransFatG), nullableString(it.CarbohydrateG),
			nullableString(it.SugarG), nullableString(it.SodiumMg),
		)
		if err != nil {
			if isForeignKeyViolation(err, "meal_entry_items_product_id_fkey") ||
				isForeignKeyViolation(err, "meal_entry_items_food_id_fkey") {
				return diary.ErrItemNotFound
			}
			return fmt.Errorf("pgstore: insert updated meal_entry_items: %w", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("pgstore: UpdateEntry commit: %w", err)
	}
	return nil
}

// DeleteEntry 刪除屬於指定使用者的飲食紀錄（ON DELETE CASCADE 一併刪除項目）。
func (db *DB) DeleteEntry(ctx context.Context, id, userID string) error {
	if !validID(id) || !validID(userID) {
		return diary.ErrNotFound
	}
	tag, err := db.pool.Exec(ctx, `DELETE FROM meal_entries WHERE id = $1 AND user_id = $2`, id, userID)
	if err != nil {
		return fmt.Errorf("pgstore: DeleteEntry: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return diary.ErrNotFound
	}
	return nil
}

// ListEntries 在唯讀 REPEATABLE READ 交易內查詢指定使用者的飲食紀錄（含項目），
// 依 eaten_at 由新到舊排序並套用 LIMIT，不讀取未用於列表的大型 raw_recognition_json。
func (db *DB) ListEntries(ctx context.Context, userID string, opts diary.ListOptions) ([]diary.Entry, error) {
	if !validID(userID) {
		return nil, fmt.Errorf("pgstore: ListEntries: 無效的使用者 ID")
	}
	limit := opts.Limit
	if limit <= 0 {
		limit = diary.DefaultListLimit
	}

	tx, err := db.pool.BeginTx(ctx, pgx.TxOptions{
		IsoLevel:   pgx.RepeatableRead,
		AccessMode: pgx.ReadOnly,
	})
	if err != nil {
		return nil, fmt.Errorf("pgstore: ListEntries begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	rows, err := tx.Query(ctx, `
		SELECT id::text, user_id::text, eaten_at, meal_type,
		       COALESCE(note, ''), COALESCE(job_id::text, ''), created_at
		FROM meal_entries
		WHERE user_id = $1
		  AND ($2::timestamptz IS NULL OR eaten_at >= $2)
		  AND ($3::timestamptz IS NULL OR eaten_at < $3)
		ORDER BY eaten_at DESC, created_at DESC
		LIMIT $4`,
		userID, opts.From, opts.To, limit,
	)
	if err != nil {
		return nil, fmt.Errorf("pgstore: ListEntries: %w", err)
	}
	defer rows.Close()

	var entries []diary.Entry
	indexByID := make(map[string]int)
	ids := make([]string, 0)
	for rows.Next() {
		var (
			e        diary.Entry
			mealType string
		)
		if err := rows.Scan(
			&e.ID, &e.UserID, &e.EatenAt, &mealType,
			&e.Note, &e.JobID, &e.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("pgstore: scan meal_entries: %w", err)
		}
		e.MealType = diary.MealType(mealType)
		indexByID[e.ID] = len(entries)
		entries = append(entries, e)
		ids = append(ids, e.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("pgstore: ListEntries rows: %w", err)
	}
	if len(ids) == 0 {
		return entries, nil
	}

	itemRows, err := tx.Query(ctx, `
		SELECT id::text, entry_id::text,
		       COALESCE(product_id::text, ''), COALESCE(food_id::text, ''),
		       display_name, COALESCE(predicted_grams::text, ''), confirmed_grams::text,
		       COALESCE(energy_kcal::text, ''), COALESCE(protein_g::text, ''),
		       COALESCE(fat_g::text, ''), COALESCE(saturated_fat_g::text, ''),
		       COALESCE(trans_fat_g::text, ''), COALESCE(carbohydrate_g::text, ''),
		       COALESCE(sugar_g::text, ''), COALESCE(sodium_mg::text, '')
		FROM meal_entry_items
		WHERE entry_id = ANY($1::uuid[])
		ORDER BY sort_order ASC, id ASC`, ids,
	)
	if err != nil {
		return nil, fmt.Errorf("pgstore: ListEntries items: %w", err)
	}
	defer itemRows.Close()

	for itemRows.Next() {
		var (
			it        diary.EntryItem
			entryID   string
			productID string
			foodID    string
		)
		if err := itemRows.Scan(
			&it.ID, &entryID, &productID, &foodID,
			&it.DisplayName, &it.PredictedGrams, &it.ConfirmedGrams,
			&it.EnergyKcal, &it.ProteinG, &it.FatG, &it.SaturatedFatG,
			&it.TransFatG, &it.CarbohydrateG, &it.SugarG, &it.SodiumMg,
		); err != nil {
			return nil, fmt.Errorf("pgstore: scan meal_entry_items: %w", err)
		}
		switch {
		case productID != "":
			it.ItemRef = &product.ItemRef{Kind: product.KindProduct, ID: productID}
		case foodID != "":
			it.ItemRef = &product.ItemRef{Kind: product.KindFood, ID: foodID}
		}
		if idx, ok := indexByID[entryID]; ok {
			entries[idx].Items = append(entries[idx].Items, it)
		}
	}
	if err := itemRows.Err(); err != nil {
		return nil, fmt.Errorf("pgstore: ListEntries itemRows: %w", err)
	}
	return entries, nil
}

func nullableString(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func nullableJSON(b json.RawMessage) any {
	if len(b) == 0 {
		return nil
	}
	return []byte(b)
}

func isForeignKeyViolation(err error, constraint string) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23503" && (constraint == "" || pgErr.ConstraintName == constraint)
}
