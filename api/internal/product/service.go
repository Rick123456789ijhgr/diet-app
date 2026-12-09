package product

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Repository 讀取產品；正式實作在 internal/pgstore。
type Repository interface {
	// ProductByGTIN 回傳產品與目前有效（superseded_at IS NULL）的營養標示；數值為資料庫 NUMERIC 的文字形式。
	// 找不到時回傳 ErrNotFound。
	ProductByGTIN(ctx context.Context, gtin string) (Product, error)
}

// Service 是其他領域（例如 barcode）查詢產品的入口。
type Service struct {
	repo Repository
}

func NewService(repo Repository) *Service {
	return &Service{repo: repo}
}

var (
	gtinPattern    = regexp.MustCompile(`^[0-9]{14}$`)
	decimalPattern = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?$`)
)

// ByGTIN 以 14 碼 GTIN 查詢產品；格式不對的 GTIN 視為找不到。
//
// 回傳前把十進位字串整理成最短形式（"2.10" → "2.1"、"5.00" → "5"），營養標示依基準排序。
func (s *Service) ByGTIN(ctx context.Context, gtin string) (Product, error) {
	if !gtinPattern.MatchString(gtin) {
		return Product{}, ErrNotFound
	}
	p, err := s.repo.ProductByGTIN(ctx, gtin)
	if err != nil {
		return Product{}, fmt.Errorf("product: 查詢 %s: %w", gtin, err)
	}
	if err := canonicalize(&p); err != nil {
		return Product{}, fmt.Errorf("product: %s: %w", gtin, err)
	}
	return p, nil
}

// canonicalize 整理所有十進位欄位並排序營養標示；資料庫回傳非預期格式時回傳錯誤，不猜。
func canonicalize(p *Product) error {
	optional := []struct {
		name string
		v    *string
	}{
		{"net_content", &p.NetContent},
		{"serving_size", &p.ServingSize},
		{"servings_per_package", &p.ServingsPerPackage},
	}
	for _, f := range optional {
		if *f.v == "" {
			continue
		}
		if err := canonicalDecimal(f.name, f.v); err != nil {
			return err
		}
	}
	for i := range p.Nutrition {
		n := &p.Nutrition[i]
		if n.Basis != BasisPerServing && n.Basis != BasisPer100 {
			return fmt.Errorf("營養標示基準 %q 不明", n.Basis)
		}
		for _, f := range []struct {
			name string
			v    *string
		}{
			{"energy_kcal", &n.EnergyKcal}, {"protein_g", &n.ProteinG}, {"fat_g", &n.FatG},
			{"saturated_fat_g", &n.SaturatedFatG}, {"trans_fat_g", &n.TransFatG},
			{"carbohydrate_g", &n.CarbohydrateG}, {"sugar_g", &n.SugarG}, {"sodium_mg", &n.SodiumMg},
		} {
			if err := canonicalDecimal(f.name, f.v); err != nil {
				return err
			}
		}
	}
	slices.SortStableFunc(p.Nutrition, func(a, b Nutrition) int { return basisOrder(a.Basis) - basisOrder(b.Basis) })
	return nil
}

func basisOrder(b Basis) int {
	if b == BasisPerServing {
		return 0
	}
	return 1
}

// canonicalDecimal 去掉小數部分結尾的 0 與多餘的小數點；只做字串處理，不經浮點數。
func canonicalDecimal(name string, v *string) error {
	if !decimalPattern.MatchString(*v) {
		return fmt.Errorf("欄位 %s 的值 %q 不是非負十進位數字", name, *v)
	}
	if strings.Contains(*v, ".") {
		*v = strings.TrimSuffix(strings.TrimRight(*v, "0"), ".")
	}
	return nil
}
