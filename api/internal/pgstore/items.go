package pgstore

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/your-org/diet-app/api/internal/product"
)

// Items 回傳 product.ItemRepository 的實作，供 product.ItemService 存取產品、食藥署食物與品名別名。
func (db *DB) Items() product.ItemRepository { return itemRepo{q: db.pool} }

type itemRepo struct{ q querier }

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
	var aliases []string
	err := r.q.QueryRow(ctx, `
		SELECT p.id::text, p.name, p.brand, p.gtin, p.content_unit, p.serving_size::text,
		       v.energy_kcal::text, v.protein_g::text, v.fat_g::text, v.saturated_fat_g::text,
		       v.trans_fat_g::text, v.carbohydrate_g::text, v.sugar_g::text, v.sodium_mg::text,
		       v.per_100_source,
		       COALESCE(ARRAY(
		           SELECT a.alias FROM food_aliases a
		           WHERE COALESCE(a.product_id, a.food_id) = p.id AND a.product_id = p.id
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
		&source, &aliases,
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
	return it, nil
}

func (r itemRepo) foodItem(ctx context.Context, id string) (product.Item, error) {
	var it product.Item
	var category *string
	var v [8]*string
	var aliases []string
	err := r.q.QueryRow(ctx, `
		SELECT f.id::text, f.name, f.category,
		       f.energy_kcal::text, f.protein_g::text, f.fat_g::text, f.saturated_fat_g::text,
		       f.trans_fat_g::text, f.carbohydrate_g::text, f.sugar_g::text, f.sodium_mg::text,
		       COALESCE(ARRAY(
		           SELECT a.alias FROM food_aliases a
		           WHERE COALESCE(a.product_id, a.food_id) = f.id AND a.food_id = f.id
		           ORDER BY a.created_at, a.id
		       ), ARRAY[]::text[])
		FROM foods f
		WHERE f.id = $1 AND f.superseded_at IS NULL`, id).Scan(
		&it.Ref.ID, &it.Name, &category,
		&v[0], &v[1], &v[2], &v[3], &v[4], &v[5], &v[6], &v[7],
		&aliases,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return product.Item{}, product.ErrNotFound
	}
	if err != nil {
		return product.Item{}, fmt.Errorf("pgstore: 查詢食物品項: %w", err)
	}
	it.Ref.Kind = product.KindFood
	it.Category = deref(category)
	it.Unit = "g"
	it.Per100Source = product.SourceFDA
	it.Per100 = scanPer100(v)
	it.Aliases = aliases
	return it, nil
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
		sql = `INSERT INTO food_aliases (food_id, alias, normalized, source, created_by)
		       SELECT f.id, $2, $3, 'manual', $4::uuid
		       FROM foods f
		       WHERE f.id = $1 AND f.superseded_at IS NULL`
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
