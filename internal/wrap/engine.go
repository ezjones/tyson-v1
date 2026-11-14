// Package wrap is the process side of `tyson engine`: it runs a repo's own
// loop engine on a pty of its own, tees the bytes to a durable log, reaps
// everything the engine leaves behind, and ends the whole tree when told to.
package wrap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/ezjones/tyson-loop/internal/ptyx"
)

// Config is one wrapper run.
type Config struct {
	Loop, LogDir string
	NoteFile     string // read whole and passed as one argv element
	NoteStyle    string // "positional" (appended) or "flag" (--note <note> after Argv[0])
	Argv         []string
	ProcRoot     string                                  // default /proc
	Now          func() time.Time                        // default time.Now
	Kill         func(pid int, sig syscall.Signal) error // default syscall.Kill
	OnLine       func(line string)                       // each output line, raw; may be nil (called before the line side)
}

// Outcome is <LogDir>/<start>.outcome.json.
type Outcome struct {
	Loop     string    `json:"loop"`
	Started  time.Time `json:"started"`
	Ended    time.Time `json:"ended"`
	ExitCode int       `json:"exit_code"`
	Signal   int       `json:"signal"`
	Final    string    `json:"final"`
}

// ReadOutcome reads an outcome.json.
func ReadOutcome(path string) (Outcome, error) {
	var o Outcome
	b, err := os.ReadFile(path)
	if err != nil {
		return o, err
	}
	err = json.Unmarshal(b, &o)
	return o, err
}

