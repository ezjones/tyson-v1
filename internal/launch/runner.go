package launch

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/ezjones/tyson-loop/internal/hc"
)

// ErrUnavailable from Taken or Live means "no loops there": the runner's
// server is not running or not installed. Any other error refuses the start.
var ErrUnavailable = errors.New("runner unavailable")

// Spec is what Start asks a Runner to start. Name is ty-<id>.
type Spec struct {
	ID, Name    string
	Argv        []string
	Cwd         string
	Env, Labels map[string]string
}

// Started is a started loop. Terminal is the hc address (empty for tmux);
// Socket is tmux's socket path (empty for hc).
type Started struct{ Runner, Name, Terminal, Socket string }

// Runner starts loops in one kind of terminal.
type Runner interface {
	Name() string
	// Taken returns the names of the runner's live terminals or sessions.
	Taken(ctx context.Context) (map[string]bool, error)
	// Live describes a live loop of repo, or "" when there is none.
	Live(ctx context.Context, repo string) (string, error)
	Run(ctx context.Context, s Spec) (Started, error)
}

// NewHCRunner is the hc runner over an open client.
func NewHCRunner(c *hc.Client) Runner { return hcRunner{c} }

// NewTmuxRunner is the tmux runner over the tmux binary in PATH.
func NewTmuxRunner() Runner { return tmuxRunner{run: execTmux} }

type hcRunner struct{ c *hc.Client }

func (hcRunner) Name() string { return "hc" }

func (r hcRunner) Taken(ctx context.Context) (map[string]bool, error) {
	all, err := r.c.List(ctx, false, nil)
	if err != nil {
		return nil, err
	}
	m := map[string]bool{}
	for _, t := range all {
		m[t.Name] = true
	}
	return m, nil
}

func (r hcRunner) Live(ctx context.Context, repo string) (string, error) {
	live, err := r.c.List(ctx, false, map[string]string{"tyson": "loop", "tyson.repo": repo})
	if err != nil || len(live) == 0 {
		return "", err
	}
	what := "hc terminal " + live[0].Address
	if live[0].Name != "" {
		what += " " + live[0].Name
	}
	return what, nil
}

func (r hcRunner) Run(ctx context.Context, s Spec) (Started, error) {
	term, err := r.c.Run(ctx, hc.RunParams{Argv: s.Argv, Cwd: s.Cwd, Name: s.Name, Env: s.Env,
		Labels: s.Labels, NoParent: true, NoNotify: true})
	if err != nil {
		return Started{}, err
	}
	return Started{Runner: "hc", Name: s.Name, Terminal: term.Address}, nil
}

type tmuxRunner struct {
	run func(ctx context.Context, args ...string) ([]byte, error)
}

func (tmuxRunner) Name() string { return "tmux" }

// execTmux runs the real tmux; a missing binary is ErrUnavailable.
func execTmux(ctx context.Context, args ...string) ([]byte, error) {
	p, err := exec.LookPath("tmux")
	if err != nil {
		return nil, fmt.Errorf("tmux: %w", ErrUnavailable)
	}
	return exec.CommandContext(ctx, p, args...).CombinedOutput()
}

func noTmuxServer(out []byte, err error) bool {
	s := string(out)
	if err != nil {
		s += " " + err.Error()
	}
	return strings.Contains(s, "no server running") || strings.Contains(s, "error connecting to")
}

func (r tmuxRunner) Taken(ctx context.Context) (map[string]bool, error) {
	out, err := r.run(ctx, "list-sessions", "-F", "#{session_name}")
	if err != nil {
		if errors.Is(err, ErrUnavailable) || noTmuxServer(out, err) {
			return nil, ErrUnavailable
		}
		return nil, fmt.Errorf("tmux list-sessions: %w: %s", err, strings.TrimSpace(string(out)))
	}
	m := map[string]bool{}
	for _, l := range strings.Split(string(out), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			m[l] = true
		}
	}
	return m, nil
}

// Live is always "": session names are not matched to repos.
func (tmuxRunner) Live(context.Context, string) (string, error) { return "", nil }

var tmuxVersion = regexp.MustCompile(`(\d+)\.(\d+)`)

func (r tmuxRunner) checkVersion(ctx context.Context) error {
	out, err := r.run(ctx, "-V")
	if err != nil {
		return fmt.Errorf("tmux -V: %w", err)
	}
	m := tmuxVersion.FindStringSubmatch(string(out))
	if m == nil {
		return nil // next-…, master: not parseable, accepted
	}
	maj, _ := strconv.Atoi(m[1])
	min, _ := strconv.Atoi(m[2])
	if maj < 3 || maj == 3 && min < 2 {
		return fmt.Errorf("tmux %s.%s is too old; tyson needs tmux 3.2 or newer", m[1], m[2])
	}
	return nil
}

func (r tmuxRunner) Run(ctx context.Context, s Spec) (Started, error) {
	if err := r.checkVersion(ctx); err != nil {
		return Started{}, err
	}
	envBin, err := exec.LookPath("env")
	if err != nil {
		return Started{}, err
	}
	if envBin, err = filepath.Abs(envBin); err != nil {
		return Started{}, err
	}
	env := map[string]string{}
	for k, v := range s.Env {
		env[k] = v
	}
	env["TERM"] = "xterm-256color"
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	args := []string{"new-session", "-d", "-s", s.Name, "-c", s.Cwd, "-x", "200", "-y", "50",
		"-P", "-F", "#{socket_path}", envBin, "-i"}
	for _, k := range keys {
		args = append(args, k+"="+env[k])
	}
	args = append(args, s.Argv...)
	out, err := r.run(ctx, args...)
	if err != nil {
		if strings.Contains(string(out)+err.Error(), "duplicate session") {
			return Started{}, fmt.Errorf("tmux session %s already exists (duplicate session); not attaching or retrying", s.Name)
		}
		return Started{}, fmt.Errorf("tmux new-session: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return Started{Runner: "tmux", Name: s.Name, Socket: strings.TrimSpace(string(out))}, nil
}
