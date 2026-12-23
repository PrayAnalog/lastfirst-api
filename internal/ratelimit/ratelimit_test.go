package ratelimit

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
	_ "time/tzdata"
)

func TestIPLimiterBoundsDistinctIPs(t *testing.T) {
	l := NewIPLimiter(5, time.Minute)
	for i := range 20000 {
		if ok, _ := l.Allow("ip-" + strconv.Itoa(i)); !ok {
			t.Fatalf("first request from new IP %d was denied", i)
		}
	}
	l.mu.Lock()
	n := len(l.buckets)
	l.mu.Unlock()
	if n > 10000 {
		t.Fatalf("limiter holds %d buckets after 20000 distinct IPs, want at most 10000", n)
	}
}

func openBudget(t *testing.T, path string) *DailyBudget {
	t.Helper()
	b, err := NewDailyBudget(10, path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestDailyBudgetSurvivesRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "quota")
	first := openBudget(t, path)
	for _, cost := range []int{4, 3} {
		if ok, _, _ := first.Reserve(cost); !ok {
			t.Fatalf("Reserve(%d) refused on a fresh budget", cost)
		}
	}
	second := openBudget(t, path)
	if !first.resetAt.Equal(second.resetAt) {
		t.Skip("crossed midnight Pacific Time, when the daily budget resets")
	}
	if ok, _, _ := second.Reserve(4); ok {
		t.Error("after a restart with 7 of 10 units used, Reserve(4) was allowed")
	}
	if ok, _, _ := second.Reserve(3); !ok {
		t.Error("after a restart with 7 of 10 units used, Reserve(3) was refused")
	}
}

func TestDailyBudgetIgnoresUsageFromAnotherDay(t *testing.T) {
	path := filepath.Join(t.TempDir(), "quota")
	if err := os.WriteFile(path, []byte("2024-01-02 0000000010\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if ok, _, _ := openBudget(t, path).Reserve(10); !ok {
		t.Error("usage saved for a past day still counts today")
	}
}

func TestDailyBudgetRejectsUnreadableFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "quota")
	for _, data := range []string{"garbage", "2024-01-02 -5\n", "2024-01-02 0000", "2024-99-99 0000000001\n"} {
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := NewDailyBudget(10, path); err == nil {
			t.Errorf("file holding %q was accepted", data)
		}
	}
}

func TestDailyBudgetRefusesUnsavedUsage(t *testing.T) {
	b := openBudget(t, filepath.Join(t.TempDir(), "quota"))
	b.file.Close()
	if ok, _, err := b.Reserve(1); ok || err == nil {
		t.Errorf("Reserve with an unwritable quota file = %v, %v, want refused with an error", ok, err)
	}
}
