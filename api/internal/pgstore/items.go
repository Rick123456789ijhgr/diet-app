package pgstore

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/your-org/diet-app/api/internal/product"
)

// Items 回傳 product.ItemRepository 的實作，供 product.ItemService 存取產品、食藥署食物與品名別名。
func (db *DB) Items() product.ItemRepository { return itemRepo{pool: db.pool, q: db.pool} }

type itemRepo struct {
	pool *pgxpool.Pool
	q    querier
}

var _ product.ItemRepository = itemRepo{}

// Item 依品項種類讀取單一目前有效的品項與其別名。
//
// 產品的每 100 換算規則與 ai_food_items_v1 相同（有 per_100 用 label，否則以
// per_serving × 100 ÷ serving_size 換算），以資料庫 NUMERIC 計算並用 ::text 讀出，不經浮點數。
// 別名查詢以 COALESCE(product_id, food_id) 命中既有的 food_aliases_item_idx。
func (r itemRepo) Item(ctx context.Context, ref product.ItemRef) (product.Item, error) {
	if !validID(ref.ID) {
		return product.Item{}, product.ErrNotFound
	}
	switch ref.Kind {
	case product.KindProduct:
		return r.productItem(ctx, ref.ID)
	case product.KindFood:
		return r.foodItem(ctx, ref.ID)
	default:
		return product.Item{}, product.ErrNotFound
	}
}

func (r itemRepo) productItem(ctx context.Context, id string) (product.Item, error) {
	var it product.Item
	var brand, serving, source *string
	var v [8]*string
	var aliases, manualAliases []string
	err := r.q.QueryRow(ctx, `
		SELECT p.id::text, p.name, p.brand, p.gtin, p.content_unit, p.serving_size::text,
		       v.energy_kcal::text, v.protein_g::text, v.fat_g::text, v.saturated_fat_g::text,
		       v.trans_fat_g::text, v.carbohydrate_g::text, v.sugar_g::text, v.sodium_mg::text,
		       v.per_100_source,
		       COALESCE(ARRAY(
		           SELECT a.alias FROM food_aliases a
		           WHERE COALESCE(a.product_id, a.food_id) = p.id AND a.product_id = p.id
		           ORDER BY a.created_at, a.id
		       ), ARRAY[]::text[]),
		       COALESCE(ARRAY(
		           SELECT a.alias FROM food_aliases a
		           WHERE COALESCE(a.product_id, a.food_id) = p.id AND a.product_id = p.id AND a.source = 'manual'
		           ORDER BY a.created_at, a.id
		       ), ARRAY[]::text[])
		FROM products p
		LEFT JOIN LATERAL (
		    SELECT * FROM (
		        SELECT 0 AS priority, 'label'::text AS per_100_source,
		               n.energy_kcal::numeric      AS energy_kcal,     n.protein_g::numeric       AS protein_g,
		               n.fat_g::numeric            AS fat_g,           n.saturated_fat_g::numeric AS saturated_fat_g,
		               n.trans_fat_g::numeric      AS trans_fat_g,     n.carbohydrate_g::numeric  AS carbohydrate_g,
		               n.sugar_g::numeric          AS sugar_g,         n.sodium_mg::numeric       AS sodium_mg
		        FROM nutrition_facts n
		        WHERE n.product_id = p.id AND n.basis = 'per_100' AND n.superseded_at IS NULL
		        UNION ALL
		        SELECT 1, 'derived_from_serving',
		               n.energy_kcal * 100 / p.serving_size, n.protein_g * 100 / p.serving_size,
		               n.fat_g * 100 / p.serving_size, n.saturated_fat_g * 100 / p.serving_size,
		               n.trans_fat_g * 100 / p.serving_size, n.carbohydrate_g * 100 / p.serving_size,
		               n.sugar_g * 100 / p.serving_size, n.sodium_mg * 100 / p.serving_size
		        FROM nutrition_facts n
		        WHERE n.product_id = p.id AND n.basis = 'per_serving' AND n.superseded_at IS NULL
		          AND p.serving_size IS NOT NULL
		    ) candidates
		    ORDER BY priority
		    LIMIT 1
		) v ON true
		WHERE p.id = $1`, id).Scan(
		&it.Ref.ID, &it.Name, &brand, &it.GTIN, &it.Unit, &serving,
		&v[0], &v[1], &v[2], &v[3], &v[4], &v[5], &v[6], &v[7],
		&source, &aliases, &manualAliases,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return product.Item{}, product.ErrNotFound
	}
	if err != nil {
		return product.Item{}, fmt.Errorf("pgstore: 查詢產品品項: %w", err)
	}
	it.Ref.Kind = product.KindProduct
	it.Brand = deref(brand)
	it.ServingSize = deref(serving)
	it.Per100Source = product.Per100Source(deref(source))
	it.Per100 = scanPer100(v)
	it.Aliases = aliases
	it.ManualAliases = manualAliases
	return it, nil
}

