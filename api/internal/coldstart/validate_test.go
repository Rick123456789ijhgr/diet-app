package coldstart

import (
	"errors"
	"testing"
)

func n(v ...float64) Nutrients {
	p := func(x float64) *float64 { return &x }
	return Nutrients{p(v[0]), p(v[1]), p(v[2]), p(v[3]), p(v[4]), p(v[5]), p(v[6]), p(v[7])}
}

func TestNutritionIssues(t *testing.T) {
	serving := 30.0
	tests := []struct {
		name       string
		perServing Nutrients
		per100     Nutrients
		serving    *float64
		want       []string
	}{
		{"一致", n(156, 2.1, 9, 3, 0, 15.9, 0.6, 150), n(520, 7, 30, 10, 0, 53, 2, 500), &serving, nil},
		// 標示四捨五入：每份熱量 157（換算 156）在容許範圍內
		{"四捨五入的誤差", n(157, 2.1, 9, 3, 0, 15.9, 0.6, 150), n(520, 7, 30, 10, 0, 53, 2, 500), &serving, nil},
		// 低於門檻標示為 0：每 100 g 糖 1.5 g，每份換算 0.45 g（0.5 g 以下可標示為 0）
		{"低於門檻標示為 0", n(156, 2.1, 9, 3, 0, 15.9, 0, 150), n(520, 7, 30, 10, 0, 53, 1.5, 500), &serving, nil},
		// 每份 0.6 g 已超過門檻，不可標示為 0
		{"超過門檻卻標示為 0", n(156, 2.1, 9, 3, 0, 15.9, 0, 150), n(520, 7, 30, 10, 0, 53, 2, 500), &serving, []string{"BASIS_MISMATCH:sugar_g"}},
		{"熱量換算不符", n(200, 2.1, 9, 3, 0, 15.9, 0.6, 150), n(520, 7, 30, 10, 0, 53, 2, 500), &serving, []string{"BASIS_MISMATCH:energy_kcal"}},
		{"沒有份量時不比較兩欄", n(200, 2.1, 9, 3, 0, 15.9, 0.6, 150), n(520, 7, 30, 10, 0, 53, 2, 500), nil, nil},
		{"飽和＋反式大於脂肪", n(156, 2.1, 9, 8, 2, 15.9, 0.6, 150), n(520, 7, 30, 10, 0, 53, 2, 500), nil, []string{"FAT_PARTS_EXCEED_FAT:per_serving"}},
		{"糖大於碳水", n(156, 2.1, 9, 3, 0, 15.9, 0.6, 150), n(520, 7, 30, 10, 0, 53, 60, 500), nil, []string{"SUGAR_EXCEEDS_CARBOHYDRATE:per_100"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []string
			for _, i := range NutritionIssues(tt.perServing, tt.per100, tt.serving) {
				key := i.Code + ":" + i.Nutrient
				if i.Code != "BASIS_MISMATCH" {
					key = i.Code + ":" + i.Basis
				}
				got = append(got, key)
			}
			if len(got) != len(tt.want) {
				t.Fatalf("issues = %v，預期 %v", got, tt.want)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Errorf("issues = %v，預期 %v", got, tt.want)
				}
			}
		})
	}
}

func TestRound2(t *testing.T) {
	for in, want := range map[float64]float64{1.005: 1, 1.006: 1.01, 2.346: 2.35, 0: 0} {
		if got := Round2(in); got != want {
			t.Errorf("Round2(%v) = %v，預期 %v", in, got, want)
		}
	}
}

// 數值不替人捨入（第二輪審查 CS-3）：float64 捨入方向不固定，-0.004 也會被捨成 0 而通過，
// 所以超過兩位小數或負值一律拒絕，人看到的就是要存的值。
func TestValidateDraftRejectsMoreThanTwoDecimalsAndNegatives(t *testing.T) {
	p := func(x float64) *float64 { return &x }
	tests := []struct {
		v    float64
		want bool // 是否合法
	}{
		{1.005, false},
		{0.285, false},
		{2.675, false},
		{-0.004, false},
		{0.001, false},
		{-1, false},
		{0, true},
		{2.68, true},
		{0.1, true},
		{1.5, true},
		{99999999.99, true},
		{100000000, false},
	}
	for _, tt := range tests {
		d := Draft{Nutrition: &NutritionDraft{Per100: &Nutrients{SodiumMg: p(tt.v)}}}
		err := validateDraft(d)
		if (err == nil) != tt.want {
			t.Errorf("sodium_mg=%v：err=%v，預期合法=%v", tt.v, err, tt.want)
		}
		var ie *InvalidError
		if err != nil && (!errors.As(err, &ie) || ie.Code != "INVALID_DRAFT" || ie.Field != "nutrition.per_100.sodium_mg") {
			t.Errorf("sodium_mg=%v：錯誤 = %#v", tt.v, err)
		}
	}
	// 必須大於 0 的欄位：0 與三位小數都拒絕
	for _, v := range []float64{0, 30.125, -5} {
		if err := validateDraft(Draft{ServingSize: p(v)}); err == nil {
			t.Errorf("serving_size=%v 應被拒絕", v)
		}
	}
	if err := validateDraft(Draft{ServingSize: p(30.5)}); err != nil {
		t.Errorf("serving_size=30.5：%v", err)
	}
}

// 預填同樣不收三位小數與負值：不合法的讀值不填，交給人輸入。
func TestParseCellUsesSameRange(t *testing.T) {
	for s, want := range map[string]bool{"1.005": false, "-0.004": false, "2.1": true, "0": true, "0.50": true} {
		if _, ok := parseCell(s, true); ok != want {
			t.Errorf("parseCell(%q) ok=%v，預期 %v", s, ok, want)
		}
	}
}
