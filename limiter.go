package main

import (
	"context"
	"sync"
	"time"
)

// RateLimiter is a sliding-window limiter: at most max calls to Wait may
// succeed in any window-long period. The MCSR Ranked API allows 500
// requests per 10 minutes; we default to a slightly smaller budget.
type RateLimiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	stamps []time.Time

	now   func() time.Time                       // replaceable for tests
	sleep func(context.Context, time.Duration) error // replaceable for tests
}

// NewRateLimiter returns a limiter allowing max calls per window.
func NewRateLimiter(max int, window time.Duration) *RateLimiter {
	return &RateLimiter{max: max, window: window, now: time.Now, sleep: sleepCtx}
}

// Wait blocks until a request may be sent, or ctx is cancelled.
func (r *RateLimiter) Wait(ctx context.Context) error {
	for {
		r.mu.Lock()
		now := r.now()
		cutoff := now.Add(-r.window)
		i := 0
		for i < len(r.stamps) && !r.stamps[i].After(cutoff) {
			i++
		}
		r.stamps = r.stamps[i:]
		if len(r.stamps) < r.max {
			r.stamps = append(r.stamps, now)
			r.mu.Unlock()
			return nil
		}
		wait := r.stamps[0].Add(r.window).Sub(now)
		r.mu.Unlock()
		if err := r.sleep(ctx, wait); err != nil {
			return err
		}
	}
}

// sleepCtx sleeps for d or until ctx is cancelled.
func sleepCtx(ctx context.Context, d time.Duration) error {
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
