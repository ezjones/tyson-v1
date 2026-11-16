// Command preview serves the tyson hub page over a fixed fixture, on
// 127.0.0.1 and a random port, for looking at the page. It reads nothing
// from the machine and ends after --for or when stdin closes.
//
//	go run ./internal/web/preview [--for 10m]
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/ezjones/tyson-loop/internal/api"
	"github.com/ezjones/tyson-loop/internal/web"
)

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "preview:", err)
		os.Exit(1)
	}
}

func run(args []string, stdin io.Reader, stdout io.Writer) error {
	fs := flag.NewFlagSet("preview", flag.ContinueOnError)
	dur := fs.Duration("for", 10*time.Minute, "stop after this long")
	if err := fs.Parse(args); err != nil {
		return err
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	src := newFixture()
	hosts := api.NewHostSet()
	hosts.Allow(ln.Addr().String())
	srv := &http.Server{Handler: api.HandlerWithBuilds(src, fixtureBuilds{}, hosts, web.Handler(src, fixtureBuilds{})), ReadHeaderTimeout: 10 * time.Second}
	go srv.Serve(ln)
	if _, err := fmt.Fprintf(stdout, "preview: http://%s/\n", ln.Addr()); err != nil {
		srv.Close()
		return err
	}
	eof := make(chan struct{})
	go func() { io.Copy(io.Discard, stdin); close(eof) }()
	ctx, cancel := context.WithTimeout(context.Background(), *dur)
	defer cancel()
	select {
	case <-ctx.Done():
	case <-eof:
	}
	sctx, scancel := context.WithTimeout(context.Background(), time.Second)
	defer scancel()
	if err := srv.Shutdown(sctx); err != nil && !errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	srv.Close()
	return nil
}
