package main

import (
	"context"
	"testing"
	"time"
)

func TestRateLimiterWaitsForWindow(t *testing.T) {
	now := time.Unix(1000, 0)
	rl := NewRateLimiter(2, 10*time.Second)
	rl.now = func() time.Time { return now }
	var slept []time.Duration
	rl.sleep = func(ctx context.Context, d time.Duration) error {
		slept = append(slept, d)
		now = now.Add(d)
		return nil
	}
	for i := 0; i < 3; i++ {
		if err := rl.Wait(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if len(slept) != 1 || slept[0] != 10*time.Second {
		t.Errorf("slept = %v, want one 10s sleep", slept)
	}
}

func TestRateLimiterHonoursCancellation(t *testing.T) {
	rl := NewRateLimiter(1, time.Hour)
	if err := rl.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := rl.Wait(ctx); err == nil {
		t.Error("expected an error from a cancelled context")
	}
}
