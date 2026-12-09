package barcode

import (
	"context"
	"errors"
	"testing"

	"github.com/your-org/diet-app/api/internal/product"
)

type fakeFinder struct {
	products map[string]product.Product
	err      error
	asked    []string
}

func (f *fakeFinder) ByGTIN(_ context.Context, gtin string) (product.Product, error) {
	f.asked = append(f.asked, gtin)
	if f.err != nil {
		return product.Product{}, f.err
	}
	p, ok := f.products[gtin]
	if !ok {
		return product.Product{}, product.ErrNotFound
	}
	return p, nil
}

func TestLookup(t *testing.T) {
	finder := &fakeFinder{products: map[string]product.Product{
		"00036000291452": {ID: "p1", GTIN: "00036000291452", Name: "測試洋芋片"},
	}}
	svc := NewService(finder)

	tests := []struct {
		name, code string
		wantID     string
		check      func(error) bool
		wantAsked  bool
	}{
		{"UPC-A", "036000291452", "p1", nil, true},
		{"同一條碼的 EAN-13 寫法查到同一產品", "0036000291452", "p1", nil, true},
		{"檢查碼錯誤", "036000291453", "", func(err error) bool { return errors.Is(err, ErrInvalidGTIN) }, false},
		{"店內碼不查資料庫", "2012345678903", "", func(err error) bool { return errors.Is(err, ErrStoreCode) }, false},
		{"查不到時帶正規化後的 GTIN", "4710088410108", "", func(err error) bool {
			var nf *NotFoundError
			return errors.As(err, &nf) && nf.GTIN == "04710088410108" && errors.Is(err, product.ErrNotFound)
		}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			finder.asked = nil
			got, err := svc.Lookup(context.Background(), tt.code)
			if tt.check == nil && err != nil {
				t.Fatalf("Lookup(%q)：%v", tt.code, err)
			}
			if tt.check != nil && !tt.check(err) {
				t.Fatalf("Lookup(%q) 錯誤 = %v", tt.code, err)
			}
			if got.ID != tt.wantID {
				t.Errorf("Lookup(%q) 產品 = %q，want %q", tt.code, got.ID, tt.wantID)
			}
			if (len(finder.asked) > 0) != tt.wantAsked {
				t.Errorf("Lookup(%q) 查詢資料庫 = %v，want %v", tt.code, finder.asked, tt.wantAsked)
			}
		})
	}
}

func TestLookupDatabaseError(t *testing.T) {
	dbErr := errors.New("連線中斷")
	_, err := NewService(&fakeFinder{err: dbErr}).Lookup(context.Background(), "036000291452")
	var nf *NotFoundError
	if !errors.Is(err, dbErr) || errors.As(err, &nf) {
		t.Errorf("資料庫錯誤應原樣包裝、不視為查不到：%v", err)
	}
}

// *product.Service 必須滿足 ProductFinder。
var _ ProductFinder = (*product.Service)(nil)
