package main

import (
	"bufio"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// start runs the servers with a synthetic prototype dir and returns both base URLs.
func start(t *testing.T) (page, proto string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<title>proto-index</title>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "app.js"), []byte("// proto app"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "secret.txt"), []byte("no"), 0o644); err != nil {
		t.Fatal(err)
	}
	pr, pw := io.Pipe()
	out := &lineWriter{ch: make(chan string, 1)}
	done := make(chan error, 1)
	go func() { done <- run([]string{"-proto", dir}, pr, out) }()
	select {
	case line := <-out.ch:
		var u struct{ Page, Proto string }
		if err := json.Unmarshal([]byte(line), &u); err != nil {
			t.Fatalf("output %q: %v", line, err)
		}
		t.Cleanup(func() {
			pw.Close()
			select {
			case <-done:
			case <-time.After(3 * time.Second):
				t.Error("run did not exit when stdin closed")
			}
		})
		return u.Page, u.Proto
	case err := <-done:
		t.Fatalf("run exited early: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("no URL line printed")
	}
	return "", ""
}

type lineWriter struct {
	ch   chan string
	sent bool
	buf  strings.Builder
}

func (w *lineWriter) Write(p []byte) (int, error) {
	w.buf.Write(p)
	if !w.sent && strings.Contains(w.buf.String(), "\n") {
		w.sent = true
		w.ch <- strings.TrimSpace(strings.SplitN(w.buf.String(), "\n", 2)[0])
	}
	return len(p), nil
}

var _ = bufio.NewReader

func TestServeLoopbackOnly(t *testing.T) {
	page, proto := start(t)
	for _, s := range []string{page, proto} {
		u, err := url.Parse(s)
		if err != nil {
			t.Fatal(err)
		}
		host, port, err := net.SplitHostPort(u.Host)
		if err != nil || host != "127.0.0.1" || port == "" || port == "0" {
			t.Errorf("%q: host %q port %q (%v), want 127.0.0.1 and a real port", s, host, port, err)
		}
	}
	if page == proto {
		t.Error("page and proto share one URL")
	}
}

func fetch(t *testing.T, u string) (int, string, http.Header) {
	t.Helper()
	r, err := http.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(r.Body)
	return r.StatusCode, string(b), r.Header
}

func TestServeProto(t *testing.T) {
	page, proto := start(t)
	if c, b, _ := fetch(t, proto+"/"); c != 200 || !strings.Contains(b, "proto-index") {
		t.Errorf("/ = %d %q, want the -proto index.html", c, b)
	}
	if c, b, _ := fetch(t, proto+"/index.html"); c != 200 || !strings.Contains(b, "proto-index") {
		t.Errorf("/index.html = %d %q", c, b)
	}
	if c, b, _ := fetch(t, proto+"/app.js"); c != 200 || !strings.Contains(b, "proto app") {
		t.Errorf("/app.js = %d %q", c, b)
	}
	for _, f := range []string{"data.js", "board.js", "steps.js", "jobs.js"} {
		c, b, h := fetch(t, proto+"/"+f)
		if c != 200 || b != "" || !strings.HasPrefix(h.Get("Content-Type"), "text/javascript") {
			t.Errorf("/%s = %d %q %q, want empty text/javascript", f, c, b, h.Get("Content-Type"))
		}
	}
	for _, p := range []string{"/x", "/secret.txt", "/../secret.txt"} {
		if c, _, _ := fetch(t, proto+p); c != 404 {
			t.Errorf("%s = %d, want 404", p, c)
		}
	}
	// The page server is the real ui.Handler: real CSP, the embedded index.
	c, b, h := fetch(t, page+"/")
	if c != 200 || !strings.Contains(b, "TYSON//OS") || !strings.Contains(h.Get("Content-Security-Policy"), "default-src 'self'") {
		t.Errorf("page / = %d, csp %q", c, h.Get("Content-Security-Policy"))
	}
	if c, _, _ := fetch(t, page+"/static/data.js"); c != 404 {
		t.Errorf("page /static/data.js = %d, want 404", c)
	}
}
