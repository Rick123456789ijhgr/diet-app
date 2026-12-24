package fda

import (
	"bufio"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/your-org/diet-app/api/internal/product"
)

const (
	// SourceFDATW 是 foods.source 對應台灣食藥署資料集的固定值。
	SourceFDATW = "fda_tw"
	// AliasSourceFDACommonName 是 food_aliases.source 對應食藥署俗名的固定值。
	AliasSourceFDACommonName = "fda_common_name"
)

// Food 代表從食藥署長表合併出來的一筆食物（每 100 公克可食部分）。
//
// 選填字串與營養素皆以空字串表示缺值（寫入資料庫為 NULL，不是 "0"）。
type Food struct {
	SourceCode   string
	DataCategory product.FoodDataCategory
	Name         string
	NameEn       string
	Category     string
	Description  string
	RefuseRate   string
	Per100       product.Per100
	CommonNames  []string
}

// Warning 記錄解析過程中遇到但可跳過或轉為缺值的異常（例如未知的非數值寫法、非預期單位）。
type Warning struct {
	Line       int
	SourceCode string
	Field      string
	Message    string
}

// String 回傳易讀的中文警告訊息。
func (w Warning) String() string {
	var b strings.Builder
	if w.Line > 0 {
		fmt.Fprintf(&b, "第 %d 列", w.Line)
	}
	if w.SourceCode != "" {
		if b.Len() > 0 {
			b.WriteString(" ")
		}
		fmt.Fprintf(&b, "[%s]", w.SourceCode)
	}
	if w.Field != "" {
		if b.Len() > 0 {
			b.WriteString(" ")
		}
		b.WriteString(w.Field)
	}
	if b.Len() > 0 {
		b.WriteString("：")
	}
	b.WriteString(w.Message)
	return b.String()
}

const (
	colCategory     = "食品分類"
	colDataCategory = "資料類別"
	colSourceCode   = "整合編號"
	colName         = "樣品名稱"
	colCommonName   = "俗名"
	colNameEn       = "樣品英文名稱"
	colDescription  = "內容物描述"
	colRefuseRate   = "廢棄率"
	colItem         = "分析項"
	colUnit         = "含量單位"
	colPer100       = "每100克含量"
)

var requiredColumns = []string{
	colCategory,
	colDataCategory,
	colSourceCode,
	colName,
	colCommonName,
	colNameEn,
	colDescription,
	colRefuseRate,
	colItem,
	colUnit,
	colPer100,
}

type nutrientKind int

const (
	nutrientNone nutrientKind = iota
	nutrientEnergy
	nutrientProtein
	nutrientFat
	nutrientSaturatedFat
	nutrientTransFat
	nutrientCarbohydrate
	nutrientSugar
	nutrientSodium
)

type nutrientSpec struct {
	kind     nutrientKind
	field    string
	wantUnit string // 小寫期望單位
	allowMG  bool   // true 表示原單位為 mg 時除以 1000 轉 g（反式脂肪）
}

var targetNutrients = map[string]nutrientSpec{
	"修正熱量":   {kind: nutrientEnergy, field: "energy_kcal", wantUnit: "kcal"},
	"粗蛋白":    {kind: nutrientProtein, field: "protein_g", wantUnit: "g"},
	"粗脂肪":    {kind: nutrientFat, field: "fat_g", wantUnit: "g"},
	"飽和脂肪":   {kind: nutrientSaturatedFat, field: "saturated_fat_g", wantUnit: "g"},
	"反式脂肪":   {kind: nutrientTransFat, field: "trans_fat_g", wantUnit: "g", allowMG: true},
	"總碳水化合物": {kind: nutrientCarbohydrate, field: "carbohydrate_g", wantUnit: "g"},
	"糖質總量":   {kind: nutrientSugar, field: "sugar_g", wantUnit: "g"},
	"鈉":      {kind: nutrientSodium, field: "sodium_mg", wantUnit: "mg"},
}

type foodBuilder struct {
	food         Food
	seenAlias    map[string]struct{}
	seenNutrient map[nutrientKind]string
	seenRefuse   bool
}

