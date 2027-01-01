package imapsrv

import (
	"bufio"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"math/big"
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

func tlsTestConfig(t *testing.T) (*tls.Config, *tls.Config) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		DNSNames: []string{"mail.test"}, IsCA: true, BasicConstraintsValid: true,
		KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, pub, priv)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	server := &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: priv}}, MinVersion: tls.VersionTLS12}
	client := &tls.Config{RootCAs: pool, ServerName: "mail.test", MinVersion: tls.VersionTLS12}
	return server, client
}

func TestIMAPLimitListenerRejectsWithBYEAndPreservesTLSConn(t *testing.T) {
	serverCfg, clientCfg := tlsTestConfig(t)
	s := &Server{limiter: connlimit.New(1, 0), tlsCfg: serverCfg}
	pipe := func(port int) (net.Conn, net.Conn) {
		server, client := net.Pipe()
		return peerConn{Conn: server, addr: &net.TCPAddr{IP: net.ParseIP("203.0.113.7"), Port: port}}, client
	}
	server1, client1 := pipe(143)
	conn1, err := s.limitListener(&seqListener{conns: []net.Conn{server1}}, false).Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer client1.Close()
	server2, client2 := pipe(143)
	// The client has not read yet, so the BYE write blocks; Accept must still return.
	accepted := make(chan error, 1)
	go func() {
		_, err := s.limitListener(&seqListener{conns: []net.Conn{server2}}, false).Accept()
		accepted <- err
	}()
	select {
	case err := <-accepted:
		if err == nil {
			t.Fatal("expected accept to end after rejecting the only connection")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("IMAP rejection blocked Accept")
	}
	_ = client2.SetReadDeadline(time.Now().Add(2 * time.Second))
	line, err := bufio.NewReader(client2).ReadString('\n')
	if err != nil || !strings.HasPrefix(line, "* BYE") {
		t.Fatalf("IMAP rejection = %q err=%v", line, err)
	}
	_ = client2.Close()
	server3, client3 := pipe(993)
	if _, err := s.limitListener(&seqListener{conns: []net.Conn{server3}}, true).Accept(); err == nil {
		t.Fatal("expected accept to end after rejecting the only TLS connection")
	}
	tc := tls.Client(client3, clientCfg)
	_ = tc.SetDeadline(time.Now().Add(2 * time.Second))
	if err := tc.Handshake(); err != nil {
		t.Fatalf("TLS handshake with rejecting IMAPS listener: %v", err)
	}
	bye, err := bufio.NewReader(tc).ReadString('\n')
	if err != nil || !strings.HasPrefix(bye, "* BYE") {
		t.Fatalf("IMAPS rejection = %q err=%v", bye, err)
	}
	// Close the raw pipe so the server's close_notify write cannot block on net.Pipe.
	_ = client3.Close()
	_ = conn1.Close()
	server4, client4 := pipe(993)
	defer client4.Close()
	conn4, err := tls.NewListener(s.limitListener(&seqListener{conns: []net.Conn{server4}}, true), serverCfg).Accept()
	if err != nil {
		t.Fatalf("accept after release: %v", err)
	}
	if _, ok := conn4.(*tls.Conn); !ok {
		t.Fatalf("IMAPS connection type = %T, want *tls.Conn", conn4)
	}
	_ = client4.Close()
	_ = conn4.Close()
}
