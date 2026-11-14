// Command tyson observes the tyson loops running on this machine.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/ezjones/tyson-loop/internal/hc"
	"github.com/ezjones/tyson-loop/internal/launch"
	"github.com/ezjones/tyson-loop/internal/paths"
	"github.com/ezjones/tyson-loop/internal/procscan"
	"github.com/ezjones/tyson-loop/internal/wrap"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

const usage = "usage: tyson version | start <repo dir> <scope> [--note t | --note-file f] [--knob K=V]... [--force] | stop <id> --after-step | attach <id> | engine --loop <id> --log-dir <dir> [--note-file f --note-style positional|flag] -- <argv>\n"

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
	case "start":
		return runStart(args[1:], stdout, stderr)
	case "stop":
		return runStop(args[1:], stdout, stderr)
	case "attach":
		return runAttach(args[1:], stderr, syscall.Exec)
	default:
		fmt.Fprintf(stderr, "tyson: unknown subcommand %q\n%s", args[0], usage)
		return 2
	}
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
	pos, err := splitArgs(fs, args)
	if err != nil {
		return 2
	}
	if len(pos) < 2 || (note != "" && noteFile != "") {
		fmt.Fprint(stderr, usage)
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
	c, err := hc.Dial(ctx, hc.DefaultSocket(roots.RuntimeDir))
	if err != nil {
		fmt.Fprintf(stderr, "tyson: %v\n", err)
		return 1
	}
	defer c.Close()
	procs, err := procscan.Scan(roots.Proc)
	if err != nil {
		fmt.Fprintf(stderr, "tyson: %v\n", err)
		return 1
	}
	term, err := launch.Start(ctx, c, roots, procs, launch.Options{
		RepoDir: repoDir, Scope: strings.Join(pos[1:], " "), Note: note, Knobs: knobs, Force: force,
		Self: self, Caller: os.Environ(),
		Interop: func() string { return launch.PickInterop("/run/WSL") },
	})
	if err != nil {
		fmt.Fprintf(stderr, "tyson: %v\n", err)
		return 1
	}
	id := strings.TrimPrefix(term.Name, "ty-")
	fmt.Fprintf(stdout, "terminal %s\nloop %s\nwatch: tyson attach %s\n", term.Address, id, id)
	return 0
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

// runAttach replaces this process with `hc attach ty-<id>`. execFn is
// syscall.Exec in main and a fake in tests.
func runAttach(args []string, stderr io.Writer, execFn func(string, []string, []string) error) int {
	if len(args) != 1 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	hcPath, err := exec.LookPath("hc")
	if err != nil {
		fmt.Fprintln(stderr, "tyson: hc not found in PATH")
		return 1
	}
	err = execFn(hcPath, []string{"hc", "attach", "ty-" + launch.ResolveID(args[0])}, os.Environ())
	fmt.Fprintf(stderr, "tyson: %v\n", err)
	return 1
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}
