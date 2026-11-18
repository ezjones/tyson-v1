// Command tyson observes the tyson loops running on this machine.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/ezjones/tyson-loop/internal/api"
	"github.com/ezjones/tyson-loop/internal/board"
	"github.com/ezjones/tyson-loop/internal/builds"
	"github.com/ezjones/tyson-loop/internal/cli"
	"github.com/ezjones/tyson-loop/internal/commits"
	"github.com/ezjones/tyson-loop/internal/hc"
	"github.com/ezjones/tyson-loop/internal/install"
	"github.com/ezjones/tyson-loop/internal/issues"
	"github.com/ezjones/tyson-loop/internal/launch"
	"github.com/ezjones/tyson-loop/internal/monitor"
	"github.com/ezjones/tyson-loop/internal/paths"
	"github.com/ezjones/tyson-loop/internal/procscan"
	"github.com/ezjones/tyson-loop/internal/top"
	"github.com/ezjones/tyson-loop/internal/ui"
	"github.com/ezjones/tyson-loop/internal/wrap"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

const usage = "usage: tyson version | hub [--port 7433] [--allow-host name]... [--orgs a,b] | start <repo dir> <scope> [--note t | --note-file f] [--knob K=V]... [--force] [--runner hc|tmux] | stop <id> --after-step | attach <id> | status [--json] | log [--follow] [--repo r] [--loop id] | watch <loop> | runner on|off|cancel-drain <name> | top | web [--print] | install-herdr [--src .] [--dest d] [--dry-run] | engine --loop <id> --log-dir <dir> [--note-file f --note-style positional|flag] -- <argv>\n"

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	switch args[0] {
	case "version":
		fmt.Fprintf(stdout, "tyson %s\n", version)
		return 0
	case "engine":
		return runEngine(args[1:], stdout, stderr)
	case "hub":
		return runHub(args[1:], stderr)
	case "start":
		return runStart(args[1:], stdout, stderr)
	case "stop":
		return runStop(args[1:], stdout, stderr)
	case "attach":
		return runAttach(args[1:], stderr, syscall.Exec)
	case "status", "log", "watch":
		return runCLI(args[0], args[1:], stdout, stderr)
	case "runner":
		return runRunner(args[1:], stdout, stderr)
	case "web":
		return runWeb(args[1:], stdout, stderr)
	case "top":
		return runTop(args[1:], stdout, stderr)
	case "install-herdr":
		return runInstallHerdr(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "tyson: unknown subcommand %q\n%s", args[0], usage)
		return 2
	}
}

type hostFlags []string

func (h *hostFlags) String() string     { return strings.Join(*h, ",") }
func (h *hostFlags) Set(v string) error { *h = append(*h, v); return nil }

