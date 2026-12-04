package transport

import (
	"context"
	"math"
	"sync"
	"time"
)

// bucket is a token bucket shared by one transport's requests. Waiters
// reserve a token up front, so they queue in order rather than stampeding.
//
// It holds at most one token, so requests are spaced at least 1/rate apart
// and no one-second window sees more than rate of them, even at start or
// after an idle spell. A larger burst would let through burst+rate requests
// in a second: about 19 at the default 10 per second, over Resend's limit.
type bucket struct {
	mu     sync.Mutex
	rate   float64 // tokens per second
	burst  float64
	tokens float64
	last   time.Time
	now    func() time.Time
	sleep  func(ctx context.Context, d time.Duration) error
}

// newBucket returns a bucket holding one token, refilling at rate tokens per
// second up to one.
func newBucket(rate float64, now func() time.Time) *bucket {
	return &bucket{
		rate:   rate,
		burst:  1,
		tokens: 1,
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