func (r itemRepo) foodItem(ctx context.Context, id string) (product.Item, error) {
	var it product.Item
	var nameEn, category, dataCategory, refuseRate *string
	var v [8]*string
	var aliases, manualAliases []string
	err := r.q.QueryRow(ctx, `
		SELECT f.id::text, f.name, f.name_en, f.category, f.data_category, f.refuse_rate::text,
		       f.energy_kcal::text, f.protein_g::text, f.fat_g::text, f.saturated_fat_g::text,
		       f.trans_fat_g::text, f.carbohydrate_g::text, f.sugar_g::text, f.sodium_mg::text,
		       COALESCE(ARRAY(
		           SELECT a.alias FROM food_aliases a
		           WHERE COALESCE(a.product_id, a.food_id) = f.id AND a.food_id = f.id
		           ORDER BY a.created_at, a.id
		       ), ARRAY[]::text[]),
		       COALESCE(ARRAY(
		           SELECT a.alias FROM food_aliases a
		           WHERE COALESCE(a.product_id, a.food_id) = f.id AND a.food_id = f.id AND a.source = 'manual'
		           ORDER BY a.created_at, a.id
		       ), ARRAY[]::text[])
		FROM foods f
		WHERE f.id = $1 AND f.superseded_at IS NULL`, id).Scan(
		&it.Ref.ID, &it.Name, &nameEn, &category, &dataCategory, &refuseRate,
		&v[0], &v[1], &v[2], &v[3], &v[4], &v[5], &v[6], &v[7],
		&aliases, &manualAliases,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return product.Item{}, product.ErrNotFound
	}
	if err != nil {
		return product.Item{}, fmt.Errorf("pgstore: 查詢食物品項: %w", err)
	}
	it.Ref.Kind = product.KindFood
	it.NameEn = deref(nameEn)
	it.Category = deref(category)
	it.DataCategory = product.FoodDataCategory(deref(dataCategory))
	it.RefuseRate = deref(refuseRate)
	it.Unit = "g"
	it.Per100Source = product.SourceFDA
	it.Per100 = scanPer100(v)
	it.Aliases = aliases
	it.ManualAliases = manualAliases
	return it, nil
}