// runHub serves the API until HUP, TERM or INT. It is read-only except the
// runner switch, which exists only for runners named in runners.conf.
func runHub(args []string, stderr io.Writer) int {
	fs := flag.NewFlagSet("hub", flag.ContinueOnError)
	fs.SetOutput(stderr)
	port := fs.Int("port", 7433, "TCP port on 127.0.0.1 and the tailnet address")
	var allow hostFlags
	fs.Var(&allow, "allow-host", "extra Host name to answer to, e.g. a MagicDNS name (repeatable)")
	orgs := fs.String("orgs", "acmeorg", "comma-separated GitHub orgs whose Actions runs the Builds panel shows")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 0 || *port < 0 || *port > 65535 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	roots := paths.Default()
	if err := os.MkdirAll(filepath.Join(roots.RuntimeDir, "tyson-loop"), 0o700); err != nil {
		fmt.Fprintf(stderr, "tyson: %v\n", err)
		return 1
	}
	sock := filepath.Join(roots.RuntimeDir, "tyson-loop", "hub.sock")
	iss := issues.NewCache(issues.GH{}, time.Now, filepath.Join(roots.CacheDir, "issues.json"))
	mon := monitor.New(roots, iss, hc.DefaultSocket(roots.RuntimeDir))

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGHUP, syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	go mon.Run(ctx)
	var orgList []string
	for _, o := range strings.Split(*orgs, ",") {
		if o = strings.TrimSpace(o); o != "" {
			orgList = append(orgList, o)
		}
	}
	poller := builds.New(builds.GH{}, time.Now, orgList)
	logf := func(f string, a ...any) { fmt.Fprintf(stderr, f+"\n", a...) }
	var rc api.RunnerControl
	if cfg := builds.LoadConfig(filepath.Join(roots.ConfigDir, "tyson", "runners.conf"), logf); len(cfg) > 0 {
		rc = builds.NewController(cfg, builds.RealExec{}, poller, time.Now, logf)
		logf("tyson: runner switch for %d runner(s) from runners.conf", len(cfg))
	}
	go poller.Run(ctx)
	bpoller := board.New(board.GH{}, time.Now, board.Discover(roots, logf))
	go bpoller.Run(ctx)

	hosts := api.NewHostSet()
	hosts.SetPort(*port)
	ps := strconv.Itoa(*port)
	hosts.Allow("127.0.0.1:" + ps)
	hosts.Allow("localhost:" + ps)
	for _, h := range allow {
		if strings.Contains(h, ":") {
			hosts.Allow(h)
		} else {
			hosts.Allow(h + ":" + ps)
		}
	}
	tailnet := func() (netip.Addr, error) {
		a, err := api.TailnetAddr(net.Interfaces, func(i net.Interface) ([]net.Addr, error) { return i.Addrs() })
		if err == nil {
			hosts.SetTailnet(a)
			hosts.Allow(net.JoinHostPort(a.String(), ps))
		}
		return a, err
	}
	err := api.Listen(ctx, hubHandler(mon, poller, rc, bpoller, hosts, api.NewResolver(api.GitCLI{}, roots.GitRepos), iss, brain{mon, commits.New(api.GitCLI{}, time.Now, logf), roots}), sock, *port, tailnet, logf)
	if errors.Is(err, api.ErrRunning) {
		fmt.Fprintf(stderr, "tyson: hub already running (%s)\n", sock)
		return 1
	}
	if err != nil {
		fmt.Fprintf(stderr, "tyson: %v\n", err)
		return 1
	}
	return 0
}

// brain is the Brain page's source: spend from the monitor's run folders,
// commits from read-only git in the repos the monitor knows.
type brain struct {
	mon   *monitor.Monitor
	cc    *commits.Counter
	roots paths.Roots
}

func (b brain) Spend() monitor.SpendResult { return b.mon.Spend() }

func (b brain) Commits(ctx context.Context) []commits.RepoDays {
	return b.cc.Count(ctx, commitRepos(b.roots, b.mon.Repos()))
}

// commitRepos names the repo dirs for the commit count, leaving out the repos
// in ignore.conf.
func commitRepos(roots paths.Roots, dirs []string) []commits.Repo {
	ignored := paths.LoadIgnore(roots, nil)
	var rs []commits.Repo
	for _, d := range dirs {
		if !ignored(filepath.Base(d)) {
			rs = append(rs, commits.Repo{Name: filepath.Base(d), Dir: d})
		}
	}
	return rs
}

// hubHandler is the hub's whole HTTP surface: the API plus the web page.
func hubHandler(src api.Source, bs api.BuildsSource, rc api.RunnerControl, bd api.BoardSource, hosts *api.HostSet, rn api.RepoNamer, is api.IssueSource, br api.BrainSource) http.Handler {
	page := ui.Handler()
	return api.HandlerWithBrain(src, bs, rc, bd, rn, is, br, hosts, page)
}

