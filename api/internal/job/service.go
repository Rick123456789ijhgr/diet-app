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

	mu        sync.Mutex
	stopping  bool
	baseCtx   context.Context
	cancelAll context.CancelFunc
	wg        sync.WaitGroup

	subMu sync.Mutex
	subs  map[string]map[chan Job]struct{}
}

// NewService 建立任務服務。
func NewService(store Store, opts ...Option) *Service {
	baseCtx, cancelAll := context.WithCancel(context.Background())
	s := &Service{
		store:         store,
		now:           func() time.Time { return time.Now().UTC() },
		logger:        slog.Default(),
		maxConcurrent: DefaultMaxConcurrent,
		taskTimeout:   DefaultTaskTimeout,
		baseCtx:       baseCtx,
		cancelAll:     cancelAll,
		subs:          make(map[string]map[chan Job]struct{}),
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

// SubscribeForUser 訂閱屬於指定使用者的任務狀態更新（供 SSE 串流使用）。
// 回傳目前最新狀態、後續更新 channel（終態時自動關閉）與取消訂閱函式。
// 若任務已處於終態，回傳已關閉的 channel，呼叫端只需送出 initial 後結束串流。
func (s *Service) SubscribeForUser(ctx context.Context, id, userID string) (Job, <-chan Job, func(), error) {
	initial, err := s.GetForUser(ctx, id, userID)
	if err != nil {
		return Job{}, nil, func() {}, err
	}
	ch := make(chan Job, 8)
	if initial.Status.IsTerminal() {
		close(ch)
		return initial, ch, func() {}, nil
	}

	s.subMu.Lock()
	if s.subs[id] == nil {
		s.subs[id] = make(map[chan Job]struct{})
	}
	s.subs[id][ch] = struct{}{}
	s.subMu.Unlock()

	var once sync.Once
	unsub := func() {
		once.Do(func() {
			s.subMu.Lock()
			if m, ok := s.subs[id]; ok {
				if _, exists := m[ch]; exists {
					delete(m, ch)
					close(ch)
				}
				if len(m) == 0 {
					delete(s.subs, id)
				}
			}
			s.subMu.Unlock()
		})
	}

	// 註冊完成後再重讀一次，消除「查詢與註冊之間剛進入終態」的競態窗口。
	latest, err := s.GetForUser(ctx, id, userID)
	if err != nil {
		unsub()
		return Job{}, nil, func() {}, err
	}
	if latest.Status.IsTerminal() {
		unsub()
		return latest, ch, func() {}, nil
	}
	return latest, ch, unsub, nil
}

func (s *Service) publish(j Job) {
	s.subMu.Lock()
	defer s.subMu.Unlock()
	m, ok := s.subs[j.ID]
	if !ok {
		return
	}
	for ch := range m {
		select {
		case ch <- j:
		default:
			// 慢速訂閱者掉棄最舊一筆並放入最新狀態，避免阻塞任務執行。
			select {
			case <-ch:
			default:
			}
			select {
			case ch <- j:
			default:
			}
		}
		if j.Status.IsTerminal() {
			delete(m, ch)
			close(ch)
		}
	}
	if j.Status.IsTerminal() || len(m) == 0 {
		delete(s.subs, j.ID)
	}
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

	// 背景執行不沿用 HTTP 請求的 cancel，避免用戶端提早斷線中止任務，
	// 但繼承 Service 的 baseCtx（停機逾時可主動取消）並附帶明確逾時與 request_id。
	bgCtx := s.baseCtx
	if j.RequestID != "" {
		bgCtx = requestid.With(bgCtx, j.RequestID)
	}
	go s.run(bgCtx, j, runner)
	return j, nil
}

// CloseSubscribers 立即關閉所有進行中的 SSE 訂閱 channel，
// 讓 HTTP 優雅停機時不被長連線阻塞（用戶端可於重連後以 GET /jobs/{id} 補齊狀態）。
func (s *Service) CloseSubscribers() {
	s.subMu.Lock()
	defer s.subMu.Unlock()
	for id, m := range s.subs {
		for ch := range m {
			close(ch)
		}
		delete(s.subs, id)
	}
}

// Shutdown 停止接受新任務、關閉 SSE 訂閱並等待進行中的任務完成；
// 若 ctx 逾時，會主動取消仍在執行的背景任務，避免資料庫殘留永久 running 狀態。
func (s *Service) Shutdown(ctx context.Context) error {
	s.mu.Lock()
	s.stopping = true
	s.mu.Unlock()

	s.CloseSubscribers()

	done := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		s.cancelAll()
		return nil
	case <-ctx.Done():
		s.cancelAll()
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
	s.publish(j)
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
