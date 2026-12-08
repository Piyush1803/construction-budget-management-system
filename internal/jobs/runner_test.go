package jobs

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestNextDigest(t *testing.T) {
	for _, tc := range []struct{ now, want string }{
		{"2026-12-08T07:59:00+05:30", "2026-12-08T08:00:00+05:30"},
		{"2026-12-08T08:00:00+05:30", "2026-12-09T08:00:00+05:30"},
		{"2026-12-08T23:30:00+05:30", "2026-12-09T08:00:00+05:30"},
		{"2026-12-31T20:00:00Z", "2027-01-01T08:00:00+05:30"}, // 01:30 IST on 1 Jan
	} {
		now, _ := time.Parse(time.RFC3339, tc.now)
		want, _ := time.Parse(time.RFC3339, tc.want)
		if got := NextDigest(now); !got.Equal(want) {
			t.Errorf("NextDigest(%s) = %s, want %s", tc.now, got, want)
		}
	}
}

func TestRunnerCoalescesChanges(t *testing.T) {
	var mu sync.Mutex
	runs := map[uuid.UUID]int{}
	done := make(chan struct{}, 10)
	r := New(Work{
		Evaluate: func(_ context.Context, id uuid.UUID) error {
			mu.Lock()
			runs[id]++
			mu.Unlock()
			done <- struct{}{}
			return nil
		},
		Sweep:  func(context.Context) error { return nil },
		Digest: func(context.Context, time.Time) error { return nil },
	}, 20*time.Millisecond, time.Hour)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go r.Run(ctx)

	a, b := uuid.New(), uuid.New()
	for range 5 {
		r.Enqueue(a)
	}
	r.Enqueue(b)
	for range 2 {
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("evaluation did not run")
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if runs[a] != 1 || runs[b] != 1 {
		t.Errorf("runs = %v, want each project evaluated once", runs)
	}
}
