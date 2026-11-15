// Package launch starts a tyson loop in an hc terminal or a tmux session and stops it after its
// current step.
package launch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/ezjones/tyson-loop/internal/paths"
	"github.com/ezjones/tyson-loop/internal/procscan"
)

// Options are the inputs of Start.
type Options struct {
	RepoDir, Scope, Note string
	Knobs                map[string]string
	Force                bool
	Self                 string        // the tyson binary, an absolute path
	Caller               []string      // the caller's environment (os.Environ())
	Interop              func() string // picks WSL_INTEROP; may be nil
}

// Family names a repo's engine. The script is always tools/step-loop.sh.
// Families are Task 10's strings: shared, mediakit and own.
func Family(repoDir string) (family, script, noteStyle string, err error) {
	repo := filepath.Base(repoDir)
	script = filepath.Join(repoDir, "tools", "step-loop.sh")
	// mediakit is the crafted engine's own home, so it keeps its crafted.conf.
	for _, p := range []string{filepath.Join(repoDir, "crafted.conf"), filepath.Join(repoDir, "tools", "crafted.conf")} {
		if _, e := os.Stat(p); e == nil && repo != "mediakit" {
			return "", "", "", fmt.Errorf("%s is a crafted repo; run it from mediakit", repo)
		}
	}
	if _, e := os.Stat(filepath.Join(repoDir, "tools", "loop.conf")); e == nil {
		return "shared", script, "positional", nil
	}
	switch repo {
	case "mediakit":
		return "mediakit", script, "flag", nil
	case "betaweb":
		return "own", script, "positional", nil
	case "hyperframes":
		return "own", script, "flag", nil
	}
	return "", "", "", fmt.Errorf("%s has no tools/loop.conf and is not a known own-engine repo", repo)
}

const idMax = 26

// LoopID is <repo>-<scope>, lowercased, every char outside [a-z0-9-_] turned
// into '-', cut to 26 chars.
func LoopID(repo, scope string) string {
	b := []byte(strings.ToLower(repo + "-" + scope))
	for i, c := range b {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			b[i] = '-'
		}
	}
	if len(b) > idMax {
		b = b[:idMax]
	}
	return string(b)
}

// ResolveID maps a loop id or <repo>/<scope> to the loop id.
func ResolveID(s string) string {
	if repo, scope, ok := strings.Cut(s, "/"); ok {
		return LoopID(repo, scope)
	}
	return s
}

// Env builds the environment hc gives the loop, since hc passes the core's own.
func Env(roots paths.Roots, caller []string, knobs map[string]string, interop func() string) map[string]string {
	c := map[string]string{}
	for _, kv := range caller {
		if k, v, ok := strings.Cut(kv, "="); ok {
			c[k] = v
		}
	}
	e := map[string]string{"HOME": roots.Home, "XDG_RUNTIME_DIR": roots.RuntimeDir}
	if c["USER"] != "" {
		e["USER"] = c["USER"]
	}
	e["PATH"] = c["PATH"]
	if e["PATH"] == "" {
		h := roots.Home
		e["PATH"] = h + "/.local/bin:" + h + "/go/bin:/usr/local/go/bin:/usr/local/bin:/usr/bin:/bin"
	}
	e["LANG"] = c["LANG"]
	if e["LANG"] == "" {
		e["LANG"] = "C.UTF-8"
	}
	for k, v := range c {
		if strings.HasPrefix(k, "STEP_LOOP_") {
			e[k] = v
		}
	}
	if interop != nil {
		if w := interop(); w != "" {
			e["WSL_INTEROP"] = w
		}
	}
	for k, v := range knobs {
		e[k] = v
	}
	return e
}

var frozenRel = regexp.MustCompile(`^\.superpowers/loop/\d{8}-\d{6}/engine/step-loop\.sh$`)

// legacyEngine reports whether p is a step-loop engine for repoDir started
// outside tyson (IS section 1): bash on the shared frozen copy, or on the
// repo's own tools/step-loop.sh, never --pick.
func legacyEngine(p procscan.Proc, repoDir string) bool {
	if len(p.Argv) < 2 || filepath.Base(p.Argv[0]) != "bash" {
		return false
	}
	for _, a := range p.Argv[1:] {
		if a == "--pick" {
			return false
		}
	}
	script := p.Argv[1]
	if !filepath.IsAbs(script) {
		if p.Cwd == "" {
			return false
		}
		script = filepath.Join(p.Cwd, script)
	}
	script = filepath.Clean(script)
	repoDir = filepath.Clean(repoDir)
	if script == filepath.Join(repoDir, "tools", "step-loop.sh") {
		return true
	}
	rel, err := filepath.Rel(repoDir, script)
	return err == nil && frozenRel.MatchString(filepath.ToSlash(rel))
}

type startRecord struct {
	ID       string            `json:"id"`
	Repo     string            `json:"repo"`
	RepoDir  string            `json:"repoDir"`
	Scope    string            `json:"scope"`
	Family   string            `json:"family"`
	Knobs    map[string]string `json:"knobs"`
	Started  string            `json:"started"`
	Terminal string            `json:"terminal"`
	Runner   string            `json:"runner,omitempty"`
	Session  string            `json:"session,omitempty"`
	Socket   string            `json:"socket,omitempty"`
}

