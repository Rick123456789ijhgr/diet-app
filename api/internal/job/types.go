package job

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

// Status 是長時間任務的狀態，與資料表 jobs.status 的 CHECK 條件一致。
type Status string

const (
	StatusQueued    Status = "queued"
	StatusRunning   Status = "running"
	StatusSucceeded Status = "succeeded"
	StatusFailed    Status = "failed"
)

// IsTerminal 回報任務是否已進入終態（succeeded 或 failed）。
func (s Status) IsTerminal() bool {
	return s == StatusSucceeded || s == StatusFailed
}

var (
	// ErrNotFound 表示找不到指定的任務 ID，或該任務不屬於目前使用者。
	ErrNotFound = errors.New("job: 找不到任務")
	// ErrTooManyJobs 表示進行中的背景任務已達上限。
	ErrTooManyJobs = errors.New("job: 進行中的任務過多，請稍後再試")
	// ErrShuttingDown 表示伺服器正在關閉，不再接受新任務。
	ErrShuttingDown = errors.New("job: 伺服器正在關閉")
)

// PublicError 包裝可以安全寫入 jobs.error 並回傳給用戶端的錯誤訊息；
// 非 PublicError 的內部錯誤與 panic 只會記進伺服器日誌，不對外暴露細節。
type PublicError struct {
	Code    string
	Message string
	Err     error
}

func (e *PublicError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	if e.Code != "" {
		return e.Code
	}
	return "任務執行失敗"
}

func (e *PublicError) Unwrap() error { return e.Err }

// Job 是一筆長時間任務（食物辨識、OCR 等）的狀態紀錄。
type Job struct {
	ID        string          `json:"id"`
	UserID    string          `json:"-"`
	Kind      string          `json:"kind"`
	Status    Status          `json:"status"`
	Result    json.RawMessage `json:"result,omitempty"`
	Error     string          `json:"error,omitempty"`
	RequestID string          `json:"-"`
	CreatedAt time.Time       `json:"created_at"`
	UpdatedAt time.Time       `json:"updated_at"`
}

// Store 是任務持久層介面；正式實作在 pgstore，單元測試用 MemoryStore。
type Store interface {
	CreateJob(ctx context.Context, j Job) error
	GetJob(ctx context.Context, id string) (Job, error)
	UpdateJob(ctx context.Context, j Job) error
}
