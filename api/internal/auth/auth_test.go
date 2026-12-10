package auth_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/your-org/diet-app/api/internal/auth"
	"github.com/your-org/diet-app/api/internal/auth/authtest"
)

func TestPasswordHashRoundTrip(t *testing.T) {
	hash, err := auth.HashPassword("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hash, "$argon2id$v=19$m=65536,t=3,p=2$") {
		t.Errorf("hash = %q", hash)
	}
	if ok, err := auth.VerifyPassword("correct horse battery", hash); !ok || err != nil {
		t.Errorf("正確密碼：%v %v", ok, err)
	}
	if ok, _ := auth.VerifyPassword("wrong", hash); ok {
		t.Error("錯誤密碼不應通過")
	}
	if _, err := auth.VerifyPassword("x", "$bcrypt$..."); err == nil {
		t.Error("不支援的格式應回傳錯誤")
	}
	other, _ := auth.HashPassword("correct horse battery")
	if other == hash {
		t.Error("每次的鹽應不同")
	}
}

func TestLoginAuthenticateLogout(t *testing.T) {
	ctx := context.Background()
	store := authtest.NewMemStore()
	svc := auth.NewService(store)
	if _, err := svc.CreateUser(ctx, "amy", "Amy", "long-enough-pw"); err != nil {
		t.Fatal(err)
	}

	if _, _, err := svc.Login(ctx, "amy", "wrong-password"); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Errorf("錯誤密碼：%v", err)
	}
	if _, _, err := svc.Login(ctx, "nobody", "long-enough-pw"); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Errorf("不存在的帳號：%v", err)
	}

	user, token, err := svc.Login(ctx, " amy ", "long-enough-pw")
	if err != nil || user.Username != "amy" || token == "" {
		t.Fatalf("登入：%v %v %q", user, err, token)
	}
	if got, err := svc.Authenticate(ctx, token); err != nil || got.ID != user.ID {
		t.Errorf("Authenticate：%v %v", got, err)
	}
	if _, err := svc.Authenticate(ctx, token+"x"); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Errorf("錯誤 token：%v", err)
	}

	// 重設密碼後舊的工作階段失效
	if err := svc.SetPassword(ctx, "amy", "another-long-pw"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Authenticate(ctx, token); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Errorf("重設密碼後：%v", err)
	}

	_, token, _ = svc.Login(ctx, "amy", "another-long-pw")
	if err := svc.Logout(ctx, token); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Authenticate(ctx, token); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Errorf("登出後：%v", err)
	}

	store.Disable("amy")
	if _, _, err := svc.Login(ctx, "amy", "another-long-pw"); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Errorf("停用的帳號：%v", err)
	}
}

func TestCreateUserValidation(t *testing.T) {
	ctx := context.Background()
	svc := auth.NewService(authtest.NewMemStore())
	if _, err := svc.CreateUser(ctx, "Amy!", "Amy", "long-enough-pw"); !errors.Is(err, auth.ErrInvalidUsername) {
		t.Errorf("帳號格式：%v", err)
	}
	if _, err := svc.CreateUser(ctx, "amy", "Amy", "short"); err == nil {
		t.Error("密碼太短應失敗")
	}
	if _, err := svc.CreateUser(ctx, "amy", "  ", "long-enough-pw"); err == nil {
		t.Error("顯示名稱空白應失敗")
	}
	_, _ = svc.CreateUser(ctx, "amy", "Amy", "long-enough-pw")
	if _, err := svc.CreateUser(ctx, "amy", "Amy", "long-enough-pw"); !errors.Is(err, auth.ErrUserExists) {
		t.Errorf("重複帳號：%v", err)
	}
}

func TestLoginLocksAfterRepeatedFailures(t *testing.T) {
	ctx := context.Background()
	svc := auth.NewService(authtest.NewMemStore())
	_, _ = svc.CreateUser(ctx, "amy", "Amy", "long-enough-pw")
	for i := 0; i < 10; i++ {
		if _, _, err := svc.Login(ctx, "amy", "wrong-password"); !errors.Is(err, auth.ErrInvalidCredentials) {
			t.Fatalf("第 %d 次：%v", i+1, err)
		}
	}
	// 鎖定後，即使密碼正確也暫停登入
	if _, _, err := svc.Login(ctx, "amy", "long-enough-pw"); !errors.Is(err, auth.ErrTooManyAttempts) {
		t.Errorf("鎖定後：%v", err)
	}
	// 其他帳號不受影響（不存在的帳號也計數，但不會影響 amy 以外的人）
	if _, _, err := svc.Login(ctx, "bob", "whatever-pw"); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Errorf("其他帳號：%v", err)
	}
}