// Search 依品名、英文名、品牌、分類、條碼（原樣或 14 碼 GTIN）與別名（含正規化）搜尋目前有效的品項。
// 查詢基底直接讀取 ai_food_items_v1，確保每 100 換算與 view 完全一致，並以 LEFT JOIN products 取得原樣條碼。
func (r itemRepo) Search(ctx context.Context, filter product.SearchFilter, normalizedQuery string) (product.SearchResult, error) {
	qPattern := ""
	if filter.Query != "" {
		qPattern = "%" + escapeLike(filter.Query) + "%"
	}
	normPattern := ""
	if normalizedQuery != "" {
		normPattern = "%" + escapeLike(normalizedQuery) + "%"
	}
	rows, err := r.q.Query(ctx, `
		WITH matched AS (
			SELECT i.item_kind, i.item_id, i.name, i.name_en, i.brand, i.category, i.data_category,
			       i.gtin, i.unit, i.serving_size, i.refuse_rate,
			       i.energy_kcal, i.protein_g, i.fat_g, i.saturated_fat_g,
			       i.trans_fat_g, i.carbohydrate_g, i.sugar_g, i.sodium_mg,
			       i.per_100_source,
			       COUNT(*) OVER() AS total_count
			FROM ai_food_items_v1 i
			LEFT JOIN products p ON i.item_kind = 'product' AND p.id = i.item_id
			WHERE ($1 = '' OR i.item_kind = $1)
			  AND ($2 = ''
			    OR i.name ILIKE $2 ESCAPE '\'
			    OR COALESCE(i.name_en, '') ILIKE $2 ESCAPE '\'
			    OR COALESCE(i.brand, '') ILIKE $2 ESCAPE '\'
			    OR COALESCE(i.category, '') ILIKE $2 ESCAPE '\'
			    OR COALESCE(i.gtin, '') ILIKE $2 ESCAPE '\'
			    OR COALESCE(p.barcode, '') ILIKE $2 ESCAPE '\'
			    OR ($3 <> '' AND (
			        regexp_replace(lower(normalize(i.name, NFKC)), '\s+', '', 'g') LIKE $3 ESCAPE '\'
			        OR regexp_replace(lower(normalize(COALESCE(i.name_en, ''), NFKC)), '\s+', '', 'g') LIKE $3 ESCAPE '\'
			        OR regexp_replace(lower(normalize(COALESCE(i.brand, ''), NFKC)), '\s+', '', 'g') LIKE $3 ESCAPE '\'
			        OR regexp_replace(lower(normalize(COALESCE(i.category, ''), NFKC)), '\s+', '', 'g') LIKE $3 ESCAPE '\'
			    ))
			    OR EXISTS (
			        SELECT 1 FROM food_aliases a
			        WHERE COALESCE(a.product_id, a.food_id) = i.item_id
			          AND ((i.item_kind = 'product' AND a.product_id = i.item_id)
			            OR (i.item_kind = 'food'    AND a.food_id = i.item_id))
			          AND (a.alias ILIKE $2 ESCAPE '\'
			            OR ($3 <> '' AND a.normalized LIKE $3 ESCAPE '\'))
			    )
			  )
			ORDER BY i.item_kind, i.name, i.item_id
			LIMIT $4
		)
		SELECT m.item_kind, m.item_id::text, m.name, m.name_en, m.brand, m.category, m.data_category,
		       m.gtin, m.unit, m.serving_size::text, m.refuse_rate::text,
		       m.energy_kcal::text, m.protein_g::text, m.fat_g::text, m.saturated_fat_g::text,
		       m.trans_fat_g::text, m.carbohydrate_g::text, m.sugar_g::text, m.sodium_mg::text,
		       m.per_100_source,
		       COALESCE(ARRAY(
		           SELECT a.alias FROM food_aliases a
		           WHERE COALESCE(a.product_id, a.food_id) = m.item_id
		             AND ((m.item_kind = 'product' AND a.product_id = m.item_id)
		               OR (m.item_kind = 'food'    AND a.food_id = m.item_id))
		           ORDER BY a.created_at, a.id
		       ), ARRAY[]::text[]),
		       COALESCE(ARRAY(
		           SELECT a.alias FROM food_aliases a
		           WHERE COALESCE(a.product_id, a.food_id) = m.item_id
		             AND ((m.item_kind = 'product' AND a.product_id = m.item_id)
		               OR (m.item_kind = 'food'    AND a.food_id = m.item_id))
		             AND a.source = 'manual'
		           ORDER BY a.created_at, a.id
		       ), ARRAY[]::text[]),
		       m.total_count
		FROM matched m
		ORDER BY m.item_kind, m.name, m.item_id`,
		string(filter.Kind), qPattern, normPattern, filter.Limit,
	)
	if err != nil {
		return product.SearchResult{}, fmt.Errorf("pgstore: 搜尋品項: %w", err)
	}
	defer rows.Close()

	var res product.SearchResult
	for rows.Next() {
		var it product.Item
		var kind string
		var nameEn, brand, category, dataCategory, gtin, serving, refuseRate, source *string
		var v [8]*string
		var aliases, manualAliases []string
		var total int
		if err := rows.Scan(
			&kind, &it.Ref.ID, &it.Name, &nameEn, &brand, &category, &dataCategory,
			&gtin, &it.Unit, &serving, &refuseRate,
			&v[0], &v[1], &v[2], &v[3], &v[4], &v[5], &v[6], &v[7],
			&source, &aliases, &manualAliases, &total,
		); err != nil {
			return product.SearchResult{}, fmt.Errorf("pgstore: 讀取品項: %w", err)
		}
		it.Ref.Kind = product.ItemKind(kind)
		it.NameEn = deref(nameEn)
		it.Brand = deref(brand)
		it.Category = deref(category)
		it.DataCategory = product.FoodDataCategory(deref(dataCategory))
		it.GTIN = deref(gtin)
		it.ServingSize = deref(serving)
		it.RefuseRate = deref(refuseRate)
		it.Per100Source = product.Per100Source(deref(source))
		it.Per100 = scanPer100(v)
		it.Aliases = aliases
		it.ManualAliases = manualAliases
		res.Items = append(res.Items, it)
		res.Total = total
	}
	if err := rows.Err(); err != nil {
		return product.SearchResult{}, fmt.Errorf("pgstore: 搜尋品項: %w", err)
	}
	return res, nil
}

// escapeLike 跳脫 LIKE／ILIKE 的萬用字元（%、_、\），讓搜尋 "100%" 比對字面上的 %。
func escapeLike(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}

