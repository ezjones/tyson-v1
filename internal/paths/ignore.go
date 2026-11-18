package paths

import (
	"log"
	"os"
	"path/filepath"
	"strings"
)

// LoadIgnore reads <ConfigDir>/tyson/ignore.conf: one repo folder name per
// line, '#' starts a comment, blank lines are skipped. Bad lines (a '/', "."
// or "..", whitespace inside a name) are skipped and reported to logf
// (log.Printf when nil). A missing file ignores nothing. The result says
// whether a repo folder name is ignored.
func LoadIgnore(roots Roots, logf func(format string, args ...any)) func(name string) bool {
	if logf == nil {
		logf = log.Printf
	}
	set := map[string]bool{}
	if roots.ConfigDir != "" {
		conf := filepath.Join(roots.ConfigDir, "tyson", "ignore.conf")
		if data, err := os.ReadFile(conf); err == nil {
			for i, l := range strings.Split(string(data), "\n") {
				if j := strings.IndexByte(l, '#'); j >= 0 {
					l = l[:j]
				}
				l = strings.TrimSpace(l)
				if l == "" {
					continue
				}
				if l == "." || l == ".." || strings.ContainsAny(l, "/ \t\r") {
					logf("ignore: %s:%d: bad line %q, skipped", conf, i+1, l)
					continue
				}
				set[l] = true
			}
		}
	}
	return func(name string) bool { return set[name] }
}
