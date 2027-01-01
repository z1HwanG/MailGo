package smtpsrv

import (
	"bufio"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/z1HwanG/MailGo/internal/connlimit"
)

type seqListener struct{ conns []net.Conn }

func (l *seqListener) Accept() (net.Conn, error) {
	if len(l.conns) == 0 {
		return nil, net.ErrClosed
	}
	c := l.conns[0]
	l.conns = l.conns[1:]
	return c, nil
}

func (l *seqListener) Close() error   { return nil }
func (l *seqListener) Addr() net.Addr { return &net.TCPAddr{} }

type peerConn struct {
	net.Conn
	addr net.Addr
}

func (c peerConn) RemoteAddr() net.Addr { return c.addr }

func TestSMTPLimitListenerRejectsWith421AndReleases(t *testing.T) {
	s := &Server{limiter: connlimit.New(1, 0)}
	pipe := func(port int) (net.Conn, net.Conn) {
		server, client := net.Pipe()
		return peerConn{Conn: server, addr: &net.TCPAddr{IP: net.ParseIP("203.0.113.7"), Port: port}}, client
	}
	server1, client1 := pipe(25)
	conn1, err := s.limitListener(&seqListener{conns: []net.Conn{server1}}).Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer client1.Close()
	server2, client2 := pipe(587)
	// The client has not read yet, so the 421 write blocks; Accept must still return.
	accepted := make(chan error, 1)
	go func() {
		_, err := s.limitListener(&seqListener{conns: []net.Conn{server2}}).Accept()
		accepted <- err
	}()
	select {
	case err := <-accepted:
		if err == nil {
			t.Fatal("expected accept to end after rejecting the only connection")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("SMTP rejection blocked Accept")
	}
	_ = client2.SetReadDeadline(time.Now().Add(2 * time.Second))
	line, err := bufio.NewReader(client2).ReadString('\n')
	if err != nil || !strings.HasPrefix(line, "421 ") {
		t.Fatalf("SMTP rejection = %q err=%v", line, err)
	}
	_ = client2.Close()
	_ = conn1.Close()
	_ = conn1.Close()
	server3, client3 := pipe(587)
	defer client3.Close()
	conn3, err := s.limitListener(&seqListener{conns: []net.Conn{server3}}).Accept()
	if err != nil {
		t.Fatalf("accept after release: %v", err)
	}
	_ = conn3.Close()
}
