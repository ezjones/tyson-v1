// Command tyson observes the tyson loops running on this machine.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/ezjones/tyson-loop/internal/wrap"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

const usage = "usage: tyson version | engine --loop <id> --log-dir <dir> [--note-file f --note-style positional|flag] -- <argv>\n"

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

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}
