// Package ratelimit protects the YouTube Data API quota shared by all users
// of this service: a per-IP burst limiter stops a single caller from
// hammering the API, and a daily budget stops the service as a whole from
// spending more quota units than it has for the day.
package ratelimit

import (
	"container/list"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const maxBuckets = 10000

// IPLimiter is a per-IP token bucket. Each IP starts with burst tokens and
// regains one every refill; a request is allowed only while tokens remain.
type IPLimiter struct {
	mu      sync.Mutex
	buckets map[string]*bucket
	order   list.List
	burst   int
	refill  time.Duration
}

type bucket struct {
	tokens   int
	lastSeen time.Time
	elem     *list.Element
}

func NewIPLimiter(burst int, refill time.Duration) *IPLimiter {
	l := &IPLimiter{buckets: make(map[string]*bucket), burst: burst, refill: refill}
	go l.cleanupLoop()
	return l
}

func (l *IPLimiter) Allow(ip string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := time.Now()
	b, ok := l.buckets[ip]
	if !ok {
		if len(l.buckets) >= maxBuckets {
			oldest := l.order.Front()
			delete(l.buckets, oldest.Value.(string))
			l.order.Remove(oldest)
		}
		l.buckets[ip] = &bucket{tokens: l.burst - 1, lastSeen: now, elem: l.order.PushBack(ip)}
		return true, 0
	}

	if refilled := int(now.Sub(b.lastSeen) / l.refill); refilled > 0 {
		b.tokens = min(b.tokens+refilled, l.burst)
		b.lastSeen = now
		l.order.MoveToBack(b.elem)
	}
	if b.tokens <= 0 {
		return false, b.lastSeen.Add(l.refill).Sub(now)
	}
	b.tokens--
	return true, 0
}

// cleanupLoop drops buckets that have been idle long enough to be full
// again, so memory doesn't grow with every distinct IP ever seen.
func (l *IPLimiter) cleanupLoop() {
	idleAfter := l.refill * time.Duration(l.burst)
	for range time.Tick(10 * time.Minute) {
		l.mu.Lock()
		now := time.Now()
		for ip, b := range l.buckets {
			if now.Sub(b.lastSeen) > idleAfter {
				delete(l.buckets, ip)
				l.order.Remove(b.elem)
			}
		}
		l.mu.Unlock()
	}
}

// DailyBudget caps total YouTube API units spent across all users in a
// calendar day, resetting at the same time YouTube's own quota does
// (midnight Pacific Time).
type DailyBudget struct {
	mu      sync.Mutex
	limit   int
	used    int
	resetAt time.Time
	pacific *time.Location
	path    string
}

// quotaLine is the date the budget resets and the units used until then.
const quotaLine = "%s %d\n"

// NewDailyBudget keeps the day's usage in the file at path, so a restart
// carries on from it; an empty path keeps usage in memory only.
func NewDailyBudget(limit int, path string) (*DailyBudget, error) {
	pacific, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		return nil, err
	}
	b := &DailyBudget{limit: limit, resetAt: nextPacificMidnight(time.Now(), pacific), pacific: pacific, path: path}
	if path == "" {
		return b, nil
	}
	if err := b.load(); err != nil {
		return nil, fmt.Errorf("quota file %s: %w", path, err)
	}
	return b, nil
}

func (b *DailyBudget) load() error {
	f, err := os.Open(b.path)
	if errors.Is(err, os.ErrNotExist) {
		return b.save()
	}
	if err != nil {
		return err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 64))
	if err != nil {
		return err
	}
	var reset string
	var used uint32
	if _, err := fmt.Sscanf(string(data), quotaLine, &reset, &used); err != nil {
		return err
	}
	if _, err := time.Parse(time.DateOnly, reset); err != nil {
		return err
	}
	if string(data) != fmt.Sprintf(quotaLine, reset, used) {
		return fmt.Errorf("malformed content %q", data)
	}
	if reset == b.resetAt.Format(time.DateOnly) {
		b.used = int(used)
	}
	return b.save()
}

// save replaces the file through a rename, so an interrupted save leaves the
// previous record whole.
func (b *DailyBudget) save() error {
	if b.path == "" {
		return nil
	}
	tmp := b.path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(f, quotaLine, b.resetAt.Format(time.DateOnly), b.used)
	if err := errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	if err := os.Rename(tmp, b.path); err != nil {
		return err
	}
	dir, err := os.Open(filepath.Dir(b.path))
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}

// Reserve commits cost units against today's budget and reports whether
// there was room for them. Units it cannot save are refused with an error,
// since a restart would grant them again.
func (b *DailyBudget) Reserve(cost int) (bool, time.Duration, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	now := time.Now()
	if !now.Before(b.resetAt) {
		b.used = 0
		b.resetAt = nextPacificMidnight(now, b.pacific)
	}
	if b.used+cost > b.limit {
		return false, b.resetAt.Sub(now), nil
	}
	b.used += cost
	if err := b.save(); err != nil {
		b.used -= cost
		return false, 0, fmt.Errorf("save quota usage: %w", err)
	}
	return true, 0, nil
}

func nextPacificMidnight(t time.Time, loc *time.Location) time.Time {
	pt := t.In(loc)
	return time.Date(pt.Year(), pt.Month(), pt.Day()+1, 0, 0, 0, 0, loc)
}
