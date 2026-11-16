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
	"strings"
	"time"

	"github.com/ezjones/tyson-loop/internal/api"
	"github.com/ezjones/tyson-loop/internal/model"
	"github.com/ezjones/tyson-loop/internal/monitor"
)

//go:embed page.html
var pageHTML string

//go:embed page.css page.js icons
var static embed.FS

var tmpl = template.Must(template.New("page").Funcs(template.FuncMap{
	"ago":   ago,
	"clock": func(ms int64) string { return time.UnixMilli(ms).Local().Format("15:04:05") },
	"q":     url.QueryEscape,
	"cost":  func(c float64) string { return fmt.Sprintf("$%.2f", c) },

	"shortModel": shortModel,
	"stepGlyph":  stepGlyph,
	"agentGlyph": agentGlyph,
	"agentIcon":  agentIcon,
	"mood":       mood,
	"toolClass":  toolClass,
	"kindIs":     func(k, want string) bool { return k == want },
}).Parse(pageHTML))

// logLimit is how many log rows the server renders; page.js takes over after.
const logLimit = 200

// group maps a state to the count that holds it.
func group(state string) string {
	switch state {
	case "needs-you":
		return "need"
	case "done", "stopped":
		return "done"
	}
	return state // running, waiting
}

var stateRank = map[string]int{"needs-you": 0, "crashed": 1, "running": 2, "waiting": 3, "done": 4, "stopped": 5}

type counts struct{ Need, Running, Waiting, Crashed, Done int }

type row struct {
	model.Loop
	Ago        string
	Selected   bool
	Href       string
	StateIcon  string // icon file name (without .svg) for the state
	StageIcon  string
	StageLabel string
	StageClass string // role-<who> while that agent works, else tone-<colour>
	Doing      string // what line 2 says after "step N"
	ItemURL    string // the GitHub issue, http(s) only, or ""
}

// detailView is the open loop plus what the template needs of its shown step.
type detailView struct {
	model.LoopDetail
	StateIcon string
	Cur       model.Step
	Live      bool
	DoneN     int // accepted bullets
}

type view struct {
	Counts   counts
	Filter   string
	Repo     string
	Repos    []string
	Mode     string
	Loops    []row
	Detail   *detailView
	DetailAt string
	Log      []model.LogEntry
	Now      int64
	Log_     bool // the Log tab is open
	NRepos   int
	NLoops   int
	Builds   buildsView
}

// Link builds a page URL that keeps the current view, filters and mode, with
// the given key/value pairs overriding (empty value drops the key).
func (v view) Link(kv ...string) string {
	p := map[string]string{"state": v.Filter, "repo": v.Repo}
	if v.Log_ {
		p["view"] = "log"
	}
	if v.Mode == "project" {
		p["mode"] = "project"
	}
	for i := 0; i+1 < len(kv); i += 2 {
		p[kv[i]] = kv[i+1]
	}
	if p["mode"] == "mixed" {
		delete(p, "mode")
	}
	var parts []string
	for _, k := range []string{"view", "state", "repo", "mode", "loop", "step"} {
		if p[k] != "" {
			parts = append(parts, k+"="+url.QueryEscape(p[k]))
		}
	}
	if len(parts) == 0 {
		return "/"
	}
	return "/?" + strings.Join(parts, "&")
}

var knownIcons = map[string]bool{"coordinator": true, "implementer": true, "reviewer": true, "gate": true, "compare": true,
	"you": true, "hourglass": true, "land": true, "stop": true, "alert": true}
var knownRoles = map[string]bool{"coordinator": true, "implementer": true, "reviewer": true, "gate": true, "compare": true}

// stateIcon is the one icon that stands for a state in a row.
func stateIcon(state string) string {
	switch state {
	case "running":
		return "ring"
	case "needs-you", "crashed":
		return "alert"
	case "waiting":
		return "pause"
	case "done":
		return "done"
	}
	return "stop"
}

// stage mirrors the herdr mod's stage(): the chip (icon, label, colour class)
// and the line-2 text. The note never appears here; crashed shows its phase.
func stage(l model.Loop) (icon, label, class, doing string) {
	tone := map[string]string{"needs-you": "tone-blocked", "crashed": "tone-blocked", "waiting": "tone-wait", "done": "tone-done"}[l.State]
	if tone == "" {
		tone = "tone-dim"
	}
	if st := l.Stage; st != nil {
		icon = st.Icon
		if !knownIcons[icon] {
			icon = "coordinator"
		}
		class = tone
		if st.Working {
			class = "role-muted"
			if knownRoles[st.Who] {
				class = "role-" + st.Who
			}
		}
		return icon, st.Who, class, st.Doing
	}
	switch l.State {
	case "needs-you":
		return "you", "you", tone, l.Phase
	case "waiting":
		d := l.Phase
		if l.Wait != "" {
			d = l.Phase + " · " + l.Wait
		}
		return "hourglass", "idle", tone, d
	case "done":
		return "land", "ready to land", tone, l.Phase
	case "crashed":
		return "alert", "crashed", tone, l.Phase
	case "stopped":
		return "stop", "stopped", tone, l.Phase
	}
	return "coordinator", "coordinator", "role-coordinator", l.Phase
}

