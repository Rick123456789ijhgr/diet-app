package job

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/your-org/diet-app/api/internal/platform/requestid"
)

const (
	// DefaultMaxConcurrent 是背景同時執行任務的預設上限。
	DefaultMaxConcurrent = 4
	// DefaultTaskTimeout 是單一背景任務的預設逾時上限（須足以容納 3 次串列 VLM 呼叫）。
	DefaultTaskTimeout = 120 * time.Second
	// updateTimeout 是將最終狀態寫回資料庫的逾時上限。
	updateTimeout = 5 * time.Second
)

// Runner 是實際執行任務的函式，回傳要存入 jobs.result 的 JSON 資料。
type Runner func(ctx context.Context) (any, error)

// Option 調整 Service 的併發上限、逾時與日誌器。
type Option func(*Service)

// WithMaxConcurrent 設定同時執行中的最大任務數（小於 1 時改用預設值）。
func WithMaxConcurrent(n int) Option {
	return func(s *Service) {
		if n > 0 {
			s.maxConcurrent = n
		}
	}
}

// WithTaskTimeout 設定單一任務的執行期限（小於等於 0 時改用預設值）。
func WithTaskTimeout(d time.Duration) Option {
	return func(s *Service) {
		if d > 0 {
			s.taskTimeout = d
		}
	}
}

// WithLogger 設定結構化日誌器。
func WithLogger(l *slog.Logger) Option {
	return func(s *Service) {
		if l != nil {
			s.logger = l
		}
	}
}

// Service 管理長時間任務的建立、限流排程、逾時控制、優雅停機與狀態查詢。
type Service struct {
	store         Store
	now           func() time.Time
	logger        *slog.Logger
	maxConcurrent int
	taskTimeout   time.Duration

	sem chan struct{}

	mu       sync.Mutex
	stopping bool
	wg       sync.WaitGroup
}

// NewService 建立任務服務。
func NewService(store Store, opts ...Option) *Service {
	s := &Service{
		store:         store,
		now:           func() time.Time { return time.Now().UTC() },
		logger:        slog.Default(),
		maxConcurrent: DefaultMaxConcurrent,
		taskTimeout:   DefaultTaskTimeout,
	}
	for _, opt := range opts {
		opt(s)
	}
	s.sem = make(chan struct{}, s.maxConcurrent)
	return s
}

// GetForUser 查詢屬於指定使用者的單一任務；若任務不存在或不屬於該使用者，一律回傳 ErrNotFound。
func (s *Service) GetForUser(ctx context.Context, id, userID string) (Job, error) {
	if userID == "" {
		return Job{}, ErrNotFound
	}
	j, err := s.store.GetJob(ctx, id)
	if err != nil {
		return Job{}, err
	}
	if j.UserID != userID {
		return Job{}, ErrNotFound
	}
	return j, nil
}

// Submit 建立一筆屬於 userID 的 queued 任務並於受限併發的背景 goroutine 執行 runner。
// 當進行中任務數已達上限時回傳 ErrTooManyJobs，避免無界 goroutine 與記憶體耗盡。
func (s *Service) Submit(ctx context.Context, userID, kind string, runner Runner) (Job, error) {
	if userID == "" {
		return Job{}, fmt.Errorf("job: userID 不可為空")
	}
	if kind == "" {
		return Job{}, fmt.Errorf("job: kind 不可為空")
	}
	if runner == nil {
		return Job{}, fmt.Errorf("job: runner 不可為 nil")
	}

	s.mu.Lock()
	if s.stopping {
		s.mu.Unlock()
		return Job{}, ErrShuttingDown
	}
	select {
	case s.sem <- struct{}{}:
	default:
		s.mu.Unlock()
		return Job{}, ErrTooManyJobs
	}
	s.wg.Add(1)
	s.mu.Unlock()

	now := s.now()
	j := Job{
		ID:        uuid.NewString(),
		UserID:    userID,
		Kind:      kind,
		Status:    StatusQueued,
		RequestID: requestid.From(ctx),
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := s.store.CreateJob(ctx, j); err != nil {
		<-s.sem
		s.wg.Done()
		return Job{}, fmt.Errorf("job: 建立任務失敗: %w", err)
	}

	// 背景執行不沿用 HTTP 請求的 cancel，避免用戶端提早斷線中止任務，但附帶明確逾時與 request_id。
	bgCtx := context.Background()
	if j.RequestID != "" {
		bgCtx = requestid.With(bgCtx, j.RequestID)
	}
	go s.run(bgCtx, j, runner)
	return j, nil
}

// Shutdown 停止接受新任務並等待進行中的任務完成，或直到 ctx 逾時。
func (s *Service) Shutdown(ctx context.Context) error {
	s.mu.Lock()
	s.stopping = true
	s.mu.Unlock()

	done := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Service) run(baseCtx context.Context, j Job, runner Runner) {
	defer func() {
		<-s.sem
		s.wg.Done()
	}()

	runCtx, cancel := context.WithTimeout(baseCtx, s.taskTimeout)
	defer cancel()

	j.Status = StatusRunning
	j.UpdatedAt = s.now()
	s.persistUpdate(baseCtx, j)

	defer func() {
		if r := recover(); r != nil {
			j.Status = StatusFailed
			j.Error = "伺服器內部錯誤，請稍後再試"
			j.UpdatedAt = s.now()
			s.persistUpdate(baseCtx, j)
			s.logger.ErrorContext(baseCtx, "job panic",
				"job_id", j.ID, "kind", j.Kind, "request_id", j.RequestID, "panic", r)
		}
	}()

	out, err := runner(runCtx)
	j.UpdatedAt = s.now()
	if err != nil {
		j.Status = StatusFailed
		j.Error = publicMessage(err)
		s.persistUpdate(baseCtx, j)
		s.logger.WarnContext(baseCtx, "job failed",
			"job_id", j.ID, "kind", j.Kind, "request_id", j.RequestID, "err", err)
		return
	}
	raw, err := json.Marshal(out)
	if err != nil {
		j.Status = StatusFailed
		j.Error = "伺服器內部錯誤，請稍後再試"
		s.persistUpdate(baseCtx, j)
		s.logger.ErrorContext(baseCtx, "job marshal result failed",
			"job_id", j.ID, "kind", j.Kind, "request_id", j.RequestID, "err", err)
		return
	}
	j.Status = StatusSucceeded
	j.Result = raw
	s.persistUpdate(baseCtx, j)
}

func (s *Service) persistUpdate(baseCtx context.Context, j Job) {
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(baseCtx), updateTimeout)
	defer cancel()
	if err := s.store.UpdateJob(saveCtx, j); err != nil {
		s.logger.ErrorContext(baseCtx, "job update failed",
			"job_id", j.ID, "status", j.Status, "request_id", j.RequestID, "err", err)
	}
}

// publicMessage 只對外回傳 PublicError 或逾時等安全訊息，避免洩漏內部例外或 SQL 細節。
func publicMessage(err error) string {
	var pe *PublicError
	if errors.As(err, &pe) {
		return pe.Error()
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "辨識逾時，請稍後再試"
	}
	return "任務處理失敗，請稍後再試"
}
