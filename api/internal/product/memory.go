package product

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"sync"
)

// MemoryItems 是記憶體中的 ItemRepository，供開發與單元測試使用（不連資料庫）。
type MemoryItems struct {
	mu    sync.RWMutex
	items map[ItemRef]Item
}

// NewMemoryItems 以給定的品項建立；品項不符合 Item.Validate 或 ref 重複時回傳錯誤。
func NewMemoryItems(items ...Item) (*MemoryItems, error) {
	m := &MemoryItems{items: make(map[ItemRef]Item, len(items))}
	for _, it := range items {
		if err := it.Validate(); err != nil {
			return nil, fmt.Errorf("品項 %s %s: %w", it.Ref.Kind, it.Ref.ID, err)
		}
		if _, dup := m.items[it.Ref]; dup {
			return nil, fmt.Errorf("品項重複：%s %s", it.Ref.Kind, it.Ref.ID)
		}
		it.Aliases = append([]string(nil), it.Aliases...)
		m.items[it.Ref] = it
	}
	return m, nil
}

func (m *MemoryItems) Item(_ context.Context, ref ItemRef) (Item, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	it, ok := m.items[ref]
	if !ok {
		return Item{}, ErrNotFound
	}
	it.Aliases = append([]string(nil), it.Aliases...)
	return it, nil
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
		Brand        *string            `json:"brand"`
		Category     *string            `json:"category"`
		GTIN         *string            `json:"gtin"`
		Unit         string             `json:"unit"`
		ServingSize  *string            `json:"serving_size"`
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
			Brand:        deref(raw.Brand),
			Category:     deref(raw.Category),
			GTIN:         deref(raw.GTIN),
			Unit:         raw.Unit,
			ServingSize:  deref(raw.ServingSize),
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
