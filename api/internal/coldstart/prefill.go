package coldstart

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
)

// labelNutrients 把讀取結果的欄位名稱對到草稿的營養素欄位與應有的單位。
var labelNutrients = map[string]struct {
	unit string
	set  func(*Nutrients) **float64
}{
	"energy":        {"kcal", func(n *Nutrients) **float64 { return &n.EnergyKcal }},
	"protein":       {"g", func(n *Nutrients) **float64 { return &n.ProteinG }},
	"fat":           {"g", func(n *Nutrients) **float64 { return &n.FatG }},
	"saturated_fat": {"g", func(n *Nutrients) **float64 { return &n.SaturatedFatG }},
	"trans_fat":     {"g", func(n *Nutrients) **float64 { return &n.TransFatG }},
	"carbohydrate":  {"g", func(n *Nutrients) **float64 { return &n.CarbohydrateG }},
	"sugar":         {"g", func(n *Nutrients) **float64 { return &n.SugarG }},
	"sodium":        {"mg", func(n *Nutrients) **float64 { return &n.SodiumMg }},
}

// prefillFromLabel 以營養標示讀取結果預填草稿，回傳新的草稿（不修改 d）。
//
// 規則（任務書 Phase 2）：
//   - 只填空欄位，組員已輸入的值一律不覆蓋。
//   - 只用已確定欄基準的格（LabelReading.Cells）；欄基準判斷不出時營養素一格都不填。
//   - per_100g、per_100ml 都填到 Per100；兩者同時出現時無法對應到單一基準，不填 Per100。
//   - 單位不符、數值無法解析或超出草稿允許範圍的格略過（與 validateDraft 相同的範圍）。
//   - content_unit 空著時，依每 100 公克／毫升欄（沒有時依每份量的單位）填 g 或 ml。
//   - content_unit 已填、但與標示的單位不同時（草稿 ml、標示每 100 公克），不填每 100 的數值與份量：
//     基準不一致，照填會存成錯誤的基準，交給人核對。
//
// 數值由十進位字串直接轉成 float64（"2.1" → 2.1），與組員手動輸入的精度相同。
func prefillFromLabel(d Draft, r *LabelReading) Draft {
	if r == nil || len(r.Cells) == 0 {
		return d
	}
	out := d.clone()
	has := map[string]bool{}
	for _, c := range r.Cells {
		has[c.Basis] = true
	}
	per100Unit := ""
	switch {
	case has[LabelPer100g] && !has[LabelPer100ml]:
		per100Unit = "g"
	case has[LabelPer100ml] && !has[LabelPer100g]:
		per100Unit = "ml"
	}
	// 草稿已有單位時，只接受單位相同的每 100 欄與份量
	draftUnit := ""
	if !blank(d.ContentUnit) {
		draftUnit = strings.TrimSpace(*d.ContentUnit)
	}
	unitOK := func(u string) bool { return draftUnit == "" || u == draftUnit }
	if !unitOK(per100Unit) {
		per100Unit = ""
	}

	for _, c := range r.Cells {
		switch c.Field {
		case "serving_size":
			if (c.Unit == "g" || c.Unit == "ml") && unitOK(c.Unit) && out.ServingSize == nil {
				if v, ok := parseCell(c.Value, false); ok {
					out.ServingSize = &v
				}
			}
		case "servings":
			if c.Unit == "份" && out.ServingsPerPackage == nil {
				if v, ok := parseCell(c.Value, false); ok {
					out.ServingsPerPackage = &v
				}
			}
		default:
			spec, ok := labelNutrients[c.Field]
			if !ok || c.Unit != spec.unit {
				continue
			}
			perServing := c.Basis == LabelPerServing
			per100 := (c.Basis == LabelPer100g || c.Basis == LabelPer100ml) && per100Unit != ""
			if !perServing && !per100 {
				continue
			}
			v, ok := parseCell(c.Value, true)
			if !ok {
				continue
			}
			target := &draftNutrition(&out).PerServing
			if per100 {
				target = &draftNutrition(&out).Per100
			}
			if *target == nil {
				*target = &Nutrients{}
			}
			if field := spec.set(*target); *field == nil {
				*field = &v
			}
		}
	}

	if blank(out.ContentUnit) {
		unit := per100Unit
		if unit == "" {
			for _, c := range r.Cells {
				if _, ok := parseCell(c.Value, false); ok && c.Field == "serving_size" && (c.Unit == "g" || c.Unit == "ml") {
					unit = c.Unit
				}
			}
		}
		if unit != "" {
			out.ContentUnit = &unit
		}
	}
	return out
}

// draftNutrition 取得草稿的營養數值，沒有時建立。
func draftNutrition(d *Draft) *NutritionDraft {
	if d.Nutrition == nil {
		d.Nutrition = &NutritionDraft{}
	}
	return d.Nutrition
}