// Parse 解析食藥署食品營養成分資料集 CSV（長表），依「整合編號」合併為食物清單。
//
// 支援 UTF-8 含 BOM。遇到缺漏欄位或無法辨識的非數值記法時不中斷，改存為缺值並回傳 Warning；
// 標題列缺欄或 CSV 格式損毀時回傳 error。
func Parse(r io.Reader) ([]Food, []Warning, error) {
	br := bufio.NewReader(r)
	if err := skipUTF8BOM(br); err != nil {
		return nil, nil, fmt.Errorf("fda: 讀取檔案開頭: %w", err)
	}

	cr := csv.NewReader(br)
	header, err := cr.Read()
	if errors.Is(err, io.EOF) {
		return nil, nil, errors.New("fda: CSV 檔案是空的，沒有標題列")
	}
	if err != nil {
		return nil, nil, fmt.Errorf("fda: 讀取 CSV 標題列: %w", err)
	}

	idx, err := mapHeaders(header)
	if err != nil {
		return nil, nil, err
	}

	var order []string
	builders := make(map[string]*foodBuilder)
	var warnings []Warning

	line := 1
	for {
		rec, err := cr.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		line++
		if err != nil {
			return nil, nil, fmt.Errorf("fda: 解析 CSV 第 %d 列: %w", line, err)
		}

		code := strings.TrimSpace(rec[idx[colSourceCode]])
		name := strings.TrimSpace(rec[idx[colName]])
		if code == "" {
			warnings = append(warnings, Warning{Line: line, Field: colSourceCode, Message: "缺少整合編號，略過此列"})
			continue
		}
		if name == "" {
			warnings = append(warnings, Warning{Line: line, SourceCode: code, Field: colName, Message: "缺少樣品名稱，略過此列"})
			continue
		}

		b, ok := builders[code]
		if !ok {
			dataCat, catWarn := parseDataCategory(rec[idx[colDataCategory]])
			b = &foodBuilder{
				food: Food{
					SourceCode:   code,
					DataCategory: dataCat,
					Name:         name,
					NameEn:       strings.TrimSpace(rec[idx[colNameEn]]),
					Category:     strings.TrimSpace(rec[idx[colCategory]]),
					Description:  strings.TrimSpace(rec[idx[colDescription]]),
				},
				seenAlias:    make(map[string]struct{}),
				seenNutrient: make(map[nutrientKind]string),
			}
			builders[code] = b
			order = append(order, code)

			if catWarn != "" {
				warnings = append(warnings, Warning{
					Line:       line,
					SourceCode: code,
					Field:      colDataCategory,
					Message:    catWarn,
				})
			}
		} else {
			if name != b.food.Name {
				warnings = append(warnings, Warning{
					Line:       line,
					SourceCode: code,
					Field:      colName,
					Message:    fmt.Sprintf("同一整合編號出現不同樣品名稱 %q（保留 %q）", name, b.food.Name),
				})
			}
			fillIfEmpty(&b.food.NameEn, strings.TrimSpace(rec[idx[colNameEn]]))
			fillIfEmpty(&b.food.Category, strings.TrimSpace(rec[idx[colCategory]]))
			fillIfEmpty(&b.food.Description, strings.TrimSpace(rec[idx[colDescription]]))
			if b.food.DataCategory == "" {
				if dataCat, _ := parseDataCategory(rec[idx[colDataCategory]]); dataCat != "" {
					b.food.DataCategory = dataCat
				}
			}
		}

		// 俗名（多列會重複出現，以 NormalizeAlias 去重保序）
		addCommonNames(b, rec[idx[colCommonName]])

		// 廢棄率（同品項多列會重複出現，只解析第一次出現的非空白值）
		if !b.seenRefuse {
			rawRefuse := strings.TrimSpace(rec[idx[colRefuseRate]])
			if rawRefuse != "" {
				b.seenRefuse = true
				val, warnMsg := parseNumericCell(rawRefuse)
				if warnMsg != "" {
					warnings = append(warnings, Warning{Line: line, SourceCode: code, Field: colRefuseRate, Message: warnMsg})
				} else if val != "" {
					if greaterThan100(val) {
						warnings = append(warnings, Warning{
							Line:       line,
							SourceCode: code,
							Field:      colRefuseRate,
							Message:    fmt.Sprintf("廢棄率 %q 超過 100，改存缺值", rawRefuse),
						})
					} else {
						b.food.RefuseRate = val
					}
				}
			}
		}

		// 八大營養素
		itemName := strings.TrimSpace(rec[idx[colItem]])
		spec, wanted := targetNutrients[itemName]
		if !wanted {
			continue
		}
		rawVal := strings.TrimSpace(rec[idx[colPer100]])
		rawUnit := strings.TrimSpace(rec[idx[colUnit]])

		val, warnMsg := parseNutrientValue(rawVal, rawUnit, spec)
		if warnMsg != "" {
			warnings = append(warnings, Warning{
				Line:       line,
				SourceCode: code,
				Field:      itemName,
				Message:    warnMsg,
			})
			continue
		}
		if val == "" {
			continue
		}

		if prev, dup := b.seenNutrient[spec.kind]; dup {
			if prev != val {
				warnings = append(warnings, Warning{
					Line:       line,
					SourceCode: code,
					Field:      itemName,
					Message:    fmt.Sprintf("重複出現不同數值 %q（保留原值 %q）", val, prev),
				})
			}
			continue
		}
		b.seenNutrient[spec.kind] = val
		setNutrient(&b.food.Per100, spec.kind, val)
	}

	foods := make([]Food, 0, len(order))
	for _, code := range order {
		foods = append(foods, builders[code].food)
	}
	return foods, warnings, nil
}

