package api

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestTailnetPicksCGNAT32(t *testing.T) {
	ifs := []net.Interface{{Name: "lo"}, {Name: "eth0"}, {Name: "ts0"}}
	addrs := map[string][]net.Addr{
		"lo":   {&net.IPNet{IP: net.ParseIP("127.0.0.1"), Mask: net.CIDRMask(8, 32)}},
		"eth0": {&net.IPNet{IP: net.ParseIP("192.168.1.5"), Mask: net.CIDRMask(24, 32)}, &net.IPNet{IP: net.ParseIP("100.63.255.1"), Mask: net.CIDRMask(32, 32)}, &net.IPNet{IP: net.ParseIP("100.128.0.1"), Mask: net.CIDRMask(32, 32)}},
		"ts0":  {&net.IPNet{IP: net.ParseIP("100.100.0.9"), Mask: net.CIDRMask(10, 32)}, &net.IPNet{IP: net.ParseIP("100.101.2.3"), Mask: net.CIDRMask(32, 32)}, &net.IPNet{IP: net.ParseIP("fd7a:115c:a1e0::1"), Mask: net.CIDRMask(128, 128)}},
	}
	got, err := TailnetAddr(
		func() ([]net.Interface, error) { return ifs, nil },
		func(i net.Interface) ([]net.Addr, error) { return addrs[i.Name], nil })
	if err != nil || got != netip.MustParseAddr("100.101.2.3") {
		t.Fatalf("got %v %v", got, err)
	}
	// no /32: falls back to a CGNAT address with a wider mask
	delete(addrs, "ts0")
	addrs["ts0"] = []net.Addr{&net.IPNet{IP: net.ParseIP("100.100.0.9"), Mask: net.CIDRMask(10, 32)}}
	got, err = TailnetAddr(
		func() ([]net.Interface, error) { return ifs, nil },
		func(i net.Interface) ([]net.Addr, error) { return addrs[i.Name], nil })
	if err != nil || got != netip.MustParseAddr("100.100.0.9") {
		t.Fatalf("fallback got %v %v", got, err)
	}
	// none
	delete(addrs, "ts0")
	if _, err = TailnetAddr(
		func() ([]net.Interface, error) { return ifs, nil },
		func(i net.Interface) ([]net.Addr, error) { return addrs[i.Name], nil }); err == nil {
		t.Fatal("want error with no CGNAT address")
	}
}

func shortSock(t *testing.T) string {
	t.Helper()
	d, err := os.MkdirTemp("/tmp", "ty")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(d) })
	return filepath.Join(d, "hub.sock")
}

type logbuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *logbuf) logf(f string, a ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	fmt.Fprintf(&l.b, f+"\n", a...)
}
func (l *logbuf) String() string { l.mu.Lock(); defer l.mu.Unlock(); return l.b.String() }

func startListen(t *testing.T, sock string, tn func() (netip.Addr, error), lg *logbuf) (addrs []net.Addr, stop func(), done chan error) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	ready := make(chan []net.Addr, 1)
	done = make(chan error, 1)
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("hi")) })
	go func() { done <- listen(ctx, h, sock, 0, tn, lg.logf, func(a []net.Addr) { ready <- a }) }()
	select {
	case addrs = <-ready:
	case err := <-done:
		cancel()
		t.Fatalf("listen returned early: %v", err)
	case <-time.After(5 * time.Second):
		cancel()
		t.Fatal("not ready")
	}
	return addrs, func() {
		cancel()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("listen did not stop")
		}
	}, done
}

