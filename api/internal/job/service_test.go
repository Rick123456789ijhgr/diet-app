package job

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func quietLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

const (
	jobUserA = "11111111-1111-4111-8111-111111111111"
	jobUserB = "22222222-2222-4222-8222-222222222222"
)

func waitTerminal(t *testing.T, svc *Service, id, userID string) Job {
	t.Helper()
	for i := 0; i < 600; i++ {
		got, err := svc.GetForUser(context.Background(), id, userID)
		if err == nil && (got.Status == StatusSucceeded || got.Status == StatusFailed) {
			return got
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("等待任務 %s 結束逾時", id)
	return Job{}
}

func TestServiceSubmitSucceededFailedAndUserIsolation(t *testing.T) {
	store := NewMemoryStore()
	svc := NewService(store, WithLogger(quietLogger()))

	// 1. 成功案例＋跨使用者隔離
	j, err := svc.Submit(context.Background(), jobUserA, "food_recognition", func(context.Context) (any, error) {
		return map[string]string{"status": "ok"}, nil
	})
	if err != nil {
		t.Fatalf("Submit 失敗: %v", err)
	}
	got := waitTerminal(t, svc, j.ID, jobUserA)
	if got.Status != StatusSucceeded || len(got.Result) == 0 {
		t.Fatalf("預期 succeeded 且含 result，實際 %+v", got)
	}
	if _, err := svc.GetForUser(context.Background(), j.ID, jobUserB); !errors.Is(err, ErrNotFound) {
		t.Fatalf("其他使用者查詢應回 ErrNotFound，實際 %v", err)
	}

	// 2. PublicError 保留安全訊息；內部錯誤遮蔽原文
	jPub, err := svc.Submit(context.Background(), jobUserA, "food_recognition", func(context.Context) (any, error) {
		return nil, &PublicError{Code: "VLM_UNAVAILABLE", Message: "外部模型未啟用"}
	})
	if err != nil {
		t.Fatalf("Submit PublicError 失敗: %v", err)
	}
	gotPub := waitTerminal(t, svc, jPub.ID, jobUserA)
	if gotPub.Status != StatusFailed || gotPub.Error != "外部模型未啟用" {
		t.Fatalf("預期 PublicError 訊息，實際 %+v", gotPub)
	}

	jInt, err := svc.Submit(context.Background(), jobUserA, "food_recognition", func(context.Context) (any, error) {
		return nil, errors.New("pq: secret password leaked")
	})
	if err != nil {
		t.Fatalf("Submit internal error 失敗: %v", err)
	}
	gotInt := waitTerminal(t, svc, jInt.ID, jobUserA)
	if gotInt.Status != StatusFailed || strings.Contains(gotInt.Error, "password") {
		t.Fatalf("內部錯誤原文不可外洩至 jobs.error，實際 %q", gotInt.Error)
	}
}

func TestServicePanicRecoveryAndTimeout(t *testing.T) {
	svc := NewService(NewMemoryStore(), WithTaskTimeout(40*time.Millisecond), WithLogger(quietLogger()))

	// Panic 復原且不外洩 panic 原文
	jPanic, err := svc.Submit(context.Background(), jobUserA, "food_recognition", func(context.Context) (any, error) {
		panic("sensitive memory dump")
	})
	if err != nil {
		t.Fatalf("Submit panic 失敗: %v", err)
	}
	gotPanic := waitTerminal(t, svc, jPanic.ID, jobUserA)
	if gotPanic.Status != StatusFailed || strings.Contains(gotPanic.Error, "sensitive") {
		t.Fatalf("panic 原文不可外洩，實際 %+v", gotPanic)
	}

	// 任務逾時
	jSlow, err := svc.Submit(context.Background(), jobUserA, "food_recognition", func(ctx context.Context) (any, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	})
	if err != nil {
		t.Fatalf("Submit slow 失敗: %v", err)
	}
	gotSlow := waitTerminal(t, svc, jSlow.ID, jobUserA)
	if gotSlow.Status != StatusFailed || !strings.Contains(gotSlow.Error, "逾時") {
		t.Fatalf("逾時任務應標記 failed 並提示逾時，實際 %+v", gotSlow)
	}
}

func TestServiceConcurrencyLimitAndGracefulShutdown(t *testing.T) {
	svc := NewService(NewMemoryStore(), WithMaxConcurrent(1), WithLogger(quietLogger()))
	release := make(chan struct{})
	started := make(chan struct{})

	j1, err := svc.Submit(context.Background(), jobUserA, "food_recognition", func(context.Context) (any, error) {
		close(started)
		<-release
		return map[string]bool{"ok": true}, nil
	})
	if err != nil {
		t.Fatalf("Submit j1 失敗: %v", err)
	}
	<-started

	// 第二筆超過併發上限須立刻回 ErrTooManyJobs
	if _, err := svc.Submit(context.Background(), jobUserA, "food_recognition", func(context.Context) (any, error) {
		return nil, nil
	}); !errors.Is(err, ErrTooManyJobs) {
		t.Fatalf("預期 ErrTooManyJobs，實際 %v", err)
	}

	// Shutdown 等待進行中任務完成並拒絕新任務
	shutdownDone := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		shutdownDone <- svc.Shutdown(ctx)
	}()
	time.Sleep(15 * time.Millisecond)

	if _, err := svc.Submit(context.Background(), jobUserA, "food_recognition", func(context.Context) (any, error) {
		return nil, nil
	}); !errors.Is(err, ErrShuttingDown) {
		t.Fatalf("Shutdown 期間預期 ErrShuttingDown，實際 %v", err)
	}

	close(release)
	if err := <-shutdownDone; err != nil {
		t.Fatalf("Shutdown 失敗: %v", err)
	}
	got, err := svc.GetForUser(context.Background(), j1.ID, jobUserA)
	if err != nil || got.Status != StatusSucceeded {
		t.Fatalf("Shutdown 後 j1 應已完成，實際 %+v err=%v", got, err)
	}
}

func TestSubscribeForUserStreamsUntilTerminalAndIsolatesUsers(t *testing.T) {
	svc := NewService(NewMemoryStore())
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = svc.Shutdown(ctx)
	})

	release := make(chan struct{})
	j, err := svc.Submit(context.Background(), jobUserA, "food_recognition", func(context.Context) (any, error) {
		<-release
		return map[string]string{"ok": "yes"}, nil
	})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}

	// 非擁有者無法訂閱
	if _, _, _, err := svc.SubscribeForUser(context.Background(), j.ID, jobUserB); !errors.Is(err, ErrNotFound) {
		t.Fatalf("跨使用者訂閱預期 ErrNotFound，實際 %v", err)
	}

	initial, updates, unsub, err := svc.SubscribeForUser(context.Background(), j.ID, jobUserA)
	if err != nil {
		t.Fatalf("SubscribeForUser: %v", err)
	}
	defer unsub()
	if initial.ID != j.ID {
		t.Fatalf("initial.ID = %q, want %q", initial.ID, j.ID)
	}

	close(release)
	var final Job
	for u := range updates {
		final = u
	}
	if final.Status != StatusSucceeded {
		t.Fatalf("預期最終狀態 succeeded，實際 %+v", final)
	}

	// 已進入終態後再訂閱應直接回傳終態與已關閉的 channel
	doneInit, doneCh, doneUnsub, err := svc.SubscribeForUser(context.Background(), j.ID, jobUserA)
	if err != nil || doneInit.Status != StatusSucceeded {
		t.Fatalf("終態重訂閱異常: %+v err=%v", doneInit, err)
	}
	defer doneUnsub()
	if _, open := <-doneCh; open {
		t.Fatal("終態重訂閱的 channel 應已關閉")
	}
}

