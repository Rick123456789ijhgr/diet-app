package product

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
)

// MemoryItems 是記憶體中的 ItemRepository，供開發與單元測試使用（不連資料庫）。
type MemoryItems struct {
	mu     sync.RWMutex
	items  map[ItemRef]Item
	manual map[ItemRef]map[string]struct{} // item -> 正規化後的手動別名集合
}

// NewMemoryItems 以給定的品項建立；品項不符合 Item.Validate 或 ref 重複時回傳錯誤。
// 未指定 ManualAliases 時，產品的初始別名視為手動（manual），食物的初始別名視為食藥署俗名（fda_common_name）。
func NewMemoryItems(items ...Item) (*MemoryItems, error) {
	m := &MemoryItems{
		items:  make(map[ItemRef]Item, len(items)),
		manual: make(map[ItemRef]map[string]struct{}, len(items)),
	}
	for _, it := range items {
		if err := it.Validate(); err != nil {
			return nil, fmt.Errorf("品項 %s %s: %w", it.Ref.Kind, it.Ref.ID, err)
		}
		if _, dup := m.items[it.Ref]; dup {
			return nil, fmt.Errorf("品項重複：%s %s", it.Ref.Kind, it.Ref.ID)
		}
		it.Aliases = append([]string(nil), it.Aliases...)
		man := make(map[string]struct{})
		if len(it.ManualAliases) > 0 {
			for _, a := range it.ManualAliases {
				if n := NormalizeAlias(a); n != "" {
					man[n] = struct{}{}
				}
			}
		} else if it.Ref.Kind == KindProduct {
			for _, a := range it.Aliases {
				if n := NormalizeAlias(a); n != "" {
					man[n] = struct{}{}
				}
			}
		}
		m.manual[it.Ref] = man
		it.ManualAliases = manualAliasesOf(it.Aliases, man)
		m.items[it.Ref] = it
	}
	return m, nil
}

func manualAliasesOf(all []string, man map[string]struct{}) []string {
	var out []string
	for _, a := range all {
		if _, ok := man[NormalizeAlias(a)]; ok {
			out = append(out, a)
		}
	}
	return out
}

func (m *MemoryItems) Item(_ context.Context, ref ItemRef) (Item, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	it, ok := m.items[ref]
	if !ok {
		return Item{}, ErrNotFound
	}
	it.Aliases = append([]string(nil), it.Aliases...)
	it.ManualAliases = append([]string(nil), it.ManualAliases...)
	return it, nil
}

func (m *MemoryItems) Search(_ context.Context, filter SearchFilter, normalizedQuery string) (SearchResult, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	qLower := strings.ToLower(filter.Query)
	matched := make([]Item, 0, len(m.items))
	for _, it := range m.items {
		if filter.Kind != "" && it.Ref.Kind != filter.Kind {
			continue
		}
		if filter.Query != "" && !matchesQuery(it, qLower, normalizedQuery) {
			continue
		}
		it.Aliases = append([]string(nil), it.Aliases...)
		it.ManualAliases = append([]string(nil), it.ManualAliases...)
		matched = append(matched, it)
	}
	slices.SortFunc(matched, func(a, b Item) int {
		if c := cmp.Compare(a.Ref.Kind, b.Ref.Kind); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Name, b.Name); c != 0 {
			return c
		}
		return cmp.Compare(a.Ref.ID, b.Ref.ID)
	})
	total := len(matched)
	if filter.Limit > 0 && len(matched) > filter.Limit {
		matched = matched[:filter.Limit]
	}
	return SearchResult{Items: matched, Total: total}, nil
}

func matchesQuery(it Item, qLower, normQuery string) bool {
	for _, field := range []string{it.Name, it.NameEn, it.Brand, it.Category, it.GTIN} {
		if field == "" {
			continue
		}
		if strings.Contains(strings.ToLower(field), qLower) {
			return true
		}
		if normQuery != "" && strings.Contains(NormalizeAlias(field), normQuery) {
			return true
		}
	}
	for _, a := range it.Aliases {
		if strings.Contains(strings.ToLower(a), qLower) {
			return true
		}
		if normQuery != "" && strings.Contains(NormalizeAlias(a), normQuery) {
			return true
		}
	}
	return false
}