// itemURL is the GitHub issue of an item such as "repo#12" (the mod's rule:
// owner ezjones unless the ref names owner/repo), or "" when it has no number.
func itemURL(l model.Loop) string {
	name, num, ok := strings.Cut(l.Item, "#")
	if !ok || num == "" {
		return ""
	}
	if _, err := strconv.Atoi(num); err != nil {
		return ""
	}
	if name == "" {
		name = l.Repo
	}
	if !strings.Contains(name, "/") {
		name = "acme/" + name
	}
	return "https://github.com/" + name + "/issues/" + num
}

// Handler serves GET / and /static/*.
func Handler(src api.Source, bs api.BuildsSource) http.Handler {
	mux := http.NewServeMux()
	sub, _ := fs.Sub(static, ".")
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(sub)))
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) { page(w, r, src, bs) })
	return mux
}

func page(w http.ResponseWriter, r *http.Request, src api.Source, bs api.BuildsSource) {
	q := r.URL.Query()
	v := view{Filter: q.Get("state"), Repo: q.Get("repo"), Mode: q.Get("mode"), Now: time.Now().UnixMilli()}
	v.Log_ = q.Get("view") == "log"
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
		case "crashed":
			v.Counts.Crashed++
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
		r := row{Loop: l, Ago: ago(v.Now - l.Since), Selected: l.ID == sel, Href: v.Link("loop", l.ID),
			StateIcon: stateIcon(l.State), ItemURL: itemURL(l)}
		r.StageIcon, r.StageLabel, r.StageClass, r.Doing = stage(l)
		v.Loops = append(v.Loops, r)
	}
	v.NLoops, v.NRepos = len(loops), len(v.Repos)
	if bs != nil {
		v.Builds = newBuildsView(bs.Snapshot(), v.Now)
	}
	sort.Strings(v.Repos)
	if sel != "" {
		step := 0
		if n, err := strconv.Atoi(q.Get("step")); err == nil && n > 0 {
			step = n
		}
		if d, ok := src.Loop(sel, step); ok {
			v.Detail = newDetail(d)
		}
	}
	lf := monitor.LogFilter{Repo: v.Repo, Limit: logLimit}
	for _, e := range src.Log(lf) {
		if v.Filter != "" && !hasState(loops, e.Loop, v.Filter) {
			continue
		}
		v.Log = append(v.Log, e)
	}
	sort.SliceStable(v.Log, func(i, j int) bool { return v.Log[i].At < v.Log[j].At }) // oldest first, newest at the bottom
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

func newDetail(d model.LoopDetail) *detailView {
	dv := &detailView{LoopDetail: d, StateIcon: stateIcon(d.State)}
	dv.Cur = model.Step{N: d.Step, Item: d.Item, What: d.Title, End: "live"} // a loop with no steps yet
	if n := len(d.Steps); n > 0 {
		dv.Cur = d.Steps[n-1]
		for _, s := range d.Steps {
			if s.N == d.StepN {
				dv.Cur = s
			}
		}
	}
	dv.Live = dv.Cur.End == "live"
	for _, c := range d.Issue.Accept {
		if c.Done {
			dv.DoneN++
		}
	}
	sort.SliceStable(dv.Feed, func(i, j int) bool { return dv.Feed[i].Time.Before(dv.Feed[j].Time) })
	return dv
}

var families = []string{"sonnet", "opus", "haiku", "fable"}

// shortModel is the mod's: claude-sonnet-5-5 becomes sonnet, anything else is cut to 8 characters.
func shortModel(name string) string {
	for _, f := range families {
		if strings.HasPrefix(name, "claude-"+f) {
			return f
		}
	}
	if r := []rune(name); len(r) > 8 {
		return string(r[:8])
	}
	return name
}

// stepGlyph is a step's result as one glyph, for the chips.
func stepGlyph(end string) string {
	if g, ok := map[string]string{"ok": "✓", "sidelined": "✗", "waits": "!", "waiting": "…", "live": "●", "cut": "✂", "blocked": "■"}[end]; ok {
		return g
	}
	return "·"
}

// agentGlyph is an agent's state as one glyph; a working agent shows a ring icon instead (empty here).
func agentGlyph(st string) string {
	if g, ok := map[string]string{"done": "✓", "failed": "✗", "waiting": "◔", "queued": "○"}[st]; ok {
		return g
	}
	if st == "working" {
		return ""
	}
	return "·"
}

func agentIcon(who string) string {
	if knownRoles[who] {
		return who
	}
	return "coordinator"
}

// mood colours a "say" line: bad news red, good news green, else plain.
func mood(text string) string {
	for _, w := range []string{"BLOCKED", "FAILED", "CHANGES REQUIRED"} {
		if strings.Contains(text, w) {
			return "bad"
		}
	}
	for _, w := range []string{"CONTINUE", "GATE OK", "passed"} {
		if strings.Contains(text, w) {
			return "good"
		}
	}
	return ""
}

func toolClass(kind string) string {
	switch kind {
	case "Bash":
		return "tool-bash"
	case "Read", "Grep":
		return "tool-read"
	case "Edit", "Write":
		return "tool-edit"
	case "Agent":
		return "tool-agent"
	}
	return ""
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
