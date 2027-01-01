// Package connlimit enforces per-source concurrent-connection and connection-rate limits.
package connlimit

import (
	"net"
	"net/netip"
	"sync"
	"time"
)

const (
	defaultMaxEntries = 10000
	RejectTimeout     = time.Second
	rateWindow        = time.Minute
	rejectWorkers     = 32
)

type entry struct {
	active int
	tokens float64
	last   time.Time
}

type Limiter struct {
	mu            sync.Mutex
	maxConcurrent int
	rate          float64
	maxEntries    int
	entries       map[string]*entry
	lastPrune     time.Time
	now           func() time.Time
}

func New(maxConcurrent, ratePerMinute int) *Limiter {
	return &Limiter{maxConcurrent: maxConcurrent, rate: float64(ratePerMinute), maxEntries: defaultMaxEntries,
		entries: make(map[string]*entry), now: time.Now}
}

// AddressKey normalizes a peer address: IPv4-mapped IPv6 becomes IPv4 and IPv6 aggregates per /64.
func AddressKey(addr net.Addr) (string, bool) {
	if addr == nil {
		return "", false
	}
	var ip netip.Addr
	if ap, err := netip.ParseAddrPort(addr.String()); err == nil {
		ip = ap.Addr()
	} else if parsed, err := netip.ParseAddr(addr.String()); err == nil {
		ip = parsed
	} else {
		return "", false
	}
	ip = ip.Unmap()
	if ip.Zone() != "" {
		ip = ip.WithZone("")
	}
	if ip.Is6() {
		return netip.PrefixFrom(ip, 64).Masked().String(), true
	}
	return ip.String(), true
}

// Acquire reserves a slot for addr and returns an idempotent release function.
func (l *Limiter) Acquire(addr net.Addr) (func(), bool) {
	key, ok := AddressKey(addr)
	if !ok || l == nil || (l.maxConcurrent == 0 && l.rate == 0) {
		return func() {}, true
	}
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	if now.Sub(l.lastPrune) >= rateWindow/10 {
		for k, e := range l.entries {
			if e.active == 0 && now.Sub(e.last) >= rateWindow {
				delete(l.entries, k)
			}
		}
		l.lastPrune = now
	}
	e := l.entries[key]
	if e == nil {
		if len(l.entries) >= l.maxEntries {
			return nil, false
		}
		e = &entry{tokens: l.rate, last: now}
		l.entries[key] = e
	} else if elapsed := now.Sub(e.last); elapsed > 0 {
		if l.rate > 0 {
			e.tokens = min(l.rate, e.tokens+elapsed.Minutes()*l.rate)
		}
		e.last = now
	}
	if (l.maxConcurrent > 0 && e.active >= l.maxConcurrent) || (l.rate > 0 && e.tokens < 1) {
		return nil, false
	}
	e.active++
	if l.rate > 0 {
		e.tokens--
	}
	var once sync.Once
	return func() { once.Do(func() { l.release(key) }) }, true
}

func (l *Limiter) release(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if e := l.entries[key]; e != nil && e.active > 0 {
		e.active--
		// Keep e.last at the last refill so elapsed time is credited on the next Acquire.
		if e.active == 0 && l.rate == 0 {
			delete(l.entries, key)
		}
	}
}

type trackedConn struct {
	net.Conn
	once    sync.Once
	release func()
}

func (c *trackedConn) Close() error {
	var err error
	c.once.Do(func() { c.release(); err = c.Conn.Close() })
	return err
}

// Listener enforces a Limiter at Accept time and rejects excess peers asynchronously.
type Listener struct {
	net.Listener
	limiter *Limiter
	reject  func(net.Conn)
	slots   chan struct{}
}

// NewListener wraps ln to enforce limiter at accept time. Excess connections are handed to
// reject asynchronously in a bounded worker pool: reject owns the connection and must close it.
// When reject is nil or the pool is saturated, the connection is closed directly.
func NewListener(ln net.Listener, limiter *Limiter, reject func(net.Conn)) *Listener {
	if limiter == nil {
		limiter = New(0, 0)
	}
	return &Listener{Listener: ln, limiter: limiter, reject: reject, slots: make(chan struct{}, rejectWorkers)}
}

func (l *Listener) Accept() (net.Conn, error) {
	for {
		conn, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		release, ok := l.limiter.Acquire(conn.RemoteAddr())
		if ok {
			return &trackedConn{Conn: conn, release: release}, nil
		}
		select {
		case l.slots <- struct{}{}:
			go func() {
				defer func() { <-l.slots }()
				if l.reject != nil {
					l.reject(conn)
				} else {
					_ = conn.Close()
				}
			}()
		default:
			_ = conn.Close()
		}
	}
}
