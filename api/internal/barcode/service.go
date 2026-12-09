package barcode

import (
	"context"
	"errors"
	"fmt"

	"github.com/your-org/diet-app/api/internal/product"
)

// ProductFinder 是條碼查詢需要的產品查詢介面；正式實作為 *product.Service（api/CLAUDE.md：經對方 service 查詢，不直接用 pgstore）。
type ProductFinder interface {
	ByGTIN(ctx context.Context, gtin string) (product.Product, error)
}

// ExternalSource 是外部產品資料來源（例如 Open Food Facts）的預留介面，目前沒有實作，Service 也不使用。
//
// 接上時，外部來源的營養數值只能當作候選、不得寫入 nutrition_facts（任務書 9.1 節）；
// products.source 目前只允許 coldstart，需要新的 migration。
type ExternalSource interface {
	ByGTIN(ctx context.Context, gtin string) (product.Product, error)
}

// NotFoundError 表示條碼有效但資料庫沒有這個產品；GTIN 為正規化後的 14 碼，供 APP 引導冷啟動上傳。
// errors.Is(err, product.ErrNotFound) 為真。
type NotFoundError struct {
	GTIN string
}

func (e *NotFoundError) Error() string { return "barcode: 找不到 GTIN " + e.GTIN + " 的產品" }
func (e *NotFoundError) Unwrap() error { return product.ErrNotFound }

// Service 負責條碼查詢流程：驗證與正規化 → 擋下店內碼 → 查自建產品資料庫。
type Service struct {
	products ProductFinder
}

func NewService(products ProductFinder) *Service {
	return &Service{products: products}
}

// Lookup 以 APP 掃到的條碼字串查詢產品。
//
// 錯誤：條碼無效 ErrInvalidGTIN；店內碼 ErrStoreCode（不查資料庫）；查不到 *NotFoundError；其他為資料庫錯誤。
func (s *Service) Lookup(ctx context.Context, code string) (product.Product, error) {
	gtin, err := ParseScan(code)
	if err != nil {
		return product.Product{}, err
	}
	p, err := s.products.ByGTIN(ctx, gtin)
	if errors.Is(err, product.ErrNotFound) {
		return product.Product{}, &NotFoundError{GTIN: gtin}
	}
	if err != nil {
		return product.Product{}, fmt.Errorf("barcode: 查詢 %s: %w", gtin, err)
	}
	return p, nil
}
