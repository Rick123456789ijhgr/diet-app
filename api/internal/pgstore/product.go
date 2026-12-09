package pgstore

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/your-org/diet-app/api/internal/product"
)

// Products 回傳 product.Repository 的實作。
//
// DB 本身的 ProductByGTIN 是給 coldstart 用的（回傳 coldstart.Product，數值為 float64），
// 條碼查詢要的是十進位字串，所以另外包一個型別，避免方法名稱衝突。
func (db *DB) Products() product.Repository { return productRepo{q: db.pool} }

type productRepo struct{ q querier }

// ProductByGTIN 以單一查詢讀出產品與目前有效（superseded_at IS NULL）的營養標示，兩者來自同一個快照。
// NUMERIC 一律以 ::text 讀出，不經浮點數。
func (r productRepo) ProductByGTIN(ctx context.Context, gtin string) (product.Product, error) {
	rows, err := r.q.Query(ctx, `
		SELECT p.id::text, p.gtin, p.barcode, p.name, p.brand, p.net_content::text, p.content_unit,
		       p.serving_size::text, p.servings_per_package::text,
		       n.basis, n.energy_kcal::text, n.protein_g::text, n.fat_g::text, n.saturated_fat_g::text,
		       n.trans_fat_g::text, n.carbohydrate_g::text, n.sugar_g::text, n.sodium_mg::text
		FROM products p
		LEFT JOIN nutrition_facts n ON n.product_id = p.id AND n.superseded_at IS NULL
		WHERE p.gtin = $1
		ORDER BY n.basis`, gtin)
	if err != nil {
		return product.Product{}, fmt.Errorf("pgstore: 查詢產品: %w", err)
	}
	var p product.Product
	found := false
	_, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (struct{}, error) {
		var brand, net, serving, servings, basis *string
		var n product.Nutrition
		var v [8]*string
		err := row.Scan(&p.ID, &p.GTIN, &p.Barcode, &p.Name, &brand, &net, &p.ContentUnit, &serving, &servings,
			&basis, &v[0], &v[1], &v[2], &v[3], &v[4], &v[5], &v[6], &v[7])
		if err != nil {
			return struct{}{}, err
		}
		found = true
		p.Brand, p.NetContent, p.ServingSize, p.ServingsPerPackage = deref(brand), deref(net), deref(serving), deref(servings)
		if basis == nil { // 沒有任何有效的營養標示（LEFT JOIN 的空列）
			return struct{}{}, nil
		}
		n.Basis = product.Basis(*basis)
		for i, dst := range []*string{&n.EnergyKcal, &n.ProteinG, &n.FatG, &n.SaturatedFatG, &n.TransFatG,
			&n.CarbohydrateG, &n.SugarG, &n.SodiumMg} {
			*dst = deref(v[i])
		}
		p.Nutrition = append(p.Nutrition, n)
		return struct{}{}, nil
	})
	if err != nil {
		return product.Product{}, fmt.Errorf("pgstore: 讀取產品: %w", err)
	}
	if !found {
		return product.Product{}, product.ErrNotFound
	}
	return p, nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