// countingStore 記錄 UserByUsername 被呼叫的次數（每次都接著做一次密碼雜湊比對），可注入錯誤。
type countingStore struct {
	*authtest.MemStore
	lookups atomic.Int32
	err     error
}

func (c *countingStore) UserByUsername(ctx context.Context, username string) (auth.User, string, error) {
	c.lookups.Add(1)
	if c.err != nil {
		return auth.User{}, "", c.err
	}
	return c.MemStore.UserByUsername(ctx, username)
}

func TestLoginConcurrentFailuresCannotExceedLimit(t *testing.T) {
	ctx := context.Background()
	store := &countingStore{MemStore: authtest.NewMemStore()}
	svc := auth.NewService(store)
	_, _ = svc.CreateUser(ctx, "amy", "Amy", "long-enough-pw")

	const n = 40
	var wg sync.WaitGroup
	var invalid, locked atomic.Int32
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, err := svc.Login(ctx, "amy", "wrong-password")
			switch {
			case errors.Is(err, auth.ErrInvalidCredentials):
				invalid.Add(1)
			case errors.Is(err, auth.ErrTooManyAttempts):
				locked.Add(1)
			default:
				t.Errorf("非預期的錯誤：%v", err)
			}
		}()
	}
	wg.Wait()
	// 同時送出的請求也只有前 10 個實際比對密碼，其餘直接被擋
	if got := store.lookups.Load(); got != 10 {
		t.Errorf("實際比對密碼 %d 次，上限 10", got)
	}
	if invalid.Load() != 10 || locked.Load() != n-10 {
		t.Errorf("帳號或密碼錯誤 %d 次、被鎖 %d 次", invalid.Load(), locked.Load())
	}
	if _, _, err := svc.Login(ctx, "amy", "long-enough-pw"); !errors.Is(err, auth.ErrTooManyAttempts) {
		t.Errorf("鎖定後：%v", err)
	}
}

func TestLoginRejectsMalformedUsernameWithoutLookup(t *testing.T) {
	ctx := context.Background()
	store := &countingStore{MemStore: authtest.NewMemStore()}
	svc := auth.NewService(store)
	for _, name := range []string{strings.Repeat("a", 900_000), strings.Repeat("a", 33), "ab", "Amy", "a b c", "amy/../x"} {
		if _, _, err := svc.Login(ctx, name, "whatever-pw"); !errors.Is(err, auth.ErrInvalidCredentials) {
			t.Errorf("帳號 %.20q：%v", name, err)
		}
	}
	if got := store.lookups.Load(); got != 0 {
		t.Errorf("格式不符的帳號查了資料庫 %d 次", got)
	}
	// 格式不符的嘗試不記入失敗紀錄：同名送再多次也不會被鎖（回應一律是帳號或密碼錯誤）
	for i := 0; i < 15; i++ {
		if _, _, err := svc.Login(ctx, "ab", "whatever-pw"); !errors.Is(err, auth.ErrInvalidCredentials) {
			t.Fatalf("第 %d 次：%v", i+1, err)
		}
	}
}

func TestLoginStoreErrorIsNotCountedAsFailure(t *testing.T) {
	ctx := context.Background()
	store := &countingStore{MemStore: authtest.NewMemStore(), err: errors.New("資料庫無法連線")}
	svc := auth.NewService(store)
	_, _ = svc.CreateUser(ctx, "amy", "Amy", "long-enough-pw")
	for i := 0; i < 15; i++ {
		if _, _, err := svc.Login(ctx, "amy", "long-enough-pw"); err == nil || errors.Is(err, auth.ErrTooManyAttempts) {
			t.Fatalf("第 %d 次：%v", i+1, err)
		}
	}
	store.err = nil
	if _, _, err := svc.Login(ctx, "amy", "long-enough-pw"); err != nil {
		t.Errorf("資料庫恢復後應可登入：%v", err)
	}
}
