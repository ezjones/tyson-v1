package transcript

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ezjones/tyson-loop/internal/paths"
)

// writeSession writes a session file whose first line is a custom-title.
func writeSession(t *testing.T, projects, workdir, sid, title string, mtime time.Time) string {
	t.Helper()
	dir := filepath.Join(projects, paths.Slug(workdir))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	first, _ := json.Marshal(map[string]string{"type": "custom-title", "customTitle": title, "sessionId": sid})
	second, _ := json.Marshal(map[string]string{"type": "agent-name", "agentName": title, "sessionId": sid})
	p := filepath.Join(dir, sid+".jsonl")
	if err := os.WriteFile(p, append(append(first, '\n'), append(second, '\n')...), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(p, mtime, mtime); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestFindByTitleTwoRunsOneSlug(t *testing.T) {
	projects := t.TempDir()
	wd := "/home/x/repo/.worktrees/canvas"
	now := time.Now()
	a := writeSession(t, projects, wd, "sid-a", "step-loop A #1 #5", now.Add(-time.Hour))
	b := writeSession(t, projects, wd, "sid-b", "step-loop B #1 #5", now)
	got, ok := Find(projects, wd, "step-loop A #1 #5")
	if !ok || got != a {
		t.Fatalf("A: got %q %v want %q", got, ok, a)
	}
	got, ok = Find(projects, wd, "step-loop B #1 #5")
	if !ok || got != b {
		t.Fatalf("B: got %q %v want %q", got, ok, b)
	}
	if _, ok := Find(projects, wd, "step-loop C #1 #5"); ok {
		t.Fatal("C should not be found")
	}
	if _, ok := Find(projects, "/nowhere", "step-loop A #1 #5"); ok {
		t.Fatal("missing dir should not be found")
	}
}

func TestFindNewestWins(t *testing.T) {
	projects := t.TempDir()
	wd := "/home/x/repo"
	now := time.Now()
	writeSession(t, projects, wd, "old", "step-loop A #1 #5", now.Add(-time.Hour))
	newer := writeSession(t, projects, wd, "new", "step-loop A #1 #5", now)
	got, ok := Find(projects, wd, "step-loop A #1 #5")
	if !ok || got != newer {
		t.Fatalf("got %q %v want %q", got, ok, newer)
	}
}

func TestFindPrefix(t *testing.T) {
	projects := t.TempDir()
	wd := "/home/x/repo"
	now := time.Now()
	writeSession(t, projects, wd, "s1", "step-loop A #1 #5", now)
	b := writeSession(t, projects, wd, "s2", "step-loop A #2 mediakit#44", now.Add(-time.Minute))
	writeSession(t, projects, wd, "s3", "step-loop B #2 #9", now)
	got, title, ok := FindPrefix(projects, wd, "step-loop A #2 ")
	if !ok || got != b || title != "step-loop A #2 mediakit#44" {
		t.Fatalf("got %q %q %v", got, title, ok)
	}
	if _, _, ok := FindPrefix(projects, wd, "step-loop A #3 "); ok {
		t.Fatal("no match expected")
	}
}
