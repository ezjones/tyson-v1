package transcript

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/ezjones/tyson-loop/internal/paths"
)

type titleKey struct {
	path string
	size int
}

var (
	titleMu    sync.Mutex
	titleCache = map[titleKey]string{}
)

// firstLineTitle returns the customTitle of a file whose line 1 is a
// custom-title record. Results are cached by (path, size of line 1).
func firstLineTitle(p string) (string, bool) {
	f, err := os.Open(p)
	if err != nil {
		return "", false
	}
	defer f.Close()
	line, err := bufio.NewReaderSize(f, 64*1024).ReadSlice('\n')
	if err != nil && err != bufio.ErrBufferFull && len(line) == 0 {
		return "", false
	}
	if err == bufio.ErrBufferFull {
		return "", false
	}
	k := titleKey{p, len(line)}
	titleMu.Lock()
	t, hit := titleCache[k]
	titleMu.Unlock()
	if hit {
		return t, t != ""
	}
	var rec struct {
		Type        string `json:"type"`
		CustomTitle string `json:"customTitle"`
	}
	if json.Unmarshal(line, &rec) != nil || rec.Type != "custom-title" {
		rec.CustomTitle = ""
	}
	// A partial first line does not parse; do not cache it.
	if rec.CustomTitle != "" || (len(line) > 0 && line[len(line)-1] == '\n') {
		titleMu.Lock()
		titleCache[k] = rec.CustomTitle
		titleMu.Unlock()
	}
	return rec.CustomTitle, rec.CustomTitle != ""
}

// search returns the newest file under the workdir's project dir whose title
// satisfies match.
func search(projects, workdir string, match func(string) bool) (string, string, bool) {
	files, _ := filepath.Glob(filepath.Join(projects, paths.Slug(workdir), "*.jsonl"))
	var best, bestTitle string
	var bestTime time.Time
	for _, p := range files {
		st, err := os.Stat(p)
		if err != nil || !st.Mode().IsRegular() {
			continue
		}
		title, ok := firstLineTitle(p)
		if !ok || !match(title) {
			continue
		}
		if best == "" || st.ModTime().After(bestTime) {
			best, bestTitle, bestTime = p, title, st.ModTime()
		}
	}
	return best, bestTitle, best != ""
}

// Find returns the transcript of the session titled exactly title that was
// started in workdir. The newest file wins when several match.
func Find(projects, workdir, title string) (string, bool) {
	p, _, ok := search(projects, workdir, func(t string) bool { return t == title })
	return p, ok
}

// FindPrefix is Find by title prefix, e.g. "step-loop <run> #<n> ". It also
// returns the full title.
func FindPrefix(projects, workdir, prefix string) (string, string, bool) {
	return search(projects, workdir, func(t string) bool { return strings.HasPrefix(t, prefix) })
}
