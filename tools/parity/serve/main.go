// Command serve is the parity run's server: two listeners on 127.0.0.1 ephemeral ports.
// "page" is the real hub page through ui.Handler(); "proto" is the committed prototype from
// -proto, with its four data files served empty (the run injects the data). It prints one JSON
// line {"page":"http://127.0.0.1:P","proto":"http://127.0.0.1:Q"} and exits when stdin closes.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/ezjones/tyson-loop/internal/api"
	"github.com/ezjones/tyson-loop/internal/ui"
)

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "parity serve:", err)
		os.Exit(1)
	}
}

func listen() (net.Listener, error) { return net.Listen("tcp4", "127.0.0.1:0") }

func run(args []string, stdin io.Reader, out io.Writer) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	protoDir := fs.String("proto", "docs/design/tyson-os", "directory holding the prototype's index.html and app.js")
	fontsDir := fs.String("fonts", "internal/ui/app/fonts", "fonts served to the prototype under /__fonts/ (skipped when missing)")
	mode := fs.String("mode", "fixture", "fixture: the page alone (the run injects the data); live: the page on api.HandlerWithBrain over in-memory sources")
	dataDir := fs.String("data", "", "live mode: directory holding the prototype's data.js, board.js, steps.js and jobs.js")
	empty := fs.Bool("empty", false, "live mode: every source is empty")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *mode != "fixture" && *mode != "live" {
		return fmt.Errorf("-mode must be fixture or live, not %q", *mode)
	}
	if *mode == "live" && *dataDir == "" && !*empty {
		return fmt.Errorf("-mode live needs -data <dir> (or -empty)")
	}
	pl, err := listen()
	if err != nil {
		return err
	}
	defer pl.Close()
	ql, err := listen()
	if err != nil {
		return err
	}
	defer ql.Close()
	var pageHandler http.Handler = ui.Handler()
	if *mode == "live" {
		app, err := os.ReadFile(filepath.Join(*protoDir, "app.js"))
		if err != nil && !*empty {
			return err
		}
		st, err := newStub(*dataDir, string(app), *empty)
		if err != nil {
			return err
		}
		hosts := api.NewHostSet()
		hosts.Allow(pl.Addr().String())
		hosts.SetPort(pl.Addr().(*net.TCPAddr).Port)
		pageHandler = stubEndpoints(st, api.HandlerWithBrain(st, buildsSrc{st}, nil, boardSrc{st}, nil, nil, st, hosts, ui.Handler()))
	}
	pageSrv := &http.Server{Handler: pageHandler}
	protoSrv := &http.Server{Handler: protoHandler(*protoDir, *fontsDir)}
	go pageSrv.Serve(pl)
	go protoSrv.Serve(ql)
	defer pageSrv.Close()
	defer protoSrv.Close()
	line, _ := json.Marshal(map[string]string{"page": "http://" + pl.Addr().String(), "proto": "http://" + ql.Addr().String()})
	if _, err := fmt.Fprintf(out, "%s\n", line); err != nil {
		return err
	}
	io.Copy(io.Discard, stdin) // returns when the parent closes stdin
	return nil
}

func protoHandler(dir, fontsDir string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.NotFound(w, r)
			return
		}
		p := r.URL.Path
		switch p {
		case "/", "/index.html":
			serveFile(w, r, filepath.Join(dir, "index.html"), "text/html; charset=utf-8")
		case "/app.js":
			serveFile(w, r, filepath.Join(dir, "app.js"), "text/javascript; charset=utf-8")
		case "/data.js", "/board.js", "/steps.js", "/jobs.js":
			w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		default:
			if rest, ok := strings.CutPrefix(p, "/__fonts/"); ok && rest != "" && !strings.HasSuffix(rest, "/") {
				clean := path.Clean("/" + rest)
				serveFile(w, r, filepath.Join(fontsDir, filepath.FromSlash(clean)), "")
				return
			}
			http.NotFound(w, r)
		}
	})
}

func serveFile(w http.ResponseWriter, r *http.Request, name, ctype string) {
	fi, err := os.Stat(name)
	if err != nil || fi.IsDir() {
		http.NotFound(w, r)
		return
	}
	if ctype != "" {
		w.Header().Set("Content-Type", ctype)
	}
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeFile(w, r, name)
}
