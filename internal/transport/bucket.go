package transport

import (
	"context"
	"math"
	"sync"
	"time"
)

// bucket is a token bucket shared by one transport's requests. Waiters
// reserve a token up front, so they queue in order rather than stampeding.
type bucket struct {
	mu     sync.Mutex
	rate   float64 // tokens per second
	burst  float64
	tokens float64
	last   time.Time
	now    func() time.Time
	sleep  func(ctx context.Context, d time.Duration) error
}

// newBucket returns a full bucket refilling at rate tokens per second with a
// burst of max(1, ceil(rate)).
func newBucket(rate float64, now func() time.Time) *bucket {
	burst := math.Max(1, math.Ceil(rate))
	return &bucket{
		rate:   rate,
		burst:  burst,
		tokens: burst,
		last:   now(),
		now:    now,
		sleep:  sleepContext,
	}
}

// wait takes one token, sleeping until it is available. If ctx ends first it
// gives the token back and returns ctx's error.
func (b *bucket) wait(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	b.mu.Lock()
	now := b.now()
	b.tokens = math.Min(b.burst, b.tokens+now.Sub(b.last).Seconds()*b.rate)
	b.last = now
	b.tokens--
	var delay time.Duration
	if b.tokens < 0 {
		delay = time.Duration(-b.tokens / b.rate * float64(time.Second))
	}
	b.mu.Unlock()

	if delay <= 0 {
		return nil
	}
	if err := b.sleep(ctx, delay); err != nil {
		b.mu.Lock()
		b.tokens++
		b.mu.Unlock()
		return err
	}
	return nil
}

// sleepContext sleeps for d or until ctx ends, whichever is first.
func sleepContext(ctx context.Context, d time.Duration) error {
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
