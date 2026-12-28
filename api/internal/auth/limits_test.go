package auth

import (
	"fmt"
	"testing"
	"time"
)

// 失敗紀錄追蹤的帳號數有硬上限：滿了先清過期紀錄，仍滿時優先淘汰尚未鎖定的最舊紀錄，
// 確保記憶體有界、已鎖定帳號持續受鎖，且大量不存在帳號洗版不會全域鎖死正常新帳號。
func TestBeginAttemptCapsTrackedUsernames(t *testing.T) {
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	s := &Service{now: func() time.Time { return now }, failures: map[string][]time.Time{}}

	// 先讓一個帳號達鎖定門檻（maxFailures 次）
	for i := 0; i < maxFailures; i++ {
		if _, ok := s.beginAttempt("locked_user"); !ok {
			t.Fatalf("locked_user 第 %d 次被擋", i+1)
		}
	}
	// 用單次失敗的不存在帳號塞滿其餘名額
	now = now.Add(time.Second)
	for i := 0; i < maxTrackedUsernames-1; i++ {
		if _, ok := s.beginAttempt(fmt.Sprintf("user%d", i)); !ok {
			t.Fatalf("第 %d 個帳號被擋", i)
		}
	}
	// 新帳號不會被全域鎖死，同時追蹤總數不超過上限
	now = now.Add(time.Second)
	if _, ok := s.beginAttempt("newcomer"); !ok {
		t.Error("未鎖定的正常新帳號不應被不存在帳號洗版鎖死")
	}
	if len(s.failures) > maxTrackedUsernames {
		t.Errorf("追蹤 %d 個帳號，超過上限 %d", len(s.failures), maxTrackedUsernames)
	}
	// 已鎖定帳號仍維持鎖定狀態（不會被洗版擠掉）
	if _, ok := s.beginAttempt("locked_user"); ok {
		t.Error("已鎖定帳號在洗版後應維持鎖定")
	}

	// 紀錄全部過期後，新帳號可登入且過期紀錄會被清掉
	now = now.Add(lockWindow + time.Second)
	if _, ok := s.beginAttempt("after_expiry"); !ok {
		t.Error("過期紀錄清掉後，新帳號應可登入")
	}
	if len(s.failures) != 1 {
		t.Errorf("清理後仍追蹤 %d 個帳號，預期 1", len(s.failures))
	}
}

func TestCancelAttemptRemovesOnlyThatAttempt(t *testing.T) {
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	s := &Service{now: func() time.Time { return now }, failures: map[string][]time.Time{}}
	first, _ := s.beginAttempt("amy")
	now = now.Add(time.Second)
	second, _ := s.beginAttempt("amy")
	s.cancelAttempt("amy", second)
	if got := s.failures["amy"]; len(got) != 1 || !got[0].Equal(first) {
		t.Errorf("剩下 %v，want [%v]", got, first)
	}
	s.cancelAttempt("amy", first)
	if _, ok := s.failures["amy"]; ok {
		t.Error("撤回最後一次後應不再追蹤")
	}
}