func (m *MemoryItems) AddAlias(_ context.Context, ref ItemRef, alias, normalized, _ string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	it, ok := m.items[ref]
	if !ok {
		return ErrNotFound
	}
	for _, existing := range it.Aliases {
		if NormalizeAlias(existing) == normalized {
			return ErrAliasExists
		}
	}
	it.Aliases = append(append([]string(nil), it.Aliases...), alias)
	if m.manual[ref] == nil {
		m.manual[ref] = make(map[string]struct{})
	}
	m.manual[ref][normalized] = struct{}{}
	it.ManualAliases = manualAliasesOf(it.Aliases, m.manual[ref])
	m.items[ref] = it
	return nil
}

func (m *MemoryItems) DeleteAlias(_ context.Context, ref ItemRef, normalized string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	it, ok := m.items[ref]
	if !ok {
		return ErrNotFound
	}
	idx := -1
	for i, existing := range it.Aliases {
		if NormalizeAlias(existing) == normalized {
			idx = i
			break
		}
	}
	if idx < 0 {
		return ErrAliasNotFound
	}
	if _, isManual := m.manual[ref][normalized]; !isManual {
		return ErrAliasNotManual
	}
	next := make([]string, 0, len(it.Aliases)-1)
	next = append(next, it.Aliases[:idx]...)
	next = append(next, it.Aliases[idx+1:]...)
	delete(m.manual[ref], normalized)
	it.Aliases = next
	it.ManualAliases = manualAliasesOf(it.Aliases, m.manual[ref])
	m.items[ref] = it
	return nil
}

// catalogFile 是 Python InMemoryCatalog 的 JSON 格式（ai/src/dietai/adapters/db/sample_catalog.json）：
// 數值寫成字串，缺值寫成 null。
type catalogFile struct {
	Note  string `json:"note"`
	Items []struct {
		Kind         ItemKind           `json:"kind"`
		ID           string             `json:"id"`
		Name         string             `json:"name"`
		NameEn       *string            `json:"name_en"`
		Brand        *string            `json:"brand"`
		Category     *string            `json:"category"`
		DataCategory *string            `json:"data_category"`
		GTIN         *string            `json:"gtin"`
		Unit         string             `json:"unit"`
		ServingSize  *string            `json:"serving_size"`
		RefuseRate   *string            `json:"refuse_rate"`
		Per100       map[string]*string `json:"per_100"`
		Per100Source *string            `json:"per_100_source"`
		Aliases      []string           `json:"aliases"`
	} `json:"items"`
}

// LoadMemoryItems 讀取與 Python InMemoryCatalog 相同格式的 JSON，讓兩邊可以用同一份示範資料。
func LoadMemoryItems(r io.Reader) (*MemoryItems, error) {
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	var f catalogFile
	if err := dec.Decode(&f); err != nil {
		return nil, fmt.Errorf("product: 讀取品項 JSON: %w", err)
	}
	items := make([]Item, 0, len(f.Items))
	for _, raw := range f.Items {
		it := Item{
			Ref:          ItemRef{Kind: raw.Kind, ID: raw.ID},
			Name:         raw.Name,
			NameEn:       deref(raw.NameEn),
			Brand:        deref(raw.Brand),
			Category:     deref(raw.Category),
			DataCategory: FoodDataCategory(deref(raw.DataCategory)),
			GTIN:         deref(raw.GTIN),
			Unit:         raw.Unit,
			ServingSize:  deref(raw.ServingSize),
			RefuseRate:   deref(raw.RefuseRate),
			Per100Source: Per100Source(deref(raw.Per100Source)),
			Aliases:      raw.Aliases,
		}
		fields := it.Per100.fields()
		known := make(map[string]*string, len(fields))
		for _, fl := range fields {
			known[fl.name] = fl.v
		}
		for name, v := range raw.Per100 {
			dst, ok := known[name]
			if !ok {
				return nil, fmt.Errorf("product: 品項 %s：未知的營養素欄位 %q", raw.ID, name)
			}
			*dst = deref(v)
		}
		items = append(items, it)
	}
	m, err := NewMemoryItems(items...)
	if err != nil {
		return nil, fmt.Errorf("product: %w", err)
	}
	return m, nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
