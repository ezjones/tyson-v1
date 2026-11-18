// Package api serves the read-only JSON and SSE API of the tyson hub.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ezjones/tyson-loop/internal/board"
	"github.com/ezjones/tyson-loop/internal/builds"
	"github.com/ezjones/tyson-loop/internal/model"
	"github.com/ezjones/tyson-loop/internal/monitor"
)

// Source is what the API reads; *monitor.Monitor implements it.
type Source interface {
	Snapshot() []model.Loop
	Loop(id string, step int) (model.LoopDetail, bool)
	Log(monitor.LogFilter) []model.LogEntry
	Subscribe() (<-chan monitor.Event, func())
}

// BuildsSource is the CI runs the API serves; *builds.Poller implements it.
type BuildsSource interface {
	Snapshot() builds.Snapshot
	Subscribe() (<-chan struct{}, func())
}

// BoardSource is the GitHub Project items the API serves; *board.Poller
// implements it. The Subscribe channel may drop changes when its reader is
// slow; the page refetches GET /api/board then, so a drop sends nothing.
type BoardSource interface {
	Snapshot() board.Snapshot
	Subscribe() (<-chan board.Change, func())
}

// jobsSource is what a builds source offers beyond BuildsSource for the run
// detail routes; *builds.Poller implements it.
type jobsSource interface {
	Jobs(id int64) ([]builds.Job, bool)
	Runs(repo, workflow string) []builds.Run
}

// pingEvery is the SSE keep-alive interval.
var pingEvery = 15 * time.Second

// HostSet is the set of Host header values the API answers to.
type HostSet struct {
	mu      sync.RWMutex
	hosts   map[string]struct{}
	tailnet string
	port    int
}

// NewHostSet returns an empty set.
func NewHostSet() *HostSet { return &HostSet{hosts: map[string]struct{}{}} }

// Allow adds a host:port (compared case-insensitively).
func (h *HostSet) Allow(hostport string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.hosts[strings.ToLower(hostport)] = struct{}{}
}

// OK says whether host (a Host header value) is allowed.
func (h *HostSet) OK(host string) bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	_, ok := h.hosts[strings.ToLower(host)]
	return ok
}

// SetTailnet records the tailnet address that /api/health reports.
func (h *HostSet) SetTailnet(a netip.Addr) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.tailnet = a.String()
}

// SetPort records the TCP port that /api/health reports.
func (h *HostSet) SetPort(p int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.port = p
}

func (h *HostSet) tcpPort() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.port
}

func (h *HostSet) tailnetAddr() string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.tailnet
}

// Handler serves the API. The optional page handler (web.Handler) takes "/"
// and "/static/"; web imports api, so it is passed in, not imported. Every
// request still passes the Host and method checks.
func Handler(src Source, hosts *HostSet, page ...http.Handler) http.Handler {
	return HandlerWithBuilds(src, nil, hosts, page...)
}

// RunnerControl switches self-hosted runners; *builds.Controller implements it.
type RunnerControl interface {
	Do(ctx context.Context, name, action, source string) (builds.Result, error)
}

// HandlerWithBuilds is Handler plus a builds source: GET /api/builds returns
// its Snapshot and /api/events carries "builds" events. A nil bs means no
// builds: /api/builds answers an empty snapshot and the stream sends none.
func HandlerWithBuilds(src Source, bs BuildsSource, hosts *HostSet, page ...http.Handler) http.Handler {
	return HandlerFull(src, bs, nil, hosts, page...)
}

// runnerPrefix and boardMovePath are the only parts of the API that take POST.
const (
	runnerPrefix  = "/api/runners/"
	boardMovePath = "/api/board/move"
)

// writeRoutes are the mux patterns the POST gate admits.
var writeRoutes = []string{"POST " + runnerPrefix, "POST " + boardMovePath}

func isWriteRoute(pat string) bool {
	for _, w := range writeRoutes {
		if strings.HasPrefix(pat, w) {
			return true
		}
	}
	return false
}

// HandlerFull is HandlerWithBuilds plus the runner switch:
// POST /api/runners/{name}/{on|off|cancel-drain}. It is the hub's only write
// route, and with a nil rc it does not exist. Over TCP it needs
// Origin == "http://"+Host and the header X-Tyson-Action: 1 (so a page on
// another origin cannot send it, and no CORS preflight is ever approved); the
// unix socket needs neither.
func HandlerFull(src Source, bs BuildsSource, rc RunnerControl, hosts *HostSet, page ...http.Handler) http.Handler {
	return HandlerWithBoard(src, bs, rc, nil, hosts, page...)
}

// HandlerWithBoard is HandlerFull plus a board source: GET /api/board returns
// its Snapshot and /api/events carries "board" events. A nil bd means no
// boards: /api/board answers empty arrays and the stream sends none.
func HandlerWithBoard(src Source, bs BuildsSource, rc RunnerControl, bd BoardSource, hosts *HostSet, page ...http.Handler) http.Handler {
	return HandlerWithMove(src, bs, rc, bd, nil, hosts, page...)
}

