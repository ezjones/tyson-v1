package palette

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"testing"
)

func repoFile(t *testing.T, rel ...string) string {
	t.Helper()
	_, here, _, _ := runtime.Caller(0)
	b, err := os.ReadFile(filepath.Join(append([]string{filepath.Dir(here), "..", ".."}, rel...)...))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestPaletteMatchesCSS(t *testing.T) {
	// The page keeps its state and role colours as two constant maps in app.js (STATEC, ROLEC).
	js := repoFile(t, "internal", "ui", "app", "app.js")
	pairs := func(name string) map[string]string {
		m := regexp.MustCompile(`const ` + name + `=\{(.*?)\};`).FindStringSubmatch(js)
		if m == nil {
			t.Fatalf("no const %s in app.js", name)
		}
		out := map[string]string{}
		for _, p := range regexp.MustCompile(`'?([\w -]+)'?:'(#[0-9a-fA-F]{6})'`).FindAllStringSubmatch(m[1], -1) {
			out[p[1]] = p[2]
		}
		return out
	}
	if len(State) != 6 || len(Role) != 5 || len(UI) != 6 {
		t.Fatalf("sizes: state %d role %d ui %d", len(State), len(Role), len(UI))
	}
	statec, rolec := pairs("STATEC"), pairs("ROLEC")
	for k, v := range State {
		if statec[k] != v {
			t.Errorf("state %s: page %q, palette %q", k, statec[k], v)
		}
	}
	for k, v := range Role {
		if rolec[k] != v {
			t.Errorf("role %s: page %q, palette %q", k, rolec[k], v)
		}
	}
}

func TestPaletteMatchesModRoles(t *testing.T) {
	js := repoFile(t, "herdr", "desktop", "mods", "tyson-loops", "main.js")
	m := regexp.MustCompile(`const ROLE = \{(.*?)\};`).FindStringSubmatch(js)
	if m == nil {
		t.Fatal("no const ROLE in main.js")
	}
	got := map[string]string{}
	for _, p := range regexp.MustCompile(`(\w+):\s*"(#[0-9a-fA-F]{6})"`).FindAllStringSubmatch(m[1], -1) {
		got[p[1]] = p[2]
	}
	if len(got) != len(Role) {
		t.Fatalf("mod has %d roles, palette %d", len(got), len(Role))
	}
	for k, v := range Role {
		if got[k] != v {
			t.Errorf("role %s: mod %q, palette %q", k, got[k], v)
		}
	}
}
