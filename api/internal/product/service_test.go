package product

import (
	"context"
	"errors"
	"testing"
)

type fakeRepo struct {
	products map[string]Product
	err      error
	calls    int
}

func (f *fakeRepo) ProductByGTIN(_ context.Context, gtin string) (Product, error) {
	f.calls++
	if f.err != nil {
		return Product{}, f.err
	}
	p, ok := f.products[gtin]
	if !ok {
		return Product{}, ErrNotFound
	}
	// 回傳副本，避免測試間共用切片。
	p.Nutrition = append([]Nutrition(nil), p.Nutrition...)
	return p, nil
}

func nutrition(basis Basis, v string) Nutrition {
	return Nutrition{basis, v, v, v, v, v, v, v, v}
}

func TestByGTIN(t *testing.T) {
	repo := &fakeRepo{products: map[string]Product{
		"04710088410108": {
			ID: "p1", GTIN: "04710088410108", Barcode: "4710088410108", Name: "測試餅乾", ContentUnit: "g",
			NetContent: "120.00", ServingSize: "30.50", ServingsPerPackage: "",
			Nutrition: []Nutrition{nutrition(BasisPer100, "2.10"), nutrition(BasisPerServing, "0.00")},
		},
	}}
	got, err := NewService(repo).ByGTIN(context.Background(), "04710088410108")
	if err != nil {
		t.Fatal(err)
	}
	if got.NetContent != "120" || got.ServingSize != "30.5" || got.ServingsPerPackage != "" {
		t.Errorf("基本資料數值 = %q, %q, %q", got.NetContent, got.ServingSize, got.ServingsPerPackage)
	}
	if len(got.Nutrition) != 2 || got.Nutrition[0].Basis != BasisPerServing || got.Nutrition[1].Basis != BasisPer100 {
		t.Fatalf("營養標示順序 = %+v", got.Nutrition)
	}
	if got.Nutrition[0].SodiumMg != "0" || got.Nutrition[1].EnergyKcal != "2.1" {
		t.Errorf("營養數值 = %+v", got.Nutrition)
	}
}

func TestByGTINErrors(t *testing.T) {
	tests := []struct {
		name, gtin string
		repo       *fakeRepo
		wantNF     bool // errors.Is(err, ErrNotFound)
		wantCalls  int
	}{
		{"找不到", "00036000291452", &fakeRepo{}, true, 1},
		{"格式不對不查資料庫", "036000291452", &fakeRepo{}, true, 0},
		{"資料庫錯誤原樣包裝", "00036000291452", &fakeRepo{err: errors.New("連線中斷")}, false, 1},
		{"資料庫回傳非十進位", "00036000291452", &fakeRepo{products: map[string]Product{
			"00036000291452": {ContentUnit: "g", Nutrition: []Nutrition{nutrition(BasisPer100, "1e3")}},
		}}, false, 1},
		{"基準不明", "00036000291452", &fakeRepo{products: map[string]Product{
			"00036000291452": {ContentUnit: "g", Nutrition: []Nutrition{nutrition("per_pack", "1")}},
		}}, false, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := NewService(tt.repo).ByGTIN(context.Background(), tt.gtin)
			if err == nil {
				t.Fatal("應回傳錯誤")
			}
			if errors.Is(err, ErrNotFound) != tt.wantNF {
				t.Errorf("errors.Is(ErrNotFound) = %v，err = %v", !tt.wantNF, err)
			}
			if tt.repo.calls != tt.wantCalls {
				t.Errorf("資料庫查詢次數 = %d，want %d", tt.repo.calls, tt.wantCalls)
			}
		})
	}
}

func TestCanonicalDecimal(t *testing.T) {
	tests := []struct{ in, want string }{
		{"2.10", "2.1"}, {"5.00", "5"}, {"0.00", "0"}, {"100", "100"}, {"10.05", "10.05"}, {"0.5", "0.5"},
	}
	for _, tt := range tests {
		v := tt.in
		if err := canonicalDecimal("x", &v); err != nil || v != tt.want {
			t.Errorf("canonicalDecimal(%q) = %q, %v", tt.in, v, err)
		}
	}
	for _, bad := range []string{"", "-1", "1.", ".5", "1e3", "NaN"} {
		v := bad
		if err := canonicalDecimal("x", &v); err == nil {
			t.Errorf("canonicalDecimal(%q) 應回傳錯誤", bad)
		}
	}
}
