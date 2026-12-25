package fda

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/your-org/diet-app/api/internal/product"
)

const testHeader = "食品分類,資料類別,整合編號,樣品名稱,俗名,樣品英文名稱,內容物描述,廢棄率,分析項分類,分析項,含量單位,每100克含量,樣本數,標準差,每單位含量,每單位重,每單位重含量\n"

func TestParseBasicAndUnits(t *testing.T) {
	// 含 UTF-8 BOM、前後空白、修正熱量 vs 一般熱量、反式脂肪 mg ÷ 1000、俗名拆分去重、樣品平均值、缺值寫法與微量寫法
	rawCSV := "\uFEFF" + testHeader + strings.Join([]string{
		// 白飯（樣品基本資料）：故意同時放「熱量」與「修正熱量」，應採修正熱量 183 而非 190
		`穀物類,樣品基本資料,A0100101,白飯,"白米飯, 熟白飯 , 白 米 飯",White rice,蓬萊米煮熟,0,一般成分,熱量,kcal, 190 ,3,,183,,`,
		`穀物類,樣品基本資料,A0100101,白飯,"白米飯, 熟白飯",White rice,蓬萊米煮熟,0,一般成分,修正熱量,kcal, 183.00 ,3,,183,,`,
		`穀物類,樣品基本資料,A0100101,白飯,"白米飯, 熟白飯",White rice,蓬萊米煮熟,0,一般成分,粗蛋白,g, 3.10 ,3,,,,`,
		`穀物類,樣品基本資料,A0100101,白飯,"白米飯, 熟白飯",White rice,蓬萊米煮熟,0,一般成分,粗脂肪,g, 0.3 ,3,,,,`,
		`穀物類,樣品基本資料,A0100101,白飯,"白米飯, 熟白飯",White rice,蓬萊米煮熟,0,一般成分,飽和脂肪,g, 未檢出 ,3,,,,`,
		`穀物類,樣品基本資料,A0100101,白飯,"白米飯, 熟白飯",White rice,蓬萊米煮熟,0,一般成分,反式脂肪,mg, 15.5 ,3,,,,`,
		`穀物類,樣品基本資料,A0100101,白飯,"白米飯, 熟白飯",White rice,蓬萊米煮熟,0,一般成分,總碳水化合物,g, 41.0 ,3,,,,`,
		`穀物類,樣品基本資料,A0100101,白飯,"白米飯, 熟白飯",White rice,蓬萊米煮熟,0,一般成分,糖質總量,g,   ,3,,,,`,
		`穀物類,樣品基本資料,A0100101,白飯,"白米飯, 熟白飯",White rice,蓬萊米煮熟,0,礦物質,鈉,mg, 2 ,3,,,,`,
		`穀物類,樣品基本資料,A0100101,白飯,"白米飯, 熟白飯",White rice,蓬萊米煮熟,0,礦物質,鈣,mg, 10 ,3,,,,`,
		// 芒果平均值（樣品平均值）：保留，且測廢棄率、缺值 "-"、微量 "Tr"
		`水果類,樣品平均值,C0990101,芒果平均值(西洋種),"芒果，愛文",Mango average,去皮去籽,32.5,一般成分,修正熱量,kcal,50,5,,,,`,
		`水果類,樣品平均值,C0990101,芒果平均值(西洋種),"芒果，愛文",Mango average,去皮去籽,32.5,一般成分,反式脂肪,mg, - ,5,,,,`,
		`水果類,樣品平均值,C0990101,芒果平均值(西洋種),"芒果，愛文",Mango average,去皮去籽,32.5,一般成分,飽和脂肪,g, Tr ,5,,,,`,
		`水果類,樣品平均值,C0990101,芒果平均值(西洋種),"芒果，愛文",Mango average,去皮去籽,32.5,一般成分,糖質總量,g, 11.2 ,5,,,,`,
	}, "\n") + "\n"

	foods, warnings, err := Parse(strings.NewReader(rawCSV))
	if err != nil {
		t.Fatalf("Parse 失敗：%v", err)
	}
	if len(warnings) != 0 {
		t.Fatalf("不應有警告，得到：%v", warnings)
	}
	if len(foods) != 2 {
		t.Fatalf("筆數 = %d, want 2", len(foods))
	}

	rice := foods[0]
	if rice.SourceCode != "A0100101" || rice.Name != "白飯" || rice.NameEn != "White rice" ||
		rice.Category != "穀物類" || rice.Description != "蓬萊米煮熟" || rice.RefuseRate != "0" ||
		rice.DataCategory != product.DataCategorySampleBasic {
		t.Errorf("白飯基本資料不符：%+v", rice)
	}
	wantRicePer100 := product.Per100{
		EnergyKcal:    "183",
		ProteinG:      "3.1",
		FatG:          "0.3",
		SaturatedFatG: "0",      // 未檢出 → 0
		TransFatG:     "0.0155", // 15.5 mg ÷ 1000，精確不捨入
		CarbohydrateG: "41",
		SugarG:        "", // 空白 → 缺值（非 "0"）
		SodiumMg:      "2",
	}
	if rice.Per100 != wantRicePer100 {
		t.Errorf("白飯營養素 = %+v, want %+v", rice.Per100, wantRicePer100)
	}
	if !slices.Equal(rice.CommonNames, []string{"白米飯", "熟白飯"}) {
		t.Errorf("白飯俗名 = %v, want [白米飯 熟白飯]", rice.CommonNames)
	}

	mango := foods[1]
	if mango.SourceCode != "C0990101" || mango.DataCategory != product.DataCategorySampleAverage || mango.RefuseRate != "32.5" {
		t.Errorf("芒果平均值基本資料不符：%+v", mango)
	}
	if mango.Per100.EnergyKcal != "50" || mango.Per100.TransFatG != "" || mango.Per100.SaturatedFatG != "0" || mango.Per100.SugarG != "11.2" {
		t.Errorf("芒果平均值營養素不符：%+v", mango.Per100)
	}
	if !slices.Equal(mango.CommonNames, []string{"芒果", "愛文"}) {
		t.Errorf("芒果俗名 = %v, want [芒果 愛文]", mango.CommonNames)
	}

	stats := Summarize(foods)
	if stats.Total != 2 || stats.SampleBasic != 1 || stats.SampleAverage != 1 ||
		stats.MissingEnergy != 0 || stats.MissingSugar != 1 || stats.MissingTransFat != 1 ||
		stats.MissingProtein != 1 || stats.MissingSodium != 1 {
		t.Errorf("Summarize = %+v", stats)
	}
}

