package ratelimit

import (
	"io"
	"os"
	"path/filepath"
	"runtime"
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
	if err := os.WriteFile(path, []byte("2024-01-02 10\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if ok, _, _ := openBudget(t, path).Reserve(10); !ok {
		t.Error("usage saved for a past day still counts today")
	}
}

func TestDailyBudgetRejectsUnreadableFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "quota")
	for _, data := range []string{"", "garbage", "2024-01-02 -5\n", "2024-01-02 10", "2024-99-99 1\n"} {
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := NewDailyBudget(10, path); err == nil {
			t.Errorf("file holding %q was accepted", data)
		}
	}
}

func TestDailyBudgetRefusesUnsavedUsage(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	b := openBudget(t, filepath.Join(dir, "quota"))
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if ok, _, err := b.Reserve(1); ok || err == nil {
		t.Errorf("Reserve with an unwritable quota file = %v, %v, want refused with an error", ok, err)
	}
}

func TestDailyBudgetReplacesFileWithoutTouchingOldRecord(t *testing.T) {
	path := filepath.Join(t.TempDir(), "quota")
	b := openBudget(t, path)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	old, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	if ok, _, err := b.Reserve(1); !ok || err != nil {
		t.Fatalf("Reserve(1) = %v, %v", ok, err)
	}
	after, err := io.ReadAll(old)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Errorf("saving rewrote the previous record in place: %q became %q", before, after)
	}
}

func TestDailyBudgetRejectsOversizedFileWithoutReadingItAll(t *testing.T) {
	path := filepath.Join(t.TempDir(), "quota")
	if err := os.WriteFile(path, []byte("2024-01-02 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path, 64<<20); err != nil {
		t.Fatal(err)
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	_, err := NewDailyBudget(10, path)
	runtime.ReadMemStats(&after)
	if err == nil {
		t.Error("oversized file was accepted")
	}
	if n := after.TotalAlloc - before.TotalAlloc; n > 8<<20 {
		t.Errorf("reading a 64 MiB file allocated %d bytes", n)
	}
}
