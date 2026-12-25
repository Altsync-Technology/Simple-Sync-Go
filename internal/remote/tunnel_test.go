package remote

import (
	"io"
	"net"
	"testing"
	"time"
)

func TestParseTunnel(t *testing.T) {
	for spec, want := range map[string]Tunnel{
		"3306":          {"127.0.0.1:3306", "127.0.0.1:3306"},
		"13306:3306":    {"127.0.0.1:13306", "127.0.0.1:3306"},
		"13306:db:3306": {"127.0.0.1:13306", "db:3306"},
		"3000:[::1]:80": {"127.0.0.1:3000", "[::1]:80"},
	} {
		if got, err := ParseTunnel(spec); err != nil || got != want {
			t.Errorf("%s: got %+v, %v", spec, got, err)
		}
	}
	for _, spec := range []string{"0", "65536", "invalid", "80::3306", "80:0", "80:db:bad"} {
		if _, err := ParseTunnel(spec); err == nil {
			t.Errorf("accepted %q", spec)
		}
	}
}

func TestTunnelHalfClose(t *testing.T) {
	listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	newPair := func() (*net.TCPConn, *net.TCPConn) {
		t.Helper()
		src, err := net.DialTCP("tcp4", nil, listener.Addr().(*net.TCPAddr))
		if err != nil {
			t.Fatal(err)
		}
		dst, err := listener.AcceptTCP()
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range []*net.TCPConn{src, dst} {
			t.Cleanup(func() { c.Close() })
			if err := c.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
				t.Fatal(err)
			}
		}
		return src, dst
	}
	client, left := newPair()
	server, right := newPair()
	done := make(chan error, 1)
	go func() { done <- forwardTCP(left, right) }()
	sendFn := func(src, dst *net.TCPConn, want string) {
		t.Helper()
		if _, err := io.WriteString(src, want); err != nil {
			t.Fatal(err)
		}
		if err := src.CloseWrite(); err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(dst)
		if err != nil || string(got) != want {
			t.Fatalf("got %q: %v", got, err)
		}
	}
	sendFn(client, server, "request")
	sendFn(server, client, "response")
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
