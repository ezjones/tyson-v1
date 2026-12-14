package paths

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSlug(t *testing.T) {
	tests := []struct{ in, want string }{
		{"/home/dev/gitrepos/shimmer/.worktrees/canvas", "-home-dev-gitrepos-shimmer--worktrees-canvas"},
		{"/home/dev/gitrepos/docs_atlas", "-home-dev-gitrepos-docs-atlas"},
		{"/home/dev/gitrepos/mediakit", "-home-dev-gitrepos-mediakit"},
		{"", ""},
	}
	for _, tt := range tests {
		if got := Slug(tt.in); got != tt.want {
			t.Errorf("Slug(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestSlugNonASCIIBytes(t *testing.T) {
	// every byte outside [A-Za-z0-9] maps to '-': "é" is two bytes
	if got, want := Slug("/a/é"), "-a---"; got != want {
		t.Errorf("Slug = %q, want %q", got, want)
	}
}

func at(y int, mo time.Month, d, h, mi int) time.Time {
	return time.Date(y, mo, d, h, mi, 0, 0, time.Local)
}

func TestClockCrossesMidnight(t *testing.T) {
	c := NewClock("20261113-220227")
	if got, want := c.At("23:50"), at(2026, 11, 13, 23, 50); !got.Equal(want) {
		t.Errorf("first = %v, want %v", got, want)
	}
	if got, want := c.At("00:10"), at(2026, 11, 14, 0, 10); !got.Equal(want) {
		t.Errorf("second = %v, want %v", got, want)
	}
	// a third later time stays on the new day; going back again rolls again
	if got, want := c.At("08:00"), at(2026, 11, 14, 8, 0); !got.Equal(want) {
		t.Errorf("third = %v, want %v", got, want)
	}
	if got, want := c.At("07:00"), at(2026, 11, 15, 7, 0); !got.Equal(want) {
		t.Errorf("fourth = %v, want %v", got, want)
	}
}

func TestClockSameTimeDoesNotRoll(t *testing.T) {
	c := NewClock("20261113-100000")
	c.At("10:49")
	if got, want := c.At("10:49"), at(2026, 11, 13, 10, 49); !got.Equal(want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestClockBadInput(t *testing.T) {
	if got := NewClock("20261113-100000").At("nope"); !got.IsZero() {
		t.Errorf("bad hhmm gave %v", got)
	}
	if got := NewClock("junk").At("10:00"); !got.IsZero() {
		t.Errorf("bad run id gave %v", got)
	}
	if got := NewClock("20261113-100000").At("25:00"); !got.IsZero() {
		t.Errorf("hour 25 gave %v", got)
	}
}

func TestNextAfter(t *testing.T) {
	tests := []struct {
		hhmm  string
		after time.Time
		want  time.Time
	}{
		{"00:20", at(2026, 11, 13, 23, 55), at(2026, 11, 14, 0, 20)},
		{"14:22", at(2026, 11, 13, 13, 0), at(2026, 11, 13, 14, 22)},
		{"14:22", at(2026, 11, 13, 14, 22), at(2026, 11, 14, 14, 22)}, // strictly after
	}
	for _, tt := range tests {
		if got := Next(tt.hhmm, tt.after); !got.Equal(tt.want) {
			t.Errorf("Next(%q, %v) = %v, want %v", tt.hhmm, tt.after, got, tt.want)
		}
	}
	if got := Next("bad", at(2026, 11, 13, 1, 0)); !got.IsZero() {
		t.Errorf("bad hhmm gave %v", got)
	}
}

func TestDefault(t *testing.T) {
	home := t.TempDir()
	run := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_RUNTIME_DIR", run)
	r := Default()
	if r.Home != home {
		t.Errorf("Home = %q", r.Home)
	}
	if want := filepath.Join(home, "gitrepos"); r.GitRepos != want {
		t.Errorf("GitRepos = %q, want %q", r.GitRepos, want)
	}
	if want := filepath.Join(home, ".claude", "projects"); r.ClaudeProjects != want {
		t.Errorf("ClaudeProjects = %q, want %q", r.ClaudeProjects, want)
	}
	if want := filepath.Join(home, ".cache", "tyson-loop"); r.CacheDir != want {
		t.Errorf("CacheDir = %q, want %q", r.CacheDir, want)
	}
	if r.RuntimeDir != run {
		t.Errorf("RuntimeDir = %q", r.RuntimeDir)
	}
	if r.Proc != "/proc" {
		t.Errorf("Proc = %q", r.Proc)
	}
	if r.Now == nil {
		t.Error("Now is nil")
	}
}

func TestDefaultRuntimeFallback(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_RUNTIME_DIR", "")
	r := Default()
	if filepath.Dir(r.RuntimeDir) != "/run/user" {
		t.Errorf("RuntimeDir = %q, want /run/user/<uid>", r.RuntimeDir)
	}
}

func TestDefaultConfigDir(t *testing.T) {
	t.Setenv("HOME", "/home/x")
	t.Setenv("XDG_CONFIG_HOME", "/cfg")
	if got := Default().ConfigDir; got != "/cfg" {
		t.Errorf("ConfigDir = %q", got)
	}
	t.Setenv("XDG_CONFIG_HOME", "")
	if got := Default().ConfigDir; got != "/home/x/.config" {
		t.Errorf("ConfigDir = %q", got)
	}
}

func TestLoadIgnore(t *testing.T) {
	dir := t.TempDir()
	roots := Roots{ConfigDir: filepath.Join(dir, "cfg")}
	var logged []string
	logf := func(f string, a ...any) { logged = append(logged, fmt.Sprintf(f, a...)) }

	// Missing file: nothing ignored, nothing logged.
	if LoadIgnore(roots, logf)("anything") || len(logged) != 0 {
		t.Fatalf("missing file ignored something or logged: %v", logged)
	}

	p := filepath.Join(roots.ConfigDir, "tyson", "ignore.conf")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	body := "# a comment\n\n  docs_atlas  \nshimmer # trailing\na/b\n..\n.\ntwo words\n"
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	ig := LoadIgnore(roots, logf)
	for _, n := range []string{"docs_atlas", "shimmer"} {
		if !ig(n) {
			t.Errorf("%q not ignored", n)
		}
	}
	for _, n := range []string{"mediakit", "a", "b", "a/b", "..", ".", "two", "words", "comment", ""} {
		if ig(n) {
			t.Errorf("%q ignored", n)
		}
	}
	if len(logged) != 4 {
		t.Errorf("want 4 bad lines logged, got %d: %v", len(logged), logged)
	}
}
