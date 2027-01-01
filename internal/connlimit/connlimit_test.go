package connlimit

import (
	"net"
	"sync"
	"testing"
	"time"
)

type testAddr string

func (a testAddr) Network() string { return "tcp" }
func (a testAddr) String() string  { return string(a) }

func mustAcquire(t *testing.T, l *Limiter, addr net.Addr) func() {
	t.Helper()
	release, ok := l.Acquire(addr)
	if !ok {
		t.Fatal("acquire denied")
	}
	return release
}

func mustDeny(t *testing.T, l *Limiter, addr net.Addr) {
	t.Helper()
	if release, ok := l.Acquire(addr); ok {
		release()
		t.Fatal("acquire was not denied")
	}
}

func TestAddressKeyNormalizesIPv4MappedAndIPv6Prefix(t *testing.T) {
	for addr, want := range map[string]string{
		"203.0.113.7:1234":           "203.0.113.7",
		"[::ffff:203.0.113.7]:1234":  "203.0.113.7",
		"[2001:db8:1:2::1]:143":      "2001:db8:1:2::/64",
		"[2001:db8:1:2:ffff::9]:993": "2001:db8:1:2::/64",
		"[2001:db8:1:3::1]:25":       "2001:db8:1:3::/64",
	} {
		if got, ok := AddressKey(testAddr(addr)); !ok || got != want {
			t.Fatalf("AddressKey(%s) = %q, %v; want %q", addr, got, ok, want)
		}
	}
	if _, ok := AddressKey(nil); ok {
		t.Fatal("nil address must not be keyed")
	}
}

func TestConcurrentReleaseOnceDisabledAndRateWindow(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	l := New(2, 5)
	l.now = func() time.Time { return now }
	a, b := testAddr("203.0.113.7:1"), testAddr("203.0.113.8:1")
	r1 := mustAcquire(t, l, a)
	r2 := mustAcquire(t, l, a)
	mustDeny(t, l, a)
	r1()
	r1()
	r3 := mustAcquire(t, l, a)
	mustDeny(t, l, a)
	r2()
	r3()
	for i := 0; i < 5; i++ {
		mustAcquire(t, l, b)()
	}
	mustDeny(t, l, b)
	now = now.Add(time.Minute)
	mustAcquire(t, l, b)()
	off := New(0, 0)
	for i := 0; i < 20; i++ {
		mustAcquire(t, off, a)()
	}
}

func TestReleaseCreditsElapsedTimeForHeldConnection(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	l := New(0, 1)
	l.now = func() time.Time { return now }
	a := testAddr("203.0.113.7:1")
	release := mustAcquire(t, l, a)
	now = now.Add(2 * time.Minute)
	l.lastPrune = now
	release()
	mustAcquire(t, l, a)()
}

func TestPruneAndHardCapKeepActiveEntries(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	l := New(2, 2)
	l.maxEntries = 2
	l.now = func() time.Time { return now }
	a, b, c := testAddr("203.0.113.1:1"), testAddr("203.0.113.2:1"), testAddr("203.0.113.3:1")
	ra := mustAcquire(t, l, a)
	rb1 := mustAcquire(t, l, b)
	rb2 := mustAcquire(t, l, b)
	mustDeny(t, l, c)
	ra()
	mustDeny(t, l, c)
	now = now.Add(time.Minute + time.Second)
	rc := mustAcquire(t, l, c)
	defer rc()
	if e := l.entries["203.0.113.2"]; e == nil || e.active != 2 {
		t.Fatalf("active entry changed: %+v", e)
	}
	rb1()
	rb2()
}

func TestConcurrentAcquireReleaseIsSafe(t *testing.T) {
	l := New(8, 0)
	var wg sync.WaitGroup
	for g := 0; g < 16; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 100; i++ {
				if r, ok := l.Acquire(testAddr("203.0.113.7:1")); ok {
					r()
					r()
				}
			}
		}()
	}
	wg.Wait()
	if len(l.entries) != 0 {
		t.Fatalf("entries leaked: %d", len(l.entries))
	}
}