func runEngine(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("engine", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var cfg wrap.Config
	fs.StringVar(&cfg.Loop, "loop", "", "loop id")
	fs.StringVar(&cfg.LogDir, "log-dir", "", "directory for <start>.log and <start>.outcome.json")
	fs.StringVar(&cfg.NoteFile, "note-file", "", "file holding the note passed to the engine")
	fs.StringVar(&cfg.NoteStyle, "note-style", "positional", "positional or flag")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	cfg.Argv = fs.Args()
	if cfg.Loop == "" || cfg.LogDir == "" || len(cfg.Argv) == 0 ||
		(cfg.NoteStyle != "positional" && cfg.NoteStyle != "flag") {
		fmt.Fprint(stderr, usage)
		return 2
	}
	code, err := wrap.Run(context.Background(), cfg, os.Stdin, stdout)
	if err != nil {
		fmt.Fprintf(stderr, "tyson engine: %v\n", err)
		if code == 0 {
			code = 1
		}
	}
	return code
}

type knobFlags map[string]string

func (k knobFlags) String() string { return "" }
func (k knobFlags) Set(v string) error {
	key, val, ok := strings.Cut(v, "=")
	if !ok || key == "" {
		return fmt.Errorf("--knob wants K=V, got %q", v)
	}
	k[key] = val
	return nil
}

// splitArgs moves flags in front of positionals so flags may follow them.
func splitArgs(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		if fs.NArg() == 0 {
			return pos, nil
		}
		pos = append(pos, fs.Arg(0))
		args = fs.Args()[1:]
	}
}

