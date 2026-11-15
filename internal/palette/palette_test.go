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
	css := repoFile(t, "internal", "web", "page.css")
	root := regexp.MustCompile(`(?s):root\s*\{(.*?)\}`).FindStringSubmatch(css)
	if root == nil {
		t.Fatal("no :root in page.css")
	}
	vars := map[string]string{}
	for _, m := range regexp.MustCompile(`--([a-z-]+):\s*(#[0-9a-fA-F]{6})`).FindAllStringSubmatch(root[1], -1) {
		vars[m[1]] = m[2]
	}
	check := func(prefix string, name string, got string) {
		t.Helper()
		if want := vars[prefix+name]; got != want {
			t.Errorf("--%s%s: css %q, palette %q", prefix, name, want, got)
		}
	}
	if len(State) != 6 || len(Role) != 5 || len(UI) != 6 {
		t.Fatalf("sizes: state %d role %d ui %d", len(State), len(Role), len(UI))
	}
	for k, v := range State {
		check("state-", k, v)
	}
	for k, v := range Role {
		check("role-", k, v)
	}
	for k, v := range UI {
		check("", k, v)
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