func skipUTF8BOM(br *bufio.Reader) error {
	bom, err := br.Peek(3)
	if err != nil {
		if errors.Is(err, io.EOF) {
			return nil
		}
		return err
	}
	if len(bom) == 3 && bom[0] == 0xEF && bom[1] == 0xBB && bom[2] == 0xBF {
		_, err = br.Discard(3)
		return err
	}
	return nil
}

func mapHeaders(header []string) (map[string]int, error) {
	idx := make(map[string]int, len(header))
	for i, h := range header {
		name := strings.TrimSpace(strings.TrimPrefix(h, "\uFEFF"))
		if name == "" {
			continue
		}
		if _, exists := idx[name]; !exists {
			idx[name] = i
		}
	}
	var missing []string
	for _, col := range requiredColumns {
		if _, ok := idx[col]; !ok {
			missing = append(missing, col)
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("fda: CSV 標題列缺少必要欄位：%s", strings.Join(missing, "、"))
	}
	return idx, nil
}

func fillIfEmpty(dst *string, v string) {
	if *dst == "" && v != "" {
		*dst = v
	}
}

func parseDataCategory(raw string) (product.FoodDataCategory, string) {
	switch strings.TrimSpace(raw) {
	case "":
		return "", ""
	case "樣品基本資料":
		return product.DataCategorySampleBasic, ""
	case "樣品平均值":
		return product.DataCategorySampleAverage, ""
	default:
		return "", fmt.Sprintf("未列出的資料類別 %q，改存缺值", raw)
	}
}

func addCommonNames(b *foodBuilder, raw string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return
	}
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == '，'
	})
	for _, p := range parts {
		alias := strings.TrimSpace(p)
		norm := product.NormalizeAlias(alias)
		if alias == "" || norm == "" {
			continue
		}
		if _, exists := b.seenAlias[norm]; exists {
			continue
		}
		b.seenAlias[norm] = struct{}{}
		b.food.CommonNames = append(b.food.CommonNames, alias)
	}
}

func parseNutrientValue(rawVal, rawUnit string, spec nutrientSpec) (string, string) {
	val, warnMsg := parseNumericCell(rawVal)
	if warnMsg != "" || val == "" {
		return val, warnMsg
	}

	unit := strings.ToLower(strings.TrimSpace(rawUnit))
	if spec.allowMG {
		switch unit {
		case "mg":
			return divideBy1000(val), ""
		case "g":
			return val, ""
		default:
			return "", fmt.Sprintf("預期單位為 mg 或 g，但收到 %q，改存缺值", rawUnit)
		}
	}
	if unit != spec.wantUnit {
		return "", fmt.Sprintf("預期單位為 %s，但收到 %q，改存缺值", spec.wantUnit, rawUnit)
	}
	return val, ""
}

