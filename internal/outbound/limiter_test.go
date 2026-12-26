package outbound

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestDomainLimiterCapsConcurrentDeliveries(t *testing.T) {
	limiter := newDomainLimiter(2)
	releaseFirst, err := limiter.acquire(context.Background(), []string{"example.com"})
	if err != nil {
		t.Fatal(err)
	}
	releaseSecond, err := limiter.acquire(context.Background(), []string{"example.com"})
	if err != nil {
		t.Fatal(err)
	}
	defer releaseFirst()
	defer releaseSecond()

	waitCtx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	_, err = limiter.acquire(waitCtx, []string{"example.com"})
	cancel()
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("third same-domain acquire error = %v", err)
	}

	otherCtx, otherCancel := context.WithTimeout(context.Background(), time.Second)
	releaseOther, err := limiter.acquire(otherCtx, []string{"other.example"})
	otherCancel()
	if err != nil {
		t.Fatalf("independent domain should not be blocked: %v", err)
	}
	releaseOther()

	acquired := make(chan func(), 1)
	go func() {
		release, acquireErr := limiter.acquire(context.Background(), []string{"example.com"})
		if acquireErr != nil {
			close(acquired)
			return
		}
		acquired <- release
	}()
	releaseFirst()
	select {
	case release, ok := <-acquired:
		if !ok {
			t.Fatal("acquire failed after releasing a slot")
		}
		release()
	case <-time.After(time.Second):
		t.Fatal("same-domain acquire did not resume after release")
	}
	releaseSecond()

	limiter.mu.Lock()
	remaining := len(limiter.domains)
	limiter.mu.Unlock()
	if remaining != 0 {
		t.Fatalf("limiter retained %d idle domains", remaining)
	}
}
