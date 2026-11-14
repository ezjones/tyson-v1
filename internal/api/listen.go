package api

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"os"
	"sync"
	"time"
)

// ErrRunning says a hub already answers on the socket.
var ErrRunning = errors.New("hub already running")

// tailnetRetry is how often a missing tailnet address is looked for again.
var tailnetRetry = 60 * time.Second

var cgnat = netip.MustParsePrefix("100.64.0.0/10")

// TailnetAddr returns the IPv4 address in 100.64.0.0/10 on a local interface,
// preferring a /32 (Tailscale's own) over a wider mask.
func TailnetAddr(ifaces func() ([]net.Interface, error), addrs func(net.Interface) ([]net.Addr, error)) (netip.Addr, error) {
	ifs, err := ifaces()
	if err != nil {
		return netip.Addr{}, err
	}
	var wide netip.Addr
	for _, ifc := range ifs {
		as, err := addrs(ifc)
		if err != nil {
			continue
		}
		for _, a := range as {
			n, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip, ok := netip.AddrFromSlice(n.IP)
			if !ok {
				continue
			}
			ip = ip.Unmap()
			if !ip.Is4() || !cgnat.Contains(ip) {
				continue
			}
			if ones, bits := n.Mask.Size(); bits == 32 && ones == 32 {
				return ip, nil
			}
			if !wide.IsValid() {
				wide = ip
			}
		}
	}
	if wide.IsValid() {
		return wide, nil
	}
	return netip.Addr{}, errors.New("no tailnet address (100.64.0.0/10) on any interface")
}

// Listen serves h on the unix socket sock (0600), 127.0.0.1:port and, when
// tailnet gives one, <tailnet>:port, until ctx ends. It never binds a wildcard
// address. It returns ErrRunning if a hub already answers on sock.
func Listen(ctx context.Context, h http.Handler, sock string, port int, tailnet func() (netip.Addr, error), logf func(string, ...any)) error {
	return listen(ctx, h, sock, port, tailnet, logf, nil)
}

func listen(ctx context.Context, h http.Handler, sock string, port int, tailnet func() (netip.Addr, error), logf func(string, ...any), ready func([]net.Addr)) error {
	if c, err := net.DialTimeout("unix", sock, time.Second); err == nil {
		c.Close()
		return fmt.Errorf("%w (%s)", ErrRunning, sock)
	}
	if err := os.Remove(sock); err != nil && !os.IsNotExist(err) {
		return err
	}
	ul, err := net.Listen("unix", sock)
	if err != nil {
		return err
	}
	if err := os.Chmod(sock, 0o600); err != nil {
		ul.Close()
		return err
	}
	lo, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		ul.Close()
		return err
	}

	var (
		mu    sync.Mutex
		wg    sync.WaitGroup
		srvs  []*http.Server
		addrs = []net.Addr{ul.Addr(), lo.Addr()}
	)
	serve := func(l net.Listener) {
		s := &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second}
		if l.Addr().Network() == "unix" {
			s.ConnContext = func(ctx context.Context, _ net.Conn) context.Context {
				return context.WithValue(ctx, unixKey{}, true)
			}
		}
		srvs = append(srvs, s)
		wg.Add(1)
		go func() { defer wg.Done(); s.Serve(l) }()
	}
	serve(ul)
	serve(lo)

	// bindTailnet tries once; true when bound.
	bindTailnet := func() bool {
		ip, err := tailnet()
		if err != nil || !ip.IsValid() || ip.IsUnspecified() {
			return false
		}
		l, err := net.Listen("tcp4", netip.AddrPortFrom(ip, uint16(portOf(lo))).String())
		if err != nil {
			logf("tyson: tailnet %s: %v", ip, err)
			return false
		}
		mu.Lock()
		addrs = append(addrs, l.Addr())
		serve(l)
		mu.Unlock()
		return true
	}
	bound := bindTailnet()
	if !bound {
		logf("tyson: no tailnet address (100.64.0.0/10) on any interface; serving the socket and 127.0.0.1 only")
	}
	if ready != nil {
		mu.Lock()
		ready(append([]net.Addr(nil), addrs...))
		mu.Unlock()
	}
	for !bound {
		select {
		case <-ctx.Done():
			bound = true
		case <-time.After(tailnetRetry):
			if bindTailnet() {
				bound = true
				logf("tyson: tailnet address found; also serving it")
			}
		}
	}
	<-ctx.Done()
	sctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	mu.Lock()
	for _, s := range srvs {
		if s.Shutdown(sctx) != nil {
			s.Close()
		}
	}
	mu.Unlock()
	wg.Wait()
	os.Remove(sock)
	return nil
}

func portOf(l net.Listener) int { return l.Addr().(*net.TCPAddr).Port }
