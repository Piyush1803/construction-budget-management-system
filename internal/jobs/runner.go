// Package jobs runs the background work: alert evaluation after changes, an
// hourly sweep of every project and the 08:00 IST email digest (report §4.4).
//
// It is an in-process loop rather than a job queue such as River: one
// instance of the app runs, every job is idempotent, and anything missed
// while the app was down is caught by the next sweep or digest.
package jobs

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
)

// IST is India Standard Time; the digest goes out at 08:00 IST.
var IST = time.FixedZone("IST", 5*3600+1800)

// Work is what the runner calls. Each function must be safe to repeat.
type Work struct {
	Evaluate func(ctx context.Context, projectID uuid.UUID) error
	Sweep    func(ctx context.Context) error
	Digest   func(ctx context.Context, now time.Time) error
}

// Runner coalesces evaluation requests and runs the timed jobs.
type Runner struct {
	work     Work
	queue    chan uuid.UUID
	debounce time.Duration
	sweep    time.Duration
}

// New returns a runner. Debounce is how long it waits after a change for
// more changes to the same project before evaluating.
func New(w Work, debounce, sweep time.Duration) *Runner {
	return &Runner{work: w, queue: make(chan uuid.UUID, 256), debounce: debounce, sweep: sweep}
}

// Enqueue asks for a project to be evaluated soon. It never blocks: if the
// queue is full, the hourly sweep will pick the project up.
func (r *Runner) Enqueue(projectID uuid.UUID) {
	select {
	case r.queue <- projectID:
	default:
		slog.Warn("alert queue full; the sweep will evaluate the project", "project", projectID)
	}
}

// Run loops until ctx is cancelled.
func (r *Runner) Run(ctx context.Context) {
	pending := map[uuid.UUID]bool{}
	flush := time.NewTimer(time.Hour)
	flush.Stop()
	sweep := time.NewTicker(r.sweep)
	defer sweep.Stop()
	digest := time.NewTimer(time.Until(NextDigest(time.Now())))
	defer digest.Stop()

	run := func(name string, f func() error) {
		if err := f(); err != nil && ctx.Err() == nil {
			slog.Error("job failed", "job", name, "err", err)
		}
	}
	for {
		select {
		case <-ctx.Done():
			return
		case id := <-r.queue:
			if len(pending) == 0 {
				flush.Reset(r.debounce)
			}
			pending[id] = true
		case <-flush.C:
			for id := range pending {
				run("evaluate", func() error { return r.work.Evaluate(ctx, id) })
				delete(pending, id)
			}
		case <-sweep.C:
			run("sweep", func() error { return r.work.Sweep(ctx) })
		case now := <-digest.C:
			run("digest", func() error { return r.work.Digest(ctx, now) })
			digest.Reset(time.Until(NextDigest(time.Now())))
		}
	}
}

// NextDigest is the next 08:00 IST strictly after now.
func NextDigest(now time.Time) time.Time {
	t := now.In(IST)
	next := time.Date(t.Year(), t.Month(), t.Day(), 8, 0, 0, 0, IST)
	if !next.After(t) {
		next = next.AddDate(0, 0, 1)
	}
	return next
}