func TestParseNumericAndDivideBy1000(t *testing.T) {
	cases := []struct {
		raw      string
		wantVal  string
		wantWarn bool
	}{
		{"", "", false},
		{"   \u3000 ", "", false},
		{"-", "", false},
		{"—", "", false},
		{"--", "", false},
		{"N/A", "", false},
		{"未檢出", "0", false},
		{"微量", "0", false},
		{"ND", "0", false},
		{"N.D.", "0", false},
		{"Tr", "0", false},
		{"tr.", "0", false},
		{"trace", "0", false},
		{"0", "0", false},
		{"0.000", "0", false},
		{"005.20", "5.2", false},
		{".5", "0.5", false},
		{"123.4500", "123.45", false},
		{"-1", "", true},
		{"1e3", "", true},
		{"約10", "", true},
		{"NaN", "", true},
	}
	for _, tc := range cases {
		got, warn := parseNumericCell(tc.raw)
		if got != tc.wantVal || (warn != "") != tc.wantWarn {
			t.Errorf("parseNumericCell(%q) = (%q, %q), want (%q, warn=%v)", tc.raw, got, warn, tc.wantVal, tc.wantWarn)
		}
	}

	divCases := [][2]string{
		{"0", "0"},
		{"15", "0.015"},
		{"15.5", "0.0155"},
		{"100", "0.1"},
		{"1000", "1"},
		{"1250", "1.25"},
		{"0.5", "0.0005"},
		{"999999.1234", "999.9991234"},
	}
	for _, tc := range divCases {
		if got := divideBy1000(tc[0]); got != tc[1] {
			t.Errorf("divideBy1000(%q) = %q, want %q", tc[0], got, tc[1])
		}
	}
}

