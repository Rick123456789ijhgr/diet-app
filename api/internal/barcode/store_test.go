package barcode

import (
	"errors"
	"testing"
)

func TestParseScan(t *testing.T) {
	tests := []struct {
		name, code, want string
		wantErr          error
	}{
		{"一般 EAN-13", "4710088410108", "04710088410108", nil},
		{"一般 UPC-A", "036000291452", "00036000291452", nil},
		{"UPC-A 與補 0 的 EAN-13 相同", "0036000291452", "00036000291452", nil},
		{"一般 EAN-8", "96385074", "00000096385074", nil},
		{"一般 GTIN-14", "10012345678902", "10012345678902", nil},
		{"EAN-13 開頭 20", "2012345678903", "", ErrStoreCode},
		{"EAN-13 開頭 29", "2912345678906", "", ErrStoreCode},
		{"EAN-13 開頭 30 不是店內碼", "3012345678902", "03012345678902", nil},
		{"UPC-A 開頭 2（秤重）", "212345678909", "", ErrStoreCode},
		{"UPC-A 開頭 4（店內）", "412345678903", "", ErrStoreCode},
		{"補 0 的 EAN-13 前綴 02", "0212345678909", "", ErrStoreCode},
		{"EAN-8 開頭 2", "20123451", "", ErrStoreCode},
		{"EAN-8 開頭 0", "01234565", "", ErrStoreCode},
		{"GTIN-14 指示碼 0、前綴 20", "02012345678903", "", ErrStoreCode},
		{"GTIN-14 指示碼 1 不是店內碼", "12012345678900", "12012345678900", nil},
		{"店內碼也先驗校驗碼", "2012345678904", "", ErrInvalidGTIN},
		{"長度不對", "123", "", ErrInvalidGTIN},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseScan(tt.code)
			if !errors.Is(err, tt.wantErr) || got != tt.want {
				t.Errorf("ParseScan(%q) = %q, %v；want %q, %v", tt.code, got, err, tt.want, tt.wantErr)
			}
		})
	}
}
