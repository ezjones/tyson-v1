package transcript

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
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

// countOpens swaps openFile for a counting wrapper and returns the counter.
func countOpens(t *testing.T) *int {
	t.Helper()
	n := new(int)
	old := openFile
	openFile = func(p string) (*os.File, error) { *n++; return os.Open(p) }
	t.Cleanup(func() { openFile = old })
	return n
}

func TestIndexSecondSearchOpensNothing(t *testing.T) {
	projects := t.TempDir()
	wd := "/home/x/idx1"
	now := time.Now()
	for i := 0; i < 20; i++ {
		writeSession(t, projects, wd, fmt.Sprintf("s%d", i), fmt.Sprintf("step-loop R #%d x", i), now.Add(-time.Duration(i)*time.Minute))
	}
	n := countOpens(t)
	if _, _, ok := FindPrefix(projects, wd, "step-loop R #7 "); !ok {
		t.Fatal("not found")
	}
	if *n != 20 {
		t.Fatalf("first search opens = %d, want 20", *n)
	}
	*n = 0
	if _, _, ok := FindPrefix(projects, wd, "step-loop R #9 "); !ok {
		t.Fatal("not found")
	}
	if *n != 0 {
		t.Fatalf("second search opened %d files", *n)
	}
}

func TestIndexReopensChangedNewAndDropsDeleted(t *testing.T) {
	projects := t.TempDir()
	wd := "/home/x/idx2"
	now := time.Now()
	a := writeSession(t, projects, wd, "a", "step-loop R #1 x", now.Add(-time.Hour))
	b := writeSession(t, projects, wd, "b", "step-loop R #2 x", now.Add(-time.Hour))
	n := countOpens(t)
	FindPrefix(projects, wd, "step-loop R #1 ")
	*n = 0

	// Modified: same name, new title and mtime.
	writeSession(t, projects, wd, "a", "step-loop R #3 y", now)
	if _, title, ok := FindPrefix(projects, wd, "step-loop R #3 "); !ok || title != "step-loop R #3 y" {
		t.Fatalf("modified: %q %v", title, ok)
	}
	if *n != 1 {
		t.Fatalf("modified file opens = %d, want 1", *n)
	}
	if _, _, ok := FindPrefix(projects, wd, "step-loop R #1 "); ok {
		t.Fatal("old title still found")
	}

	// New file.
	*n = 0
	c := writeSession(t, projects, wd, "c", "step-loop R #4 z", now)
	if p, _, ok := FindPrefix(projects, wd, "step-loop R #4 "); !ok || p != c {
		t.Fatalf("new: %q %v", p, ok)
	}
	if *n != 1 {
		t.Fatalf("new file opens = %d, want 1", *n)
	}

	// Deleted file.
	os.Remove(b)
	if _, _, ok := FindPrefix(projects, wd, "step-loop R #2 "); ok {
		t.Fatal("deleted file still found")
	}
	_ = a
}

func TestIndexOverLimitFirstLineIsNoTitle(t *testing.T) {
	projects := t.TempDir()
	wd := "/home/x/idx3"
	dir := filepath.Join(projects, paths.Slug(wd))
	os.MkdirAll(dir, 0o755)
	long := `{"type":"custom-title","customTitle":"step-loop R #1 ` + strings.Repeat("a", 5000) + `"}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "big.jsonl"), []byte(long), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := FindPrefix(projects, wd, "step-loop R #1 "); ok {
		t.Fatal("over-limit first line must be no title")
	}
}

func TestIndexPartialFirstLineReread(t *testing.T) {
	projects := t.TempDir()
	wd := "/home/x/idx4"
	dir := filepath.Join(projects, paths.Slug(wd))
	os.MkdirAll(dir, 0o755)
	p := filepath.Join(dir, "p.jsonl")
	full := `{"type":"custom-title","customTitle":"step-loop R #1 x"}` + "\n"
	if err := os.WriteFile(p, []byte(full[:20]), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := FindPrefix(projects, wd, "step-loop R #1 "); ok {
		t.Fatal("partial line found")
	}
	// Complete the line without changing size or mtime visibly is not possible;
	// but even an equal-size rewrite at the same mtime must not be stuck on a
	// cached miss for a partial line.
	st, _ := os.Stat(p)
	if err := os.WriteFile(p, []byte(full), 0o600); err != nil {
		t.Fatal(err)
	}
	os.Chtimes(p, st.ModTime(), st.ModTime())
	if _, _, ok := FindPrefix(projects, wd, "step-loop R #1 "); !ok {
		t.Fatal("completed line not found")
	}
}

func BenchmarkFindPrefix(b *testing.B) {
	projects := b.TempDir()
	wd := "/home/x/bench"
	dir := filepath.Join(projects, paths.Slug(wd))
	os.MkdirAll(dir, 0o755)
	for i := 0; i < 800; i++ {
		first := fmt.Sprintf(`{"type":"custom-title","customTitle":"step-loop R%d #1 x"}`+"\n", i)
		os.WriteFile(filepath.Join(dir, fmt.Sprintf("s%d.jsonl", i)), []byte(first), 0o600)
	}
	var opens int
	old := openFile
	openFile = func(p string) (*os.File, error) { opens++; return os.Open(p) }
	defer func() { openFile = old }()
	FindPrefix(projects, wd, "step-loop R5 #1 ") // warm the index
	opens = 0
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, _, ok := FindPrefix(projects, wd, "step-loop R799 #1 "); !ok {
			b.Fatal("not found")
		}
	}
	b.StopTimer()
	if opens != 0 {
		b.Fatalf("warm calls opened %d files", opens)
	}
	b.ReportMetric(float64(opens), "opens")
}