func TestShutdownClosesSubscribersAndCancelsInFlight(t *testing.T) {
	store := NewMemoryStore()
	svc := NewService(store, WithLogger(quietLogger()))

	started := make(chan struct{})
	cancelled := make(chan struct{})
	j, err := svc.Submit(context.Background(), "user-1", "food_recognition", func(ctx context.Context) (any, error) {
		close(started)
		<-ctx.Done()
		close(cancelled)
		return nil, ctx.Err()
	})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	<-started

	_, ch, unsub, err := svc.SubscribeForUser(context.Background(), j.ID, "user-1")
	if err != nil {
		t.Fatalf("SubscribeForUser: %v", err)
	}
	defer unsub()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if err := svc.Shutdown(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("預期 DeadlineExceeded，實際 %v", err)
	}

	// SSE 訂閱 channel 應立即關閉
	select {
	case _, open := <-ch:
		if open {
			t.Fatal("Shutdown 後訂閱 channel 應已關閉")
		}
	case <-time.After(time.Second):
		t.Fatal("等待訂閱 channel 關閉逾時")
	}

	// 進行中任務的 context 應被取消並寫回 failed（不留 running 孤兒）
	select {
	case <-cancelled:
	case <-time.After(time.Second):
		t.Fatal("進行中任務應在 Shutdown 逾時後被取消")
	}

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		got, err := svc.GetForUser(context.Background(), j.ID, "user-1")
		if err == nil && got.Status == StatusFailed {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	got, _ := svc.GetForUser(context.Background(), j.ID, "user-1")
	t.Fatalf("預期任務被標記為 failed，實際 %+v", got)
}
