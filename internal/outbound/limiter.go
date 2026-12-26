package outbound

import (
	"context"
	"sync"
)

type domainSlot struct {
	tokens chan struct{}
	refs   int
}

type domainLimiter struct {
	limit   int
	mu      sync.Mutex
	domains map[string]*domainSlot
}

func newDomainLimiter(limit int) *domainLimiter {
	return &domainLimiter{limit: limit, domains: make(map[string]*domainSlot)}
}

func (l *domainLimiter) acquire(ctx context.Context, keys []string) (func(), error) {
	if l == nil || l.limit <= 0 {
		return func() {}, nil
	}
	acquired := make([]string, 0, len(keys))
	for _, key := range keys {
		slot := l.reserve(key)
		select {
		case slot.tokens <- struct{}{}:
			acquired = append(acquired, key)
		case <-ctx.Done():
			l.unreserve(key)
			l.release(acquired)
			return nil, ctx.Err()
		}
	}
	var once sync.Once
	return func() {
		once.Do(func() { l.release(acquired) })
	}, nil
}

func (l *domainLimiter) reserve(key string) *domainSlot {
	l.mu.Lock()
	defer l.mu.Unlock()
	slot := l.domains[key]
	if slot == nil {
		slot = &domainSlot{tokens: make(chan struct{}, l.limit)}
		l.domains[key] = slot
	}
	slot.refs++
	return slot
}

func (l *domainLimiter) unreserve(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	slot := l.domains[key]
	if slot == nil {
		return
	}
	slot.refs--
	if slot.refs == 0 {
		delete(l.domains, key)
	}
}

func (l *domainLimiter) release(keys []string) {
	for i := len(keys) - 1; i >= 0; i-- {
		key := keys[i]
		l.mu.Lock()
		slot := l.domains[key]
		if slot == nil {
			l.mu.Unlock()
			continue
		}
		l.mu.Unlock()
		<-slot.tokens
		l.mu.Lock()
		slot.refs--
		if slot.refs == 0 {
			delete(l.domains, key)
		}
		l.mu.Unlock()
	}
}