func TestParseWarningsAndErrors(t *testing.T) {
	// 1. 各種警告：未知非數值、非預期單位、廢棄率超過 100、缺整合編號、同一整合編號重複不同值
	rawCSV := testHeader + strings.Join([]string{
		`水果類,樣品基本資料,,無編號食物,,,,0,一般成分,修正熱量,kcal,10,,,,,`,
		`水果類,樣品基本資料,F01,測試果,,,,120,一般成分,修正熱量,kcal,約50,,,,,`,
		`水果類,樣品基本資料,F01,測試果,,,,120,一般成分,粗蛋白,mg,5,,,,,`,
		`水果類,樣品基本資料,F01,測試果,,,,120,一般成分,鈉,mg,10,,,,,`,
		`水果類,樣品基本資料,F01,測試果,,,,120,一般成分,鈉,mg,20,,,,,`,
		`水果類,樣品基本資料,F01,測試果,,,,120,一般成分,反式脂肪,g,0.25,,,,,`,
	}, "\n") + "\n"

	foods, warnings, err := Parse(strings.NewReader(rawCSV))
	if err != nil {
		t.Fatalf("Parse 失敗：%v", err)
	}
	if len(foods) != 1 {
		t.Fatalf("筆數 = %d, want 1", len(foods))
	}
	f := foods[0]
	// 異常欄位皆存缺值；鈉保留先出現的 10；反式脂肪原單位已是 g 直接保留 0.25
	if f.RefuseRate != "" || f.Per100.EnergyKcal != "" || f.Per100.ProteinG != "" || f.Per100.SodiumMg != "10" || f.Per100.TransFatG != "0.25" {
		t.Errorf("F01 結果不符：%+v", f)
	}
	if len(warnings) != 5 {
		t.Errorf("預期 5 筆警告，得到 %d：%v", len(warnings), warnings)
	}

	// 2. 缺少必要標題欄位 → error
	if _, _, err := Parse(strings.NewReader("食品分類,樣品名稱\n穀物類,白飯\n")); err == nil {
		t.Error("缺少必要標題應回傳錯誤")
	}

	// 3. 空檔 → error
	if _, _, err := Parse(strings.NewReader("")); err == nil {
		t.Error("空檔應回傳錯誤")
	}

	// 4. 未知資料類別 → 發警告並改存空字串（NULL）
	unkCatCSV := testHeader + `水果類,未知類別,F02,怪果,,,,0,一般成分,修正熱量,kcal,10,,,,,` + "\n"
	unkFoods, unkWarns, err := Parse(strings.NewReader(unkCatCSV))
	if err != nil || len(unkFoods) != 1 || unkFoods[0].DataCategory != "" || len(unkWarns) != 1 {
		t.Errorf("未知資料類別：foods=%+v warns=%v err=%v", unkFoods, unkWarns, err)
	}
}

func TestValidateVersion(t *testing.T) {
	good := []string{"2026-10-05", "  2026-01-01  ", "2024-02-29"}
	for _, v := range good {
		got, err := ValidateVersion(v)
		if err != nil || got != strings.TrimSpace(v) {
			t.Errorf("ValidateVersion(%q) = (%q, %v)", v, got, err)
		}
	}
	bad := []string{"", "20261005", "2026-1-5", "v2", "2026-02-30", "2026/10/05", "2026-10-05T00:00:00Z"}
	for _, v := range bad {
		if _, err := ValidateVersion(v); err == nil {
			t.Errorf("ValidateVersion(%q) 應拒絕", v)
		}
	}
}

func TestParseFileCSVAndZip(t *testing.T) {
	dir := t.TempDir()
	csvContent := testHeader + `穀物類,樣品基本資料,A0100101,白飯,白米飯,White rice,,0,一般成分,修正熱量,kcal,183,,,,,` + "\n"

	// 直接讀 .csv
	csvPath := filepath.Join(dir, "20_2.csv")
	if err := os.WriteFile(csvPath, []byte(csvContent), 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(csvContent))
	wantHash := hex.EncodeToString(sum[:])

	gotCSV, err := ParseFile(csvPath)
	if err != nil {
		t.Fatalf("ParseFile(.csv)：%v", err)
	}
	if gotCSV.SHA256 != wantHash || gotCSV.Entry != "" || len(gotCSV.Foods) != 1 || gotCSV.Foods[0].Per100.EnergyKcal != "183" {
		t.Errorf("ParseFile(.csv) = %+v", gotCSV)
	}

	// 直接讀 .zip（內含 20_2.csv）
	zipPath := filepath.Join(dir, "fda.zip")
	zf, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(zf)
	w, err := zw.Create("20_2.csv")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte(csvContent)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zf.Close(); err != nil {
		t.Fatal(err)
	}

	zipBytes, err := os.ReadFile(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zsum := sha256.Sum256(zipBytes)
	wantZipHash := hex.EncodeToString(zsum[:])

	gotZip, err := ParseFile(zipPath)
	if err != nil {
		t.Fatalf("ParseFile(.zip)：%v", err)
	}
	if gotZip.SHA256 != wantZipHash || gotZip.Entry != "20_2.csv" || len(gotZip.Foods) != 1 {
		t.Errorf("ParseFile(.zip) = %+v", gotZip)
	}
}