func runStart(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("start", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var note, noteFile string
	var force bool
	knobs := knobFlags{}
	fs.StringVar(&note, "note", "", "note text for the engine")
	fs.StringVar(&noteFile, "note-file", "", "file holding the note")
	fs.Var(knobs, "knob", "K=V, an env var for the engine (repeatable)")
	fs.BoolVar(&force, "force", false, "start even if the repo already has a live loop")
	runner := fs.String("runner", "hc", "where the loop runs: hc or tmux")
	pos, err := splitArgs(fs, args)
	if err != nil {
		return 2
	}
	if len(pos) < 2 || (note != "" && noteFile != "") {
		fmt.Fprint(stderr, usage)
		return 2
	}
	if *runner != "hc" && *runner != "tmux" {
		fmt.Fprintf(stderr, "tyson: --runner must be hc or tmux, not %q\n", *runner)
		return 2
	}
	if noteFile != "" {
		b, err := os.ReadFile(noteFile)
		if err != nil {
			fmt.Fprintf(stderr, "tyson: %v\n", err)
			return 1
		}
		note = string(b)
	}
	repoDir, err := filepath.Abs(pos[0])
	if err != nil {
		fmt.Fprintf(stderr, "tyson: %v\n", err)
		return 1
	}
	self, err := os.Executable()
	if err != nil {
		fmt.Fprintf(stderr, "tyson: %v\n", err)
		return 1
	}
	roots := paths.Default()
	ctx := context.Background()
	run, peers, closeRunners, err := startRunners(ctx, *runner, hc.DefaultSocket(roots.RuntimeDir))
	if err != nil {
		fmt.Fprintf(stderr, "tyson: %v\n", err)
		return 1
	}
	defer closeRunners()
	procs, err := procscan.Scan(roots.Proc)
	if err != nil {
		fmt.Fprintf(stderr, "tyson: %v\n", err)
		return 1
	}
	st, err := launch.Start(ctx, run, peers, roots, procs, launch.Options{
		RepoDir: repoDir, Scope: strings.Join(pos[1:], " "), Note: note, Knobs: knobs, Force: force,
		Self: self, Caller: os.Environ(),
		Interop: func() string { return launch.PickInterop("/run/WSL") },
	})
	if err != nil {
		fmt.Fprintf(stderr, "tyson: %v\n", err)
		return 1
	}
	id := strings.TrimPrefix(st.Name, "ty-")
	if st.Runner == "tmux" {
		fmt.Fprintf(stdout, "session %s\nloop %s\nwatch: tyson attach %s\ncheck tyson status in a few seconds\n", st.Name, id, id)
		return 0
	}
	fmt.Fprintf(stdout, "terminal %s\nloop %s\nwatch: tyson attach %s\n", st.Terminal, id, id)
	return 0
}

// startRunners picks the runner that starts the loop and the peers that are
// only asked about taken ids and live loops. The hc runner needs the core; the
// tmux runner asks hc only when the core answers (no hc loop is live without
// it).
func startRunners(ctx context.Context, name, sock string) (launch.Runner, []launch.Runner, func(), error) {
	c, err := hc.Dial(ctx, sock)
	if name == "tmux" {
		if err != nil {
			return launch.NewTmuxRunner(), nil, func() {}, nil
		}
		return launch.NewTmuxRunner(), []launch.Runner{launch.NewHCRunner(c)}, c.Close, nil
	}
	if err != nil {
		return nil, nil, nil, err
	}
	return launch.NewHCRunner(c), []launch.Runner{launch.NewTmuxRunner()}, c.Close, nil
}

func runStop(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("stop", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var after bool
	fs.BoolVar(&after, "after-step", false, "stop after the current step")
	pos, err := splitArgs(fs, args)
	if err != nil {
		return 2
	}
	if len(pos) != 1 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	if !after {
		fmt.Fprintln(stderr, "tyson: phase 1 stops only after the step; use --after-step")
		return 2
	}
	p, err := launch.Stop(paths.Default(), launch.ResolveID(pos[0]))
	if err != nil {
		fmt.Fprintf(stderr, "tyson: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "created %s; the loop stops after its current step\n", p)
	return 0
}

// attachPlan decides what to exec for `tyson attach <id>`: the binary name
// and the argv and env for it. It reads start.json and $TMUX but runs nothing.
func attachPlan(roots paths.Roots, getenv func(string) string, environ []string, arg string) (bin string, argv, env []string) {
	id := launch.ResolveID(arg)
	var rec struct {
		Runner, Socket string
	}
	if b, err := os.ReadFile(filepath.Join(roots.StateDir, "loops", id, "start.json")); err == nil {
		_ = json.Unmarshal(b, &rec)
	}
	if rec.Runner != "tmux" || rec.Socket == "" {
		return "hc", []string{"hc", "attach", "ty-" + id}, environ
	}
	target := "=ty-" + id
	if cur, _, _ := strings.Cut(getenv("TMUX"), ","); cur == rec.Socket {
		return "tmux", []string{"tmux", "-S", rec.Socket, "switch-client", "-t", target}, environ
	}
	for _, e := range environ {
		if !strings.HasPrefix(e, "TMUX=") {
			env = append(env, e)
		}
	}
	return "tmux", []string{"tmux", "-S", rec.Socket, "attach-session", "-t", target}, env
}

// runAttach replaces this process with the runner's attach command. execFn is
// syscall.Exec in main and a fake in tests.
func runAttach(args []string, stderr io.Writer, execFn func(string, []string, []string) error) int {
	if len(args) != 1 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	bin, argv, env := attachPlan(paths.Default(), os.Getenv, os.Environ(), args[0])
	path, err := exec.LookPath(bin)
	if err != nil {
		fmt.Fprintf(stderr, "tyson: %s not found in PATH\n", bin)
		return 1
	}
	err = execFn(path, argv, env)
	fmt.Fprintf(stderr, "tyson: %v\n", err)
	return 1
}

func runInstallHerdr(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("install-herdr", flag.ContinueOnError)
	fs.SetOutput(stderr)
	src := fs.String("src", ".", "repo checkout holding herdr/desktop")
	dest := fs.String("dest", "", "herdr-app config dir (default: the single /mnt/c/Users/*/.config/herdr-app)")
	dry := fs.Bool("dry-run", false, "print the paths without writing")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	if err := install.Herdr(*src, "/mnt/c/Users", *dest, *dry, stdout); err != nil {
		fmt.Fprintf(stderr, "tyson: %v\n", err)
		return 1
	}
	return 0
}

// runCLI runs the read-only commands over the hub's unix socket. Ctrl-C ends
// a followed stream cleanly.
// runWeb prints the hub page URLs and opens the local one in the browser.
func runWeb(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("web", flag.ContinueOnError)
	fs.SetOutput(stdout)
	print := fs.Bool("print", false, "print the URLs without opening the browser")
	pos, err := splitArgs(fs, args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if len(pos) != 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	opener := cli.Opener(os.Getenv, func(p string) bool { _, err := os.Stat(p); return err == nil })
	if _, err := exec.LookPath(opener[0]); err != nil {
		opener = nil
	}
	c := cli.Client{Sock: filepath.Join(paths.Default().RuntimeDir, "tyson-loop", "hub.sock")}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	return c.Web(ctx, stdout, stderr, cli.WebOpts{Print: *print, Opener: opener,
		Start: func(argv []string) error { return exec.Command(argv[0], argv[1:]...).Run() }})
}

func runCLI(cmd string, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	fs.SetOutput(stderr)
	var asJSON, follow bool
	var repo, loop string
	switch cmd {
	case "status":
		fs.BoolVar(&asJSON, "json", false, "print /api/loops as is")
	case "log":
		fs.BoolVar(&follow, "follow", false, "keep following new lines")
		fs.StringVar(&repo, "repo", "", "only this repo")
		fs.StringVar(&loop, "loop", "", "only this loop id")
	}
	pos, err := splitArgs(fs, args)
	if err != nil {
		return 2
	}
	if (cmd == "watch") != (len(pos) == 1) || (cmd != "watch" && len(pos) != 0) {
		fmt.Fprint(stderr, usage)
		return 2
	}
	c := cli.Client{Sock: filepath.Join(paths.Default().RuntimeDir, "tyson-loop", "hub.sock")}
	color := false
	if f, ok := stdout.(*os.File); ok {
		color = cli.UseColor(f)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	switch cmd {
	case "status":
		err = c.Status(ctx, stdout, asJSON)
	case "log":
		err = c.Log(ctx, stdout, cli.LogOpts{Follow: follow, Repo: repo, Loop: loop, Color: color})
	default:
		err = c.Watch(ctx, stdout, launch.ResolveID(pos[0]), color)
	}
	if err != nil && ctx.Err() == nil {
		fmt.Fprintf(stderr, "tyson: %v\n", err)
		return 1
	}
	return 0
}

// runRunner is tyson runner on|off|cancel-drain <name>, over the hub's unix socket.
func runRunner(args []string, stdout, stderr io.Writer) int {
	if len(args) != 2 || (args[0] != "on" && args[0] != "off" && args[0] != "cancel-drain") {
		fmt.Fprint(stderr, usage)
		return 2
	}
	c := cli.Client{Sock: filepath.Join(paths.Default().RuntimeDir, "tyson-loop", "hub.sock")}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := c.RunnerAction(ctx, stdout, args[1], args[0]); err != nil {
		fmt.Fprintf(stderr, "tyson: %v\n", err)
		return 1
	}
	return 0
}

// topStop is the Stop action of tyson top: the row's run must be the loop's
// current run; launch.Stop is the only writer.
func topStop(roots paths.Roots) func(loopID, run string) (string, error) {
	return func(loopID, run string) (string, error) {
		cur, err := launch.CurrentRun(roots, loopID)
		if err != nil {
			return "", err
		}
		if cur != run {
			return "", fmt.Errorf("run %s is not loop %s's current run", run, loopID)
		}
		return launch.Stop(roots, loopID)
	}
}

func runTop(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("top", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprint(stdout, "usage: tyson top\n\n"+top.HelpText)
			return 0
		}
		fmt.Fprint(stderr, usage)
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	self, err := os.Executable()
	if err != nil {
		fmt.Fprintf(stderr, "tyson: %v\n", err)
		return 1
	}
	roots := paths.Default()
	c := cli.Client{Sock: filepath.Join(roots.RuntimeDir, "tyson-loop", "hub.sock")}
	opener := cli.Opener(os.Getenv, func(p string) bool { _, err := os.Stat(p); return err == nil })
	if _, err := exec.LookPath(opener[0]); err != nil {
		opener = nil
	}
	err = top.Run(c, top.Options{
		Opener: opener,
		Start:  func(argv []string) error { return exec.Command(argv[0], argv[1:]...).Run() },
		Attach: func(id string) *exec.Cmd { return exec.Command(self, "attach", id) },
		Stop:   topStop(roots),
		// The dragged pane sizes.
		SizesFile: filepath.Join(roots.StateDir, "top-sizes.json"),
	})
	if err != nil {
		fmt.Fprintf(stderr, "tyson: %v\n", err)
		return 1
	}
	return 0
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}
