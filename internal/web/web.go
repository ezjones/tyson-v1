// Package web serves the server-rendered page of the tyson hub: Loops, Log and
// Detail from one Snapshot, plus the embedded static files. It is read-only.
// The live part (page.js) hooks in through the data-* attributes.
package web

import (
	"bytes"
	"embed"
	"fmt"
	"html/template"
	"io/fs"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"time"

	"github.com/ezjones/tyson-loop/internal/api"
	"github.com/ezjones/tyson-loop/internal/model"
	"github.com/ezjones/tyson-loop/internal/monitor"
)

//go:embed page.html
var pageHTML string

//go:embed page.css page.js
var static embed.FS

var tmpl = template.Must(template.New("page").Funcs(template.FuncMap{
	"ago":   ago,
	"clock": func(ms int64) string { return time.UnixMilli(ms).Local().Format("15:04:05") },
	"q":     url.QueryEscape,
	"cost":  func(c float64) string { return fmt.Sprintf("$%.2f", c) },
}).Parse(pageHTML))

// logLimit is how many log rows the server renders; page.js takes over after.
const logLimit = 200

// group maps a state to the count that holds it.
func group(state string) string {
	switch state {
	case "needs-you", "crashed":
		return "need"
	case "done", "stopped":
		return "done"
	}
	return state // running, waiting
}

var stateRank = map[string]int{"needs-you": 0, "crashed": 1, "running": 2, "waiting": 3, "done": 4, "stopped": 5}

type counts struct{ Need, Running, Waiting, Done int }

type row struct {
	model.Loop
	Ago      string
	Selected bool
	Href     string
}

type view struct {
	Counts   counts
	Filter   string
	Repo     string
	Repos    []string
	Mode     string
	Loops    []row
	Detail   *model.LoopDetail
	DetailAt string
	Log      []model.LogEntry
	Now      int64
}

// Handler serves GET / and /static/*.
func Handler(src api.Source) http.Handler {
	mux := http.NewServeMux()
	sub, _ := fs.Sub(static, ".")
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(sub)))
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) { page(w, r, src) })
	return mux
}

func page(w http.ResponseWriter, r *http.Request, src api.Source) {
	q := r.URL.Query()
	v := view{Filter: q.Get("state"), Repo: q.Get("repo"), Mode: q.Get("mode"), Now: time.Now().UnixMilli()}
	if v.Mode != "project" {
		v.Mode = "mixed"
	}
	loops := append([]model.Loop(nil), src.Snapshot()...)
	sort.SliceStable(loops, func(i, j int) bool { return stateRank[loops[i].State] < stateRank[loops[j].State] })
	seen := map[string]bool{}
	sel := q.Get("loop")
	for _, l := range loops {
		switch group(l.State) {
		case "need":
			v.Counts.Need++
		case "running":
			v.Counts.Running++
		case "waiting":
			v.Counts.Waiting++
		case "done":
			v.Counts.Done++
		}
		if !seen[l.Repo] {
			seen[l.Repo] = true
			v.Repos = append(v.Repos, l.Repo)
		}
		if (v.Filter != "" && group(l.State) != v.Filter) || (v.Repo != "" && l.Repo != v.Repo) {
			continue
		}
		v.Loops = append(v.Loops, row{Loop: l, Ago: ago(v.Now - l.Since), Selected: l.ID == sel,
			Href: "/?" + url.Values{"loop": {l.ID}, "state": {v.Filter}, "repo": {v.Repo}, "mode": {v.Mode}}.Encode()})
	}
	sort.Strings(v.Repos)
	if sel != "" {
		step := 0
		if n, err := strconv.Atoi(q.Get("step")); err == nil && n > 0 {
			step = n
		}
		if d, ok := src.Loop(sel, step); ok {
			v.Detail = &d
		}
	}
	lf := monitor.LogFilter{Repo: v.Repo, Limit: logLimit}
	for _, e := range src.Log(lf) {
		if v.Filter != "" && !hasState(loops, e.Loop, v.Filter) {
			continue
		}
		v.Log = append(v.Log, e)
	}
	if v.Mode == "project" {
		sort.SliceStable(v.Log, func(i, j int) bool { return v.Log[i].Repo < v.Log[j].Repo })
	}
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, v); err != nil {
		http.Error(w, "render failed", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(buf.Bytes())
}

func hasState(loops []model.Loop, id, want string) bool {
	for _, l := range loops {
		if l.ID == id {
			return group(l.State) == want
		}
	}
	return false
}

// ago renders a duration in ms as 45s, 12m, 3h 05m or 2d.
func ago(ms int64) string {
	d := time.Duration(ms) * time.Millisecond
	switch {
	case d < 0:
		return "0s"
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh %02dm", int(d.Hours()), int(d.Minutes())%60)
	}
	return fmt.Sprintf("%dd", int(d.Hours()/24))
}
