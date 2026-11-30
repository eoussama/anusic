// Package pace waits politely between requests to rate-limited services.
package pace

import (
	"context"
	"time"
)

// Sleep waits for d, or until ctx is done. When d is not positive it returns
// right away, with ctx.Err(), so a canceled context always stops the caller.
func Sleep(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}

	t := time.NewTimer(d)
	defer t.Stop()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// Pacer spaces calls at least Interval apart, measured from the start of one
// call to the start of the next. A zero or negative interval disables pacing.
// It is not safe for concurrent use.
type Pacer struct {
	Interval time.Duration
	last     time.Time
}

// Wait blocks until Interval has passed since the previous call, or until ctx
// is done. The first call never waits.
func (p *Pacer) Wait(ctx context.Context) error {
	if !p.last.IsZero() {
		if err := Sleep(ctx, p.Interval-time.Since(p.last)); err != nil {
			return err
		}
	}
	p.last = time.Now()
	return nil
}