// AddAlias 為目前有效的品項寫入一筆手動別名（source = 'manual'）。
// 食物若已被取代（superseded_at IS NOT NULL）視為找不到，回傳 product.ErrNotFound。
func (r itemRepo) AddAlias(ctx context.Context, ref product.ItemRef, alias, normalized, by string) error {
	if !validID(ref.ID) {
		return product.ErrNotFound
	}
	var sql string
	switch ref.Kind {
	case product.KindProduct:
		sql = `INSERT INTO food_aliases (product_id, alias, normalized, source, created_by)
		       SELECT p.id, $2, $3, 'manual', $4::uuid
		       FROM products p
		       WHERE p.id = $1`
	case product.KindFood:
		// 以 FOR SHARE 鎖定有效食物列，避免與 ImportFDAFoods 取代舊列（FOR UPDATE）同時執行時漏複製手動別名。
		sql = `INSERT INTO food_aliases (food_id, alias, normalized, source, created_by)
		       SELECT f.id, $2, $3, 'manual', $4::uuid
		       FROM (
		           SELECT id FROM foods WHERE id = $1 AND superseded_at IS NULL FOR SHARE
		       ) f`
	default:
		return product.ErrNotFound
	}
	var createdBy *string
	if by != "" {
		createdBy = &by
	}
	tag, err := r.q.Exec(ctx, sql, ref.ID, alias, normalized, createdBy)
	if isUniqueViolation(err, "food_aliases_item_idx") {
		return product.ErrAliasExists
	}
	if err != nil {
		return fmt.Errorf("pgstore: 新增別名: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return product.ErrNotFound
	}
	return nil
}

// DeleteAlias 刪除目前有效品項的一筆手動別名（僅限 source = 'manual'）。
// 品項不存在（或食物已被取代）回傳 product.ErrNotFound；找不到該別名回傳 product.ErrAliasNotFound；
// 非手動別名（source = 'fda_common_name'）回傳 product.ErrAliasNotManual。
// 在單一交易中對有效食物加 FOR SHARE 鎖，與 ImportFDAFoods（FOR UPDATE）協調，避免刪到已被取代的舊列。
func (r itemRepo) DeleteAlias(ctx context.Context, ref product.ItemRef, normalized string) error {
	if !validID(ref.ID) {
		return product.ErrNotFound
	}
	var lockSQL, findAliasSQL string
	switch ref.Kind {
	case product.KindProduct:
		lockSQL = `SELECT id::text FROM products WHERE id = $1 FOR SHARE`
		findAliasSQL = `SELECT id::text, source FROM food_aliases
		                WHERE COALESCE(product_id, food_id) = $1 AND product_id = $1 AND normalized = $2
		                FOR UPDATE`
	case product.KindFood:
		lockSQL = `SELECT id::text FROM foods WHERE id = $1 AND superseded_at IS NULL FOR SHARE`
		findAliasSQL = `SELECT id::text, source FROM food_aliases
		                WHERE COALESCE(product_id, food_id) = $1 AND food_id = $1 AND normalized = $2
		                FOR UPDATE`
	default:
		return product.ErrNotFound
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("pgstore: 開始刪除別名交易: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var lockedID string
	err = tx.QueryRow(ctx, lockSQL, ref.ID).Scan(&lockedID)
	if errors.Is(err, pgx.ErrNoRows) {
		return product.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("pgstore: 檢查品項存在: %w", err)
	}

	var aliasID, source string
	err = tx.QueryRow(ctx, findAliasSQL, ref.ID, normalized).Scan(&aliasID, &source)
	if errors.Is(err, pgx.ErrNoRows) {
		return product.ErrAliasNotFound
	}
	if err != nil {
		return fmt.Errorf("pgstore: 查詢別名: %w", err)
	}
	if source != "manual" {
		return product.ErrAliasNotManual
	}
	tag, err := tx.Exec(ctx, `DELETE FROM food_aliases WHERE id = $1`, aliasID)
	if err != nil {
		return fmt.Errorf("pgstore: 刪除別名: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return product.ErrAliasNotFound
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("pgstore: 提交刪除別名交易: %w", err)
	}
	return nil
}

func scanPer100(v [8]*string) product.Per100 {
	return product.Per100{
		EnergyKcal:    deref(v[0]),
		ProteinG:      deref(v[1]),
		FatG:          deref(v[2]),
		SaturatedFatG: deref(v[3]),
		TransFatG:     deref(v[4]),
		CarbohydrateG: deref(v[5]),
		SugarG:        deref(v[6]),
		SodiumMg:      deref(v[7]),
	}
}
