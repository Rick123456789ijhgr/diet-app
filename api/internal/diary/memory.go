package diary

import (
	"context"
	"sort"
	"sync"
)

// MemoryStore 是測試用的記憶體飲食紀錄儲存。
type MemoryStore struct {
	mu      sync.RWMutex
	entries []Entry
}

// NewMemoryStore 建立空的記憶體飲食紀錄儲存。
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{}
}

func (m *MemoryStore) CreateEntry(_ context.Context, e Entry) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.entries = append(m.entries, e)
	return nil
}

func (m *MemoryStore) ListEntries(_ context.Context, userID string, opts ListOptions) ([]Entry, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []Entry
	for _, e := range m.entries {
		if e.UserID != userID {
			continue
		}
		if opts.From != nil && e.EatenAt.Before(*opts.From) {
			continue
		}
		if opts.To != nil && !e.EatenAt.Before(*opts.To) {
			continue
		}
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].EatenAt.Equal(out[j].EatenAt) {
			return out[i].EatenAt.After(out[j].EatenAt)
		}
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	if opts.Limit > 0 && len(out) > opts.Limit {
		out = out[:opts.Limit]
	}
	return out, nil
}
