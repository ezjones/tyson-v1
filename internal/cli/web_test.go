package cli

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// webRun runs Web against a fake hub answering health; it returns the exit
// code, stdout, stderr and the argvs the fake opener was asked to start.
func webRun(t *testing.T, health string, print bool) (int, string, string, [][]string) {
	t.Helper()
	sock := filepath.Join(t.TempDir(), "none.sock")
	if health != "" {
		sock = newHub(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/api/health" {
				http.NotFound(w, r)
				return
			}
			w.Write([]byte(health))
		}))
	}
	var started [][]string
	var out, errb bytes.Buffer
	rc := client(sock).Web(context.Background(), &out, &errb, WebOpts{
		Print:  print,
		Opener: []string{"fake-open"},
		Start:  func(argv []string) error { started = append(started, argv); return nil },
	})
	return rc, out.String(), errb.String(), started
}

func TestWebPrintsURLs(t *testing.T) {
	rc, out, _, _ := webRun(t, `{"ok":true,"tailnet":"100.1.2.3","port":7433}`, true)
	if rc != 0 {
		t.Fatalf("rc %d", rc)
	}
	for _, w := range []string{"local:   http://127.0.0.1:7433/\n", "tailnet: http://100.1.2.3:7433/\n"} {
		if !strings.Contains(out, w) {
			t.Errorf("missing %q in %q", w, out)
		}
	}
}

func TestWebNoTailnet(t *testing.T) {
	_, out, _, _ := webRun(t, `{"ok":true,"tailnet":"","port":7433}`, true)
	if strings.Contains(out, "tailnet") || !strings.Contains(out, "local:   http://127.0.0.1:7433/") {
		t.Errorf("out %q", out)
	}
}

func TestWebDefaultPort(t *testing.T) {
	_, out, _, _ := webRun(t, `{"ok":true,"tailnet":"100.1.2.3"}`, true)
	if !strings.Contains(out, "http://127.0.0.1:7433/") || !strings.Contains(out, "http://100.1.2.3:7433/") {
		t.Errorf("out %q", out)
	}
}

func TestWebHubDown(t *testing.T) {
	rc, out, errs, started := webRun(t, "", false)
	if rc != 1 || out != "" || len(started) != 0 {
		t.Fatalf("rc %d out %q started %v", rc, out, started)
	}
	if want := "tyson: hub not running; start it with: systemctl --user start tyson-hub\n"; errs != want {
		t.Errorf("stderr %q", errs)
	}
}

func TestWebPrintOnly(t *testing.T) {
	_, _, _, started := webRun(t, `{"ok":true,"port":7433}`, true)
	if len(started) != 0 {
		t.Errorf("opener ran: %v", started)
	}
}

func TestWebOpensLocal(t *testing.T) {
	rc, out, _, started := webRun(t, `{"ok":true,"tailnet":"100.1.2.3","port":7433}`, false)
	if rc != 0 {
		t.Fatalf("rc %d", rc)
	}
	if want := [][]string{{"fake-open", "http://127.0.0.1:7433/"}}; !reflect.DeepEqual(started, want) {
		t.Errorf("started %v", started)
	}
	if !strings.Contains(out, "opened http://127.0.0.1:7433/ in the browser\n") {
		t.Errorf("out %q", out)
	}
}

func TestWebNoOpener(t *testing.T) {
	sock := newHub(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{"ok":true}`)) }))
	var out, errb bytes.Buffer
	rc := client(sock).Web(context.Background(), &out, &errb, WebOpts{Start: func([]string) error { t.Fatal("started"); return nil }})
	if rc != 0 || !strings.Contains(out.String(), "open it yourself: http://127.0.0.1:7433/") {
		t.Errorf("rc %d out %q", rc, out.String())
	}
}

func TestWebOpenerFailure(t *testing.T) {
	sock := newHub(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{"ok":true}`)) }))
	for _, c := range []struct {
		opener string
		rc     int
	}{{"xdg-open", 1}, {"rundll32.exe", 1}} {
		var out, errb bytes.Buffer
		rc := client(sock).Web(context.Background(), &out, &errb, WebOpts{
			Opener: []string{c.opener}, Start: func([]string) error { return errors.New("exit status 1") }})
		if rc != c.rc {
			t.Errorf("%s: rc %d, want %d", c.opener, rc, c.rc)
		}
	}
}

func TestOpenerPicks(t *testing.T) {
	none := func(string) string { return "" }
	never := func(string) bool { return false }
	if got := Opener(func(k string) string {
		if k == "WSL_DISTRO_NAME" {
			return "Ubuntu"
		}
		return ""
	}, never); !reflect.DeepEqual(got, wslOpener) {
		t.Errorf("wsl env: %v", got)
	}
	if got := Opener(none, func(p string) bool { return p == "/proc/sys/fs/binfmt_misc/WSLInterop" }); !reflect.DeepEqual(got, wslOpener) {
		t.Errorf("interop: %v", got)
	}
	if got := Opener(none, never); !reflect.DeepEqual(got, []string{"xdg-open"}) {
		t.Errorf("linux: %v", got)
	}
}

// explorer.exe opens File Explorer for a URL with a query or %-escapes (user, 2026-11-16);
// rundll32's FileProtocolHandler hands any URL to the default browser.
var wslOpener = []string{"rundll32.exe", "url.dll,FileProtocolHandler"}