// HandlerWithMove is HandlerWithBoard plus the board move, POST /api/board/move,
// which exists when bd also implements BoardMover. rn resolves a loop's repo
// directory to its GitHub owner/name for the live-loop check (nil: no check).
func HandlerWithMove(src Source, bs BuildsSource, rc RunnerControl, bd BoardSource, rn RepoNamer, hosts *HostSet, page ...http.Handler) http.Handler {
	return HandlerWithNeeds(src, bs, rc, bd, rn, nil, hosts, page...)
}

// HandlerWithNeeds is HandlerWithMove plus GET /api/needs and the SSE "needs"
// event: loops that need you and the waiting-on-you issues of every known
// repo. A nil is means no issues, only loops.
func HandlerWithNeeds(src Source, bs BuildsSource, rc RunnerControl, bd BoardSource, rn RepoNamer, is IssueSource, hosts *HostSet, page ...http.Handler) http.Handler {
	return HandlerWithBrain(src, bs, rc, bd, rn, is, nil, hosts, page...)
}

// HandlerWithBrain is HandlerWithNeeds plus GET /api/brain: commits per repo
// per day and spend per repo per day. A nil br serves empty lists.
func HandlerWithBrain(src Source, bs BuildsSource, rc RunnerControl, bd BoardSource, rn RepoNamer, is IssueSource, br BrainSource, hosts *HostSet, page ...http.Handler) http.Handler {
	nd := &needsView{src: src, bd: bd, rn: rn, is: is}
	started := time.Now()
	mux := http.NewServeMux()
	mux.HandleFunc("/api/loops", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, nonNil(src.Snapshot()))
	})
	mux.HandleFunc("/api/loops/{id...}", func(w http.ResponseWriter, r *http.Request) {
		step := 0
		if s := r.URL.Query().Get("step"); s != "" {
			n, err := strconv.Atoi(s)
			if err != nil || n < 0 {
				http.Error(w, "bad step", http.StatusBadRequest)
				return
			}
			step = n
		}
		d, ok := src.Loop(r.PathValue("id"), step)
		if !ok {
			http.NotFound(w, r)
			return
		}
		writeJSON(w, d)
	})
	mux.HandleFunc("/api/log", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		f := monitor.LogFilter{Loop: q.Get("loop"), Repo: q.Get("repo")}
		for _, p := range []struct {
			key string
			set func(int64)
		}{
			{"since", func(n int64) { f.Since = n }},
			{"limit", func(n int64) { f.Limit = int(n) }},
		} {
			if s := q.Get(p.key); s != "" {
				n, err := strconv.ParseInt(s, 10, 64)
				if err != nil || n < 0 {
					http.Error(w, "bad "+p.key, http.StatusBadRequest)
					return
				}
				p.set(n)
			}
		}
		writeJSON(w, nonNil(src.Log(f)))
	})
	if len(page) > 0 && page[0] != nil {
		mux.Handle("/", page[0])
	}
	if rc != nil {
		mux.HandleFunc("POST "+runnerPrefix+"{name}/{action}", func(w http.ResponseWriter, r *http.Request) {
			serveRunnerAction(w, r, rc)
		})
	}
	if bm, ok := bd.(BoardMover); ok && bm != nil {
		mux.HandleFunc("POST "+boardMovePath, func(w http.ResponseWriter, r *http.Request) {
			serveMove(w, r, src, bd, bm, rn)
		})
	}
	mux.HandleFunc("GET /api/needs", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, nd.compute(r.Context())) })
	mux.HandleFunc("GET /api/brain", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, brainSnap(r.Context(), br)) })
	mux.HandleFunc("GET /api/board", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, boardSnap(bd)) })
	mux.HandleFunc("/api/builds", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, buildsSnap(bs)) })
	mux.HandleFunc("GET /api/builds/runs", func(w http.ResponseWriter, r *http.Request) {
		out := []builds.Run{}
		if js, ok := bs.(jobsSource); ok && bs != nil {
			q := r.URL.Query()
			if got := js.Runs(q.Get("repo"), q.Get("workflow")); got != nil {
				out = got
			}
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("GET /api/builds/{id}/jobs", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		js, ok := bs.(jobsSource)
		if err != nil || !ok || bs == nil {
			http.NotFound(w, r)
			return
		}
		jobs, known := js.Jobs(id)
		if !known {
			http.NotFound(w, r)
			return
		}
		if jobs == nil {
			jobs = []builds.Job{}
		}
		writeJSON(w, jobs)
	})
	mux.HandleFunc("/api/events", func(w http.ResponseWriter, r *http.Request) { serveSSE(w, r, src, bs, bd, nd) })
	mux.HandleFunc("/api/health", func(w http.ResponseWriter, r *http.Request) {
		loops := src.Snapshot()
		repos := map[string]struct{}{}
		for _, l := range loops {
			repos[l.Repo] = struct{}{}
		}
		body := map[string]any{
			"ok": true, "repos": len(repos), "loops": len(loops),
			"up":      time.Since(started).Round(time.Second).String(),
			"tailnet": hosts.tailnetAddr(),
		}
		if p := hosts.tcpPort(); p > 0 {
			body["port"] = p
		}
		writeJSON(w, body)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !onUnixSocket(r.Context()) && !hosts.OK(r.Host) {
			http.Error(w, "misdirected request", http.StatusMisdirectedRequest)
			return
		}
		if r.Method == http.MethodPost {
			if _, pat := mux.Handler(r); isWriteRoute(pat) {
				mux.ServeHTTP(w, r)
				return
			}
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "read-only", http.StatusMethodNotAllowed)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

// writeSource applies the write gate: over TCP the request needs Origin ==
// "http://"+Host and X-Tyson-Action: 1, the unix socket needs neither. It
// answers 403 itself and returns "" when the gate refuses.
func writeSource(w http.ResponseWriter, r *http.Request) string {
	if onUnixSocket(r.Context()) {
		return "unix socket"
	}
	origin := r.Header.Get("Origin")
	if origin == "" || origin != "http://"+r.Host || r.Header.Get("X-Tyson-Action") != "1" {
		http.Error(w, "forbidden", http.StatusForbidden)
		return ""
	}
	return "tcp " + r.RemoteAddr + " origin " + origin
}

func serveRunnerAction(w http.ResponseWriter, r *http.Request, rc RunnerControl) {
	source := writeSource(w, r)
	if source == "" {
		return
	}
	res, err := rc.Do(r.Context(), r.PathValue("name"), r.PathValue("action"), source)
	switch {
	case errors.Is(err, builds.ErrUnknownRunner), errors.Is(err, builds.ErrUnknownAction):
		http.NotFound(w, r)
	case errors.Is(err, builds.ErrBusy):
		writeJSONStatus(w, http.StatusConflict, builds.Result{Runner: r.PathValue("name"), Err: err.Error()})
	case err != nil:
		http.Error(w, err.Error(), http.StatusInternalServerError)
	default:
		writeJSON(w, res)
	}
}

// unixKey marks requests that arrived on the hub's unix socket. Only the
// server's ConnContext sets it; nothing a client sends can. The socket is
// 0600 in a 0700 dir, so a browser cannot reach it and the DNS-rebinding
// Host check does not apply.
type unixKey struct{}

func onUnixSocket(ctx context.Context) bool { v, _ := ctx.Value(unixKey{}).(bool); return v }

func buildsSnap(bs BuildsSource) builds.Snapshot {
	if bs == nil {
		return builds.Snapshot{Active: []builds.Run{}, History: []builds.Run{}, Runners: []builds.RunnerInfo{}}
	}
	return bs.Snapshot()
}

func boardSnap(bd BoardSource) board.Snapshot {
	var s board.Snapshot
	if bd != nil {
		s = bd.Snapshot()
	}
	s.Boards = nonNil(s.Boards)
	s.Items = nonNil(s.Items)
	return s
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

func writeJSON(w http.ResponseWriter, v any) { writeJSONStatus(w, http.StatusOK, v) }

func writeJSONStatus(w http.ResponseWriter, code int, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	w.Write(b)
}

func serveSSE(w http.ResponseWriter, r *http.Request, src Source, bs BuildsSource, bd BoardSource, nd *needsView) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	ch, cancel := src.Subscribe()
	defer cancel()
	var bch <-chan struct{} // nil blocks forever: no builds, no events
	if bs != nil {
		var bcancel func()
		bch, bcancel = bs.Subscribe()
		defer bcancel()
	}
	var dch <-chan board.Change // nil blocks forever: no boards, no events
	if bd != nil {
		var dcancel func()
		dch, dcancel = bd.Subscribe()
		defer dcancel()
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	fl.Flush()
	tick := time.NewTicker(pingEvery)
	defer tick.Stop()
	ntick := time.NewTicker(needsEvery)
	defer ntick.Stop()
	lastNeeds := ""
	for {
		select {
		case <-r.Context().Done():
			return
		case <-tick.C:
			fmt.Fprint(w, ": ping\n\n")
		case <-ntick.C:
			b, err := json.Marshal(nd.compute(r.Context()))
			if err != nil || string(b) == lastNeeds {
				continue
			}
			lastNeeds = string(b)
			fmt.Fprintf(w, "event: needs\ndata: %s\n\n", b)
		case <-bch:
			b, err := json.Marshal(map[string]any{"loop": "", "data": bs.Snapshot()})
			if err != nil {
				continue
			}
			fmt.Fprintf(w, "event: builds\ndata: %s\n\n", b)
		case c, ok := <-dch:
			if !ok {
				dch = nil
				continue
			}
			b, err := json.Marshal(map[string]any{"loop": "", "data": map[string]any{
				"board": c.Board, "items": nonNil(c.Items), "removed": nonNil(c.Removed)}})
			if err != nil {
				continue
			}
			fmt.Fprintf(w, "event: board\ndata: %s\n\n", b)
		case ev, ok := <-ch:
			if !ok {
				return
			}
			b, err := json.Marshal(map[string]any{"loop": ev.Loop, "data": ev.Data})
			if err != nil {
				continue
			}
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Type, b)
		}
		fl.Flush()
	}
}