func writeFile(path string, b []byte, mode os.FileMode) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, mode); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// wrapperLoopID returns the --loop id of a running "tyson engine" wrapper.
func wrapperLoopID(p procscan.Proc) string {
	if len(p.Argv) < 4 || p.Argv[1] != "engine" {
		return ""
	}
	for i := 2; i+1 < len(p.Argv) && p.Argv[i] != "--"; i++ {
		if p.Argv[i] == "--loop" {
			return p.Argv[i+1]
		}
	}
	return ""
}

// Start creates the loop's terminal with run. peers are only asked. It
// refuses a repo that already has a live loop unless Force. An id is taken
// when any runner lists it as a live terminal or session, or when a running
// tyson engine wrapper in procs holds it; an old start.json never reserves one.
func Start(ctx context.Context, run Runner, peers []Runner, roots paths.Roots, procs []procscan.Proc, o Options) (Started, error) {
	var zero Started
	if !filepath.IsAbs(o.Self) {
		return zero, fmt.Errorf("tyson binary path %q is not absolute", o.Self)
	}
	scopes := strings.Fields(o.Scope)
	if len(scopes) == 0 {
		return zero, errors.New("a scope is required")
	}
	repoDir := filepath.Clean(o.RepoDir)
	repo := filepath.Base(repoDir)
	family, script, style, err := Family(repoDir)
	if err != nil {
		return zero, err
	}
	runners := append([]Runner{run}, peers...)
	if !o.Force {
		what := ""
		for _, r := range runners {
			w, err := r.Live(ctx, repo)
			if err != nil && !errors.Is(err, ErrUnavailable) {
				return zero, err
			}
			if w != "" {
				what = w
				break
			}
		}
		if what == "" {
			for _, p := range procs {
				if legacyEngine(p, repoDir) {
					what = "engine pid " + strconv.Itoa(p.PID)
					break
				}
			}
		}
		if what != "" {
			return zero, fmt.Errorf("%s already has a live loop (%s); use --force for a second plan", repo, what)
		}
	}

	taken := map[string]bool{}
	for _, r := range runners {
		m, err := r.Taken(ctx)
		if err != nil && !errors.Is(err, ErrUnavailable) {
			return zero, err
		}
		for k := range m {
			taken[k] = true
		}
	}
	for _, p := range procs {
		if id := wrapperLoopID(p); id != "" {
			taken["ty-"+id] = true
		}
	}
	base := LoopID(repo, o.Scope)
	id := base
	for n := 2; taken["ty-"+id]; n++ {
		suf := "-" + strconv.Itoa(n)
		b := base
		if len(b)+len(suf) > idMax {
			b = b[:idMax-len(suf)]
		}
		id = b + suf
	}

	loopState := filepath.Join(roots.StateDir, "loops", id)
	if err := os.MkdirAll(loopState, 0o700); err != nil {
		return zero, err
	}
	argv := []string{o.Self, "engine", "--loop", id, "--log-dir", filepath.Join(roots.ShareDir, "logs", id)}
	if o.Note != "" {
		nf := filepath.Join(loopState, "note")
		if err := writeFile(nf, []byte(o.Note), 0o600); err != nil {
			return zero, err
		}
		argv = append(argv, "--note-file", nf, "--note-style", style)
	}
	argv = append(argv, "--", script)
	argv = append(argv, scopes...)

	st, err := run.Run(ctx, Spec{
		ID: id, Name: "ty-" + id, Argv: argv, Cwd: repoDir,
		Env: Env(roots, o.Caller, o.Knobs, o.Interop),
		Labels: map[string]string{"tyson": "loop", "tyson.loop": id, "tyson.repo": repo,
			"tyson.scope": o.Scope, "tyson.family": family},
	})
	if err != nil {
		return zero, err
	}
	knobs := o.Knobs
	if knobs == nil {
		knobs = map[string]string{}
	}
	rec := startRecord{ID: id, Repo: repo, RepoDir: repoDir, Scope: o.Scope, Family: family,
		Knobs: knobs, Started: roots.Now().Format("2006-01-02T15:04:05Z07:00"), Terminal: st.Terminal,
		Runner: st.Runner, Socket: st.Socket}
	if st.Runner == "tmux" {
		rec.Session = st.Name
	}
	b, err := json.Marshal(rec)
	if err == nil {
		err = writeFile(filepath.Join(loopState, "start.json"), b, 0o600)
	}
	if err != nil {
		return st, fmt.Errorf("loop %s started in %s, but start.json: %w", st.Name, st.Runner, err)
	}
	return st, nil
}

// PickInterop returns the newest <dir>/*_interop socket that accepts a
// connection, as mediakit/tools/nightly.sh does; "" when none does.
func PickInterop(dir string) string {
	ms, _ := filepath.Glob(filepath.Join(dir, "*_interop"))
	type cand struct {
		p string
		t int64
	}
	var cs []cand
	for _, m := range ms {
		if st, err := os.Stat(m); err == nil {
			cs = append(cs, cand{m, st.ModTime().UnixNano()})
		}
	}
	sort.Slice(cs, func(i, j int) bool { return cs[i].t > cs[j].t })
	for _, c := range cs {
		if nc, err := net.DialTimeout("unix", c.p, time.Second); err == nil {
			nc.Close()
			return c.p
		}
	}
	return ""
}
