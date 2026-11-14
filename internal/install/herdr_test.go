package install

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func write(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func listAll(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	filepath.Walk(root, func(p string, i os.FileInfo, err error) error {
		if err == nil && !i.IsDir() {
			out = append(out, p)
		}
		return nil
	})
	return out
}

func TestInstallHerdrCopies(t *testing.T) {
	src := t.TempDir()
	d := filepath.Join(src, "herdr", "desktop")
	write(t, filepath.Join(d, "mods", "tyson-loops", "main.js"), "main")
	write(t, filepath.Join(d, "mods", "tyson-loops", "api.js"), "api")
	write(t, filepath.Join(d, "mods", "tyson-loops", "data.js"), "sample")
	write(t, filepath.Join(d, "mods", "tyson-loops", "sub", "x.js"), "x")
	write(t, filepath.Join(d, "layouts", "tyson-loops.json"), "{}")
	write(t, filepath.Join(d, "layouts", "other.json"), "{}")
	dest := t.TempDir()
	write(t, filepath.Join(dest, "mods", "other", "keep.js"), "keep")
	before := listAll(t, dest)

	var w bytes.Buffer
	if err := Herdr(src, "/nonexistent", dest, true, &w); err != nil {
		t.Fatal(err)
	}
	if got := listAll(t, dest); len(got) != len(before) {
		t.Fatalf("dry run wrote: %v", got)
	}
	if !strings.Contains(w.String(), "main.js") {
		t.Fatalf("dry run printed %q", w.String())
	}

	w.Reset()
	if err := Herdr(src, "/nonexistent", dest, false, &w); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"mods/tyson-loops/main.js", "mods/tyson-loops/api.js", "mods/tyson-loops/sub/x.js", "layouts/tyson-loops.json", "mods/other/keep.js"} {
		if _, err := os.Stat(filepath.Join(dest, f)); err != nil {
			t.Errorf("missing %s", f)
		}
	}
	for _, f := range []string{"mods/tyson-loops/data.js", "layouts/other.json"} {
		if _, err := os.Stat(filepath.Join(dest, f)); err == nil {
			t.Errorf("%s was copied", f)
		}
	}
	if len(listAll(t, dest)) != len(before)+4 {
		t.Fatalf("unexpected files: %v", listAll(t, dest))
	}
	if !strings.Contains(w.String(), filepath.Join(dest, "layouts", "tyson-loops.json")) {
		t.Fatalf("printed %q", w.String())
	}
}

func TestInstallHerdrDestGlob(t *testing.T) {
	src := t.TempDir()
	write(t, filepath.Join(src, "herdr", "desktop", "layouts", "tyson-loops.json"), "{}")
	write(t, filepath.Join(src, "herdr", "desktop", "mods", "tyson-loops", "main.js"), "m")
	users := t.TempDir()
	app := filepath.Join(users, "ez", ".config", "herdr-app")
	os.MkdirAll(app, 0o755)
	if err := Herdr(src, users, "", false, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(app, "mods", "tyson-loops", "main.js")); err != nil {
		t.Fatal(err)
	}
	empty := t.TempDir()
	err := Herdr(src, empty, "", false, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "--dest") {
		t.Fatalf("none: %v", err)
	}
}

func TestInstallHerdrAmbiguousDest(t *testing.T) {
	src := t.TempDir()
	write(t, filepath.Join(src, "herdr", "desktop", "layouts", "tyson-loops.json"), "{}")
	users := t.TempDir()
	for _, u := range []string{"a", "b"} {
		os.MkdirAll(filepath.Join(users, u, ".config", "herdr-app"), 0o755)
	}
	err := Herdr(src, users, "", false, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "--dest") {
		t.Fatalf("err = %v", err)
	}
	if len(listAll(t, users)) != 0 {
		t.Fatal("wrote files")
	}
}

func TestUnitFile(t *testing.T) {
	_, file, _, _ := runtime.Caller(0)
	b, err := os.ReadFile(filepath.Join(filepath.Dir(file), "..", "..", "dist", "tyson-hub.service"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, want := range []string{"ExecStart=%h/.local/bin/tyson hub", "Restart=on-failure", "RestartSec=10", "WantedBy=default.target"} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q", want)
		}
	}
	for _, bad := range []string{"PartOf", "BindsTo"} {
		if strings.Contains(s, bad) {
			t.Errorf("has %s", bad)
		}
	}
}
