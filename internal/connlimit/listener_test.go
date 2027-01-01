package connlimit

import (
	"io"
	"net"
	"sync/atomic"
	"testing"
	"time"
)

// stubConn is an in-memory connection with a fixed peer address and no I/O.
type stubConn struct {
	remote net.Addr
	closed atomic.Bool
}

func newStubConn(addr string) *stubConn { return &stubConn{remote: testAddr(addr)} }

func (c *stubConn) Read([]byte) (int, error)         { return 0, io.EOF }
func (c *stubConn) Write(p []byte) (int, error)      { return len(p), nil }
func (c *stubConn) Close() error                     { c.closed.Store(true); return nil }
func (c *stubConn) LocalAddr() net.Addr              { return c.remote }
func (c *stubConn) RemoteAddr() net.Addr             { return c.remote }
func (c *stubConn) SetDeadline(time.Time) error      { return nil }
func (c *stubConn) SetReadDeadline(time.Time) error  { return nil }
func (c *stubConn) SetWriteDeadline(time.Time) error { return nil }

// stubListener hands out pre-created connections in accept order.
type stubListener struct{ conns chan net.Conn }

func newStubListener() *stubListener    { return &stubListener{conns: make(chan net.Conn, 64)} }
func (l *stubListener) push(c net.Conn) { l.conns <- c }
func (l *stubListener) close()          { close(l.conns) }
func (l *stubListener) Close() error    { return nil }
func (l *stubListener) Addr() net.Addr  { return testAddr("stub:0") }
func (l *stubListener) Accept() (net.Conn, error) {
	c, ok := <-l.conns
	if !ok {
		return nil, io.EOF
	}
	return c, nil
}

func TestListenerRejectsExcessConnection(t *testing.T) {
	stub := newStubListener()
	excess := newStubConn("203.0.113.7:1")
	stub.push(newStubConn("203.0.113.7:1"))
	stub.push(excess)
	rejected := make(chan net.Conn, 4)
	ln := NewListener(stub, New(1, 0), func(c net.Conn) { rejected <- c })
	accepted, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	second := make(chan net.Conn, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			t.Errorf("second accept: %v", err)
			return
		}
		second <- c
	}()
	select {
	case got := <-rejected:
		if got != excess {
			t.Fatal("wrong connection rejected")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("excess connection was not rejected")
	}
	stub.push(newStubConn("203.0.113.8:1"))
	select {
	case c := <-second:
		if c.RemoteAddr().String() != "203.0.113.8:1" {
			t.Fatalf("accepted %s", c.RemoteAddr())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("accept loop blocked by rejection")
	}
	_ = accepted.Close()
}

func TestListenerAllowsAllWhenLimiterDisabled(t *testing.T) {
	stub := newStubListener()
	stub.push(newStubConn("203.0.113.7:1"))
	stub.push(newStubConn("203.0.113.7:1"))
	ln := NewListener(stub, nil, func(net.Conn) { t.Error("disabled limiter rejected a connection") })
	for i := 0; i < 2; i++ {
		if _, err := ln.Accept(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestListenerClosesDirectlyWhenRejectionPoolSaturated(t *testing.T) {
	stub := newStubListener()
	blocked := make(chan struct{})
	defer close(blocked)
	started := make(chan struct{}, rejectWorkers)
	ln := NewListener(stub, New(0, 1), func(net.Conn) {
		started <- struct{}{}
		<-blocked
	})
	stub.push(newStubConn("203.0.113.7:1"))
	for i := 0; i < rejectWorkers; i++ {
		stub.push(newStubConn("203.0.113.7:1"))
	}
	overflow := newStubConn("203.0.113.7:1")
	stub.push(overflow)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			if _, err := ln.Accept(); err != nil {
				return
			}
		}
	}()
	stub.close()
	<-done
	for i := 0; i < rejectWorkers; i++ {
		select {
		case <-started:
		case <-time.After(5 * time.Second):
			t.Fatal("rejection pool did not reach capacity")
		}
	}
	if !overflow.closed.Load() {
		t.Fatal("connection was not closed when the rejection pool was saturated")
	}
}