func TestListenNoTailnetNeverWidens(t *testing.T) {
	sock := shortSock(t)
	lg := &logbuf{}
	oldRetry := tailnetRetry
	tailnetRetry = time.Hour
	defer func() { tailnetRetry = oldRetry }()
	addrs, stop, _ := startListen(t, sock, func() (netip.Addr, error) { return netip.Addr{}, errors.New("none") }, lg)
	defer stop()
	if len(addrs) != 2 {
		t.Fatalf("addrs %v", addrs)
	}
	var tcp *net.TCPAddr
	for _, a := range addrs {
		switch v := a.(type) {
		case *net.UnixAddr:
			if v.Name != sock {
				t.Fatalf("sock %v", v)
			}
		case *net.TCPAddr:
			tcp = v
			if v.IP.String() != "127.0.0.1" {
				t.Fatalf("bound %v", v)
			}
		}
	}
	if tcp == nil {
		t.Fatal("no loopback listener")
	}
	// loopback answers, and so does the socket
	resp, err := http.Get("http://" + tcp.String() + "/")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	st, err := os.Stat(sock)
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("sock mode %v %v", st, err)
	}
	c, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	// nothing answers on this port on any other local address
	if c, err := net.DialTimeout("tcp", fmt.Sprintf("[::1]:%d", tcp.Port), 200*time.Millisecond); err == nil {
		c.Close()
		t.Fatal("answers on ::1")
	}
	want := "tyson: no tailnet address (100.64.0.0/10) on any interface; serving the socket and 127.0.0.1 only"
	if !strings.Contains(lg.String(), want) {
		t.Fatalf("log %q", lg.String())
	}
}

func TestListenRefusesRunningHub(t *testing.T) {
	sock := shortSock(t)
	lg := &logbuf{}
	none := func() (netip.Addr, error) { return netip.Addr{}, errors.New("none") }
	_, stop, _ := startListen(t, sock, none, lg)
	defer stop()
	h := http.NotFoundHandler()
	err := Listen(context.Background(), h, sock, 0, none, lg.logf)
	if !errors.Is(err, ErrRunning) {
		t.Fatalf("got %v", err)
	}
	if _, err := net.Dial("unix", sock); err != nil {
		t.Fatalf("running hub's socket was removed: %v", err)
	}
}

func TestListenRemovesStaleSocket(t *testing.T) {
	sock := shortSock(t)
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	l.(*net.UnixListener).SetUnlinkOnClose(false)
	l.Close() // file stays, nobody answers
	if _, err := os.Stat(sock); err != nil {
		t.Fatal(err)
	}
	none := func() (netip.Addr, error) { return netip.Addr{}, errors.New("none") }
	_, stop, _ := startListen(t, sock, none, &logbuf{})
	stop()
}

// startHub runs the real Handler behind listen() and returns the socket path
// and the 127.0.0.1 address.
func startHub(t *testing.T) (sock string, tcp net.Addr) {
	t.Helper()
	sock = shortSock(t)
	ctx, cancel := context.WithCancel(context.Background())
	ready := make(chan []net.Addr, 1)
	done := make(chan error, 1)
	h := Handler(&fakeSrc{}, NewHostSet())
	lg := &logbuf{}
	go func() {
		done <- listen(ctx, h, sock, 0, func() (netip.Addr, error) { return netip.Addr{}, errors.New("none") }, lg.logf, func(a []net.Addr) { ready <- a })
	}()
	select {
	case a := <-ready:
		tcp = a[1]
	case err := <-done:
		cancel()
		t.Fatalf("listen returned early: %v", err)
	case <-time.After(5 * time.Second):
		cancel()
		t.Fatal("not ready")
	}
	t.Cleanup(func() { cancel(); <-done })
	return sock, tcp
}

func sockDo(t *testing.T, sock, method, host string) int {
	t.Helper()
	c := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", sock)
	}}}
	req, _ := http.NewRequest(method, "http://hub/api/loops", nil)
	req.Host = host
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp.StatusCode
}

func TestUnixSocketSkipsHostCheck(t *testing.T) {
	sock, _ := startHub(t)
	for _, h := range []string{"127.0.0.1:7433", "whatever"} {
		if c := sockDo(t, sock, "GET", h); c != 200 {
			t.Errorf("Host %q over socket: %d, want 200", h, c)
		}
	}
}

func TestUnixSocketStillReadOnly(t *testing.T) {
	sock, _ := startHub(t)
	if c := sockDo(t, sock, "POST", "whatever"); c != 405 {
		t.Fatalf("POST over socket: %d, want 405", c)
	}
}

func TestTCPStillChecksHost(t *testing.T) {
	_, tcp := startHub(t)
	if c := get(t, "http://"+tcp.String()+"/api/loops", "evil.example").StatusCode; c != 421 {
		t.Fatalf("evil host over TCP: %d, want 421", c)
	}
	if c := get(t, "http://"+tcp.String()+"/api/loops", "127.0.0.1:7433").StatusCode; c != 421 {
		t.Fatalf("foreign-port host over TCP: %d, want 421", c)
	}
}