func writeOutcome(path string, o Outcome) error {
	b, err := json.Marshal(o)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

func buildArgv(c Config) ([]string, error) {
	if len(c.Argv) == 0 {
		return nil, errors.New("wrap: no engine argv")
	}
	if c.NoteFile == "" {
		return c.Argv, nil
	}
	note, err := os.ReadFile(c.NoteFile)
	if err != nil {
		return nil, err
	}
	switch c.NoteStyle {
	case "", "positional":
		return append(append([]string{}, c.Argv...), string(note)), nil
	case "flag":
		out := []string{c.Argv[0], "--note", string(note)}
		return append(out, c.Argv[1:]...), nil
	}
	return nil, fmt.Errorf("wrap: unknown note style %q", c.NoteStyle)
}

type exitInfo struct {
	code, sig int
}

// reap is the one wait4(-1) loop. It reports the engine's status and reaps and
// ignores every adopted orphan, until no children are left.
func reap(enginePID int, res chan<- exitInfo) {
	sent := false
	for {
		var ws syscall.WaitStatus
		pid, err := syscall.Wait4(-1, &ws, 0, nil)
		if err == syscall.EINTR {
			continue
		}
		if err != nil {
			return // ECHILD: nothing left
		}
		if pid == enginePID && !sent && (ws.Exited() || ws.Signaled()) {
			sent = true
			if ws.Signaled() {
				res <- exitInfo{128 + int(ws.Signal()), int(ws.Signal())}
			} else {
				res <- exitInfo{ws.ExitStatus(), 0}
			}
		}
	}
}

// Run starts cfg.Argv on a new pty and returns its exit code (128+n when the
// wrapper itself was told to end with signal n). stdout gets every byte the
// engine writes.
func Run(ctx context.Context, cfg Config, stdin io.Reader, stdout io.Writer) (int, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if cfg.ProcRoot == "" {
		cfg.ProcRoot = "/proc"
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Kill == nil {
		cfg.Kill = syscall.Kill
	}
	argv, err := buildArgv(cfg)
	if err != nil {
		return 2, err
	}

	// Catch signals before anything is started, so none can kill the wrapper.
	sigs := make(chan os.Signal, 8)
	signal.Notify(sigs, syscall.SIGHUP, syscall.SIGTERM, syscall.SIGINT, syscall.SIGWINCH)
	defer signal.Stop(sigs)

	started := cfg.Now()
	stamp := started.Format("20060102-150405")
	if err := os.MkdirAll(cfg.LogDir, 0o700); err != nil {
		return 1, err
	}
	base := filepath.Join(cfg.LogDir, stamp)
	logf, err := os.OpenFile(base+".log", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return 1, err
	}
	defer logf.Close()

	var mu sync.Mutex // guards stdout, logf and closed
	lines := NewLines(func(osc string) {
		mu.Lock()
		defer mu.Unlock()
		_, _ = io.WriteString(stdout, osc) // stdout only, never the log
	})
	lines.OnRun = func(run, runDir string) { _ = writeRun(base+".run.json", run, runDir) }
	userOnLine := cfg.OnLine
	onLine := func(line string) {
		if userOnLine != nil {
			userOnLine(line)
		}
		lines.Feed(line)
	}

	var once sync.Once
	finish := func(code, sig int) {
		once.Do(func() {
			final := lines.Exit(code)
			_ = writeOutcome(base+".outcome.json", Outcome{
				Loop: cfg.Loop, Started: started, Ended: cfg.Now(), ExitCode: code, Signal: sig, Final: final,
			})
		})
	}

	if err := ptyx.SetSubreaper(); err != nil {
		return 1, err
	}
	master, slave, err := ptyx.Open()
	if err != nil {
		return 1, err
	}
	defer master.Close()
	rows, cols := uint16(40), uint16(200)
	var tty *os.File
	if f, ok := stdin.(*os.File); ok {
		if r, c, err := ptyx.Size(f); err == nil && r > 0 && c > 0 {
			rows, cols, tty = r, c, f
		}
	}
	_ = ptyx.SetSize(slave, rows, cols)

	cmd := exec.Command(argv[0], argv[1:]...)
	if err := ptyx.Start(cmd, slave); err != nil {
		slave.Close()
		finish(127, 0)
		return 127, err
	}
	slave.Close()
	enginePID := cmd.Process.Pid

	exited := make(chan exitInfo, 1)
	go reap(enginePID, exited)

	if stdin != nil {
		go io.Copy(master, stdin) // never raw; EOF or error just ends the pump
	}

	closed := false
	copyDone := make(chan struct{})
	go func() {
		defer close(copyDone)
		buf := make([]byte, 32*1024)
		var line []byte
		for {
			n, err := master.Read(buf)
			if n > 0 {
				mu.Lock()
				if closed {
					mu.Unlock()
					return
				}
				stdout.Write(buf[:n])
				logf.Write(buf[:n])
				mu.Unlock()
				for _, b := range buf[:n] {
					if b == '\n' {
						onLine(string(line))
						line = line[:0]
					} else {
						line = append(line, b)
					}
				}
			}
			if err != nil {
				if len(line) > 0 {
					onLine(string(line))
				}
				return // EIO on the master is EOF
			}
		}
	}()

	for {
		select {
		case ei := <-exited:
			select { // orphans may hold the slave open: drain for at most 1 s
			case <-copyDone:
			case <-time.After(time.Second):
			}
			mu.Lock()
			closed = true
			mu.Unlock()
			finish(ei.code, ei.sig)
			return ei.code, nil
		case s := <-sigs:
			if s == syscall.SIGWINCH {
				if tty != nil {
					if r, c, err := ptyx.Size(tty); err == nil {
						_ = ptyx.SetSize(master, r, c)
					}
				}
				continue
			}
			return endTree(cfg, s.(syscall.Signal), finish), nil
		case <-ctx.Done():
			return endTree(cfg, syscall.SIGTERM, finish), nil
		}
	}
}

// endTree handles the first HUP, TERM or INT: outcome first, then one
// terminate of every group in the wrapper's own tree. Later signals stay
// unread in the channel.
func endTree(cfg Config, s syscall.Signal, finish func(code, sig int)) int {
	code := 128 + int(s)
	deadline := cfg.Now().Add(800 * time.Millisecond)
	finish(code, int(s))
	_ = ptyx.TerminateTree(cfg.ProcRoot, os.Getpid(), deadline, cfg.Kill)
	return code
}
