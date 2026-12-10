package auth

import (
	"fmt"
	"testing"
	"time"
)

// 失敗紀錄追蹤的帳號數有硬上限：滿了先清過期紀錄，仍滿就暫停新帳號登入，已追蹤的帳號照常計數。
func TestBeginAttemptCapsTrackedUsernames(t *testing.T) {
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	s := &Service{now: func() time.Time { return now }, failures: map[string][]time.Time{}}
	for i := 0; i < maxTrackedUsernames; i++ {
		if _, ok := s.beginAttempt(fmt.Sprintf("user%d", i)); !ok {
			t.Fatalf("第 %d 個帳號被擋", i)
		}
	}
	if _, ok := s.beginAttempt("newcomer"); ok {
		t.Error("追蹤的帳號數已滿時，新帳號應暫停登入")
	}
	if _, ok := s.beginAttempt("user0"); !ok {
		t.Error("已追蹤的帳號應照常計數")
	}
	if len(s.failures) != maxTrackedUsernames {
		t.Errorf("追蹤 %d 個帳號，上限 %d", len(s.failures), maxTrackedUsernames)
	}

	// 紀錄過期後清掉，新帳號又可以登入
	now = now.Add(lockWindow + time.Second)
	if _, ok := s.beginAttempt("newcomer"); !ok {
		t.Error("過期紀錄清掉後，新帳號應可登入")
	}
	if len(s.failures) != 1 {
		t.Errorf("清理後仍追蹤 %d 個帳號", len(s.failures))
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