// parseCell 把十進位字串轉成數值；範圍同 validateDraft（allowZero 為假時須大於 0，最多兩位小數）。
// 不合法的讀值（例如三位小數）不預填，交給人輸入。
func parseCell(s string, allowZero bool) (float64, bool) {
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || !inRange(v, allowZero) {
		return 0, false
	}
	return v, true
}

// 預填來源（第二輪審查 Q-5）：草稿記住哪些欄位是照片預填、人還沒改過的（Draft.Prefilled），
// 讓介面標示「待核對」，並讓重傳較好的照片時能換掉舊照片的讀值。
//
//   - 預填時（markPrefilled）：預填前沒有值、預填後有值的欄位記為預填。
//   - 重傳同一種照片前（dropPrefill）：仍等於預填值的欄位先清空，再以新照片預填；新照片沒讀到就留空，
//     因為舊照片已被取代，它的讀值沒有人核對過。
//   - 儲存草稿時（keepPrefill）：值與預填值不同的欄位（人改過）不再算預填。
//
// 欄位以路徑表示（barcode、serving_size、nutrition.per_100.sodium_mg），與 InvalidError.Field 相同。

// prefillSource 是預填某欄位的照片種類：條碼來自條碼照片，其餘來自營養標示照片。
func prefillSource(path string) Kind {
	if path == "barcode" {
		return KindBarcode
	}
	return KindLabel
}

// PrefilledFields 回傳草稿中待核對的欄位路徑（依字母排序；沒有時為空切片，不是 nil）。
func PrefilledFields(d Draft) []string {
	out := make([]string, 0, len(d.Prefilled))
	for p := range d.Prefilled {
		out = append(out, p)
	}
	slices.Sort(out)
	return out
}

// draftValues 把草稿攤平成「欄位路徑 → 值」：字串原樣、數值以最短的十進位表示（2.1 → "2.1"），
// 沒填的欄位不列出。經 JSON 轉換，路徑即 JSON 欄位名稱以 . 串接。
func draftValues(d Draft) map[string]string {
	d.Prefilled = nil
	m := draftMap(d)
	out := map[string]string{}
	flatten("", m, out)
	return out
}

func flatten(prefix string, m map[string]any, out map[string]string) {
	for k, v := range m {
		p := k
		if prefix != "" {
			p = prefix + "." + k
		}
		switch v := v.(type) {
		case map[string]any:
			flatten(p, v, out)
		case string:
			out[p] = v
		case float64:
			out[p] = strconv.FormatFloat(v, 'f', -1, 64)
		}
	}
}

func draftMap(d Draft) map[string]any {
	b, _ := json.Marshal(d)
	m := map[string]any{}
	_ = json.Unmarshal(b, &m)
	return m
}

// clearField 回傳清掉 path 欄位的新草稿（不修改 d）；清空後沒有內容的上層物件一併移除。
func clearField(d Draft, path string) Draft {
	m := draftMap(d)
	removePath(m, strings.Split(path, "."))
	b, _ := json.Marshal(m)
	var out Draft
	_ = json.Unmarshal(b, &out)
	return out
}

func removePath(m map[string]any, parts []string) {
	if len(parts) == 1 {
		delete(m, parts[0])
		return
	}
	child, ok := m[parts[0]].(map[string]any)
	if !ok {
		return
	}
	removePath(child, parts[1:])
	if len(child) == 0 {
		delete(m, parts[0])
	}
}

// markPrefilled 把 after 中、before 沒有值的欄位記為預填，回傳新的草稿（不修改兩者）。
func markPrefilled(before, after Draft) Draft {
	out := after.clone()
	was := draftValues(before)
	for p, v := range draftValues(after) {
		if _, ok := was[p]; ok {
			continue
		}
		if out.Prefilled == nil {
			out.Prefilled = map[string]string{}
		}
		out.Prefilled[p] = v
	}
	return out
}

// dropPrefill 在重傳 kind 照片前，清掉由同種照片預填、值仍等於預填值的欄位，並移除這些預填紀錄。
func dropPrefill(d Draft, kind Kind) Draft {
	if len(d.Prefilled) == 0 {
		return d
	}
	vals := draftValues(d)
	out := d.clone()
	for p, v := range d.Prefilled {
		if prefillSource(p) != kind {
			continue
		}
		if vals[p] == v {
			out = clearField(out, p)
		}
		delete(out.Prefilled, p)
	}
	if len(out.Prefilled) == 0 {
		out.Prefilled = nil
	}
	return out
}

// keepPrefill 回傳以 d 為內容、只保留 old 中值仍等於預填值之預填紀錄的草稿（人改過的欄位不再算預填）。
func keepPrefill(old, d Draft) Draft {
	vals := draftValues(d)
	d.Prefilled = nil
	for p, v := range old.Prefilled {
		if vals[p] != v {
			continue
		}
		if d.Prefilled == nil {
			d.Prefilled = map[string]string{}
		}
		d.Prefilled[p] = v
	}
	return d
}