// parseNumericCell 依 M3-D3 解析單格非負十進位數值。
// 回傳 ("", "") 表示明確缺值；回傳 ("0", "") 表示「未檢出／微量」；無法辨識時回傳 ("", warningMessage)。
func parseNumericCell(raw string) (string, string) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", ""
	}
	lower := strings.ToLower(s)
	switch lower {
	case "-", "—", "--", "n/a":
		return "", ""
	case "未檢出", "微量", "nd", "n.d.", "tr", "tr.", "trace":
		return "0", ""
	}

	canonical, ok := canonicalNonNegativeDecimal(s)
	if !ok {
		return "", fmt.Sprintf("無法辨識的數值寫法 %q，改存缺值", raw)
	}
	return canonical, ""
}

// canonicalNonNegativeDecimal 檢查並整理非負十進位字串（不經 float64，不捨入）。
// 接受 "123"、"0.05"、".5"、"005.20"，拒絕負數、科學記號與非 ASCII 數字。
func canonicalNonNegativeDecimal(s string) (string, bool) {
	if s == "" {
		return "", false
	}
	intPart := s
	fracPart := ""
	if dot := strings.IndexByte(s, '.'); dot >= 0 {
		intPart = s[:dot]
		fracPart = s[dot+1:]
		if strings.IndexByte(fracPart, '.') >= 0 {
			return "", false
		}
	}
	if intPart == "" && fracPart == "" {
		return "", false
	}
	if !allASCIIDigits(intPart) || !allASCIIDigits(fracPart) {
		return "", false
	}
	intPart = strings.TrimLeft(intPart, "0")
	if intPart == "" {
		intPart = "0"
	}
	fracPart = strings.TrimRight(fracPart, "0")
	if fracPart == "" {
		return intPart, true
	}
	return intPart + "." + fracPart, true
}

func allASCIIDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// divideBy1000 以純字串移位把非負十進位數除以 1000（mg → g），保留完整精確位數不捨入。
func divideBy1000(canonical string) string {
	if canonical == "0" {
		return "0"
	}
	intPart := canonical
	fracPart := ""
	if dot := strings.IndexByte(canonical, '.'); dot >= 0 {
		intPart = canonical[:dot]
		fracPart = canonical[dot+1:]
	}
	var shifted string
	if len(intPart) > 3 {
		cut := len(intPart) - 3
		shifted = intPart[:cut] + "." + intPart[cut:] + fracPart
	} else {
		shifted = "0." + strings.Repeat("0", 3-len(intPart)) + intPart + fracPart
	}
	out, _ := canonicalNonNegativeDecimal(shifted)
	return out
}

// greaterThan100 以純字串判斷已正規化的非負十進位數字是否大於 100（供廢棄率檢查）。
func greaterThan100(canonical string) bool {
	intPart := canonical
	fracPart := ""
	if dot := strings.IndexByte(canonical, '.'); dot >= 0 {
		intPart = canonical[:dot]
		fracPart = canonical[dot+1:]
	}
	if len(intPart) > 3 {
		return true
	}
	if len(intPart) < 3 {
		return false
	}
	if intPart > "100" {
		return true
	}
	return intPart == "100" && fracPart != ""
}

func setNutrient(p *product.Per100, kind nutrientKind, val string) {
	switch kind {
	case nutrientEnergy:
		p.EnergyKcal = val
	case nutrientProtein:
		p.ProteinG = val
	case nutrientFat:
		p.FatG = val
	case nutrientSaturatedFat:
		p.SaturatedFatG = val
	case nutrientTransFat:
		p.TransFatG = val
	case nutrientCarbohydrate:
		p.CarbohydrateG = val
	case nutrientSugar:
		p.SugarG = val
	case nutrientSodium:
		p.SodiumMg = val
	}
}
