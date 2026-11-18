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

// firstLineMax bounds the line-1 read; a longer first line is "no title".
const firstLineMax = 4096

// openFile is a seam so tests can count opens.
var openFile = os.Open

type entry struct {
	size  int64
	mtime time.Time
	title string
	ok    bool
}

var (
	indexMu sync.Mutex
	// index maps a project dir to its files' line-1 titles, kept across calls.
	index = map[string]map[string]entry{}
)

// firstLineTitle returns the customTitle of a file whose line 1 is a
// custom-title record. final is false when line 1 has no newline yet (it may
// still be being written), so the result must not be kept.
func firstLineTitle(p string) (title string, ok, final bool) {
	f, err := openFile(p)
	if err != nil {
		return "", false, false
	}
	defer f.Close()
	line, err := bufio.NewReaderSize(f, firstLineMax).ReadSlice('\n')
	if err == bufio.ErrBufferFull {
		return "", false, true
	}
	if err != nil && len(line) == 0 {
		return "", false, false
	}
	var rec struct {
		Type        string `json:"type"`
		CustomTitle string `json:"customTitle"`
	}
	if json.Unmarshal(line, &rec) != nil || rec.Type != "custom-title" {
		rec.CustomTitle = ""
	}
	return rec.CustomTitle, rec.CustomTitle != "", line[len(line)-1] == '\n'
}

// search returns the newest file under the workdir's project dir whose title
// satisfies match. It lists the dir once and opens only files that are new or
// whose size or mtime changed since the last call.
func search(projects, workdir string, match func(string) bool) (string, string, bool) {
	dir := filepath.Join(projects, paths.Slug(workdir))
	des, _ := os.ReadDir(dir)
	indexMu.Lock()
	defer indexMu.Unlock()
	old := index[dir]
	cur := make(map[string]entry, len(des))
	var best, bestTitle string
	var bestTime time.Time
	for _, de := range des {
		if !strings.HasSuffix(de.Name(), ".jsonl") {
			continue
		}
		st, err := de.Info()
		if err != nil || !st.Mode().IsRegular() {
			continue
		}
		p := filepath.Join(dir, de.Name())
		e, hit := old[p]
		if !hit || e.size != st.Size() || !e.mtime.Equal(st.ModTime()) {
			title, ok, final := firstLineTitle(p)
			e = entry{size: st.Size(), mtime: st.ModTime(), title: title, ok: ok}
			if final {
				cur[p] = e
			}
		} else {
			cur[p] = e
		}
		if !e.ok || !match(e.title) {
			continue
		}
		if best == "" || st.ModTime().After(bestTime) {
			best, bestTitle, bestTime = p, e.title, st.ModTime()
		}
	}
	if len(cur) == 0 {
		delete(index, dir)
	} else {
		index[dir] = cur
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
