package web

import (
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/ezjones/tyson-loop/internal/model"
	"github.com/ezjones/tyson-loop/internal/monitor"
)

type fakeSrc struct {
	loops []model.Loop
	feed  []model.FeedLine
	log   []model.LogEntry
}

func (f *fakeSrc) Snapshot() []model.Loop { return f.loops }
func (f *fakeSrc) Loop(id string, step int) (model.LoopDetail, bool) {
	for _, l := range f.loops {
		if l.ID == id {
			return model.LoopDetail{
				Loop:   l,
				Issue:  model.Issue{Ref: l.Item, Title: l.Title, URL: "https://github.com/example/repo/issues/7", Status: "In progress", Labels: []string{"bug"}, Accept: []model.Criterion{{Done: true, Text: "first bullet"}, {Text: "second bullet"}}},
				Agents: []model.Agent{{Who: "implementer", Model: "sonnet", State: "working", Doing: "editing", Tools: 3}},
				Feed:   f.feed,
				StepN:  l.Step,
			}, true
		}
	}
	return model.LoopDetail{}, false
}
func (f *fakeSrc) Log(monitor.LogFilter) []model.LogEntry { return f.log }
func (f *fakeSrc) Subscribe() (<-chan monitor.Event, func()) {
	return make(chan monitor.Event), func() {}
}

func loopsFixture() []model.Loop {
	now := time.Now().UnixMilli()
	return []model.Loop{
		{ID: "example/alpha#7", Repo: "example/alpha", Scope: "observe", State: "running", Item: "#7", Title: "Add the thing", Step: 3, Since: now - 60000,
			Stage: &model.Stage{Icon: "implementer", Who: "implementer", Doing: "writing tests", Working: true}},
		{ID: "example/beta#2", Repo: "example/beta", Scope: "core", State: "needs-you", Item: "#2", Title: "Pick a name", Step: 1, Ask: "which name?", Since: now - 600000,
			Stage: &model.Stage{Icon: "implementer", Who: "implementer", Doing: "asking"}},
		{ID: "example/gamma#9", Repo: "example/gamma", Scope: "all", State: "crashed", Item: "#9", Title: "Broken run", Step: 4, Note: "exit 137 after step 4", Since: now - 3600000},
	}
}

func fetch(t *testing.T, h http.Handler, path string) (int, string, http.Header) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
	b, _ := io.ReadAll(rec.Body)
	return rec.Code, string(b), rec.Header()
}

func TestPageRendersLoops(t *testing.T) {
	h := Handler(&fakeSrc{loops: loopsFixture()}, nil)
	code, body, hdr := fetch(t, h, "/")
	if code != 200 || !strings.HasPrefix(hdr.Get("Content-Type"), "text/html") {
		t.Fatalf("status %d type %q", code, hdr.Get("Content-Type"))
	}
	for _, want := range []string{"role-implementer", "state-needs-you", "state-running", "example/alpha", "Add the thing", "step 3", "writing tests", `/static/page.css`, `data-loop="example/alpha#7"`} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	// needs-you first
	if strings.Index(body, "example/beta") > strings.Index(body, "example/alpha") {
		t.Error("needs-you loop is not listed before the running one")
	}
	if c, _, _ := fetch(t, h, "/nope"); c != 404 {
		t.Errorf("unknown path: %d", c)
	}
}

func TestPageShowsNoSecret(t *testing.T) {
	src := &fakeSrc{loops: loopsFixture(), feed: []model.FeedLine{
		{Time: time.Now(), Who: "implementer", Kind: "read", Text: "cat ‹redacted: .dev.vars›"},
		{Time: time.Now(), Who: "implementer", Kind: "say", Text: `<script>alert(1)</script>`},
	}, log: []model.LogEntry{{At: 1, Loop: "example/alpha#7", Repo: "example/alpha", Who: "implementer", Kind: "say", Text: `<img src=x onerror=alert(2)>`}}}
	_, body, _ := fetch(t, Handler(src, nil), "/?loop=example/alpha%237")
	if !strings.Contains(body, "‹redacted: .dev.vars›") {
		t.Error("redaction marker missing from the page")
	}
	if strings.Contains(body, "<script>alert") || strings.Contains(body, "<img src=x") {
		t.Error("feed text is not escaped")
	}
	if !strings.Contains(body, "&lt;script&gt;alert(1)&lt;/script&gt;") {
		t.Error("escaped script text missing")
	}
	if !strings.Contains(body, "first bullet") || !strings.Contains(body, "issues/7") {
		t.Error("detail issue card missing")
	}
}

var scriptTag = regexp.MustCompile(`(?is)<script\b([^>]*)>(.*?)</script>`)

func TestStaticNoInlineStyle(t *testing.T) {
	src := &fakeSrc{loops: loopsFixture(), feed: []model.FeedLine{{Time: time.Now(), Who: "gate", Kind: "say", Text: "x"}}}
	h := Handler(src, nil)
	_, body, _ := fetch(t, h, "/?loop=example/alpha%237")
	if regexp.MustCompile(`(?i)\sstyle\s*=`).MatchString(body) || strings.Contains(strings.ToLower(body), "<style") {
		t.Error("inline style in page")
	}
	for _, m := range scriptTag.FindAllStringSubmatch(body, -1) {
		if strings.TrimSpace(m[2]) != "" {
			t.Errorf("inline script body: %q", m[2])
		}
	}
	if regexp.MustCompile(`(?i)\son[a-z]+\s*=`).MatchString(body) {
		t.Error("inline event handler in page")
	}
	code, css, hdr := fetch(t, h, "/static/page.css")
	if code != 200 || !strings.HasPrefix(hdr.Get("Content-Type"), "text/css") {
		t.Fatalf("css: %d %q", code, hdr.Get("Content-Type"))
	}
	for _, want := range []string{"--role-implementer", "--role-coordinator", "--role-reviewer", "--role-gate", "--role-compare", "--state-running", "--state-needs-you", "--state-crashed", "max-width: 899px"} {
		if !strings.Contains(css, want) {
			t.Errorf("css lacks %q", want)
		}
	}
	if c, _, _ := fetch(t, h, "/static/missing.css"); c != 404 {
		t.Errorf("missing static: %d", c)
	}
}

func TestCrashedRow(t *testing.T) {
	_, body, _ := fetch(t, Handler(&fakeSrc{loops: loopsFixture()}, nil), "/")
	i := strings.Index(body, `data-loop="example/gamma#9"`)
	if i < 0 {
		t.Fatal("crashed loop has no row")
	}
	row := body[i:]
	if j := strings.Index(row, "</li>"); j > 0 {
		row = row[:j]
	}
	for _, want := range []string{"state-crashed", "crashed", "Broken run"} {
		if !strings.Contains(row, want) {
			t.Errorf("crashed row lacks %q", want)
		}
	}
	if strings.Contains(row, "state-running") {
		t.Error("crashed row styled as running")
	}
	// crashed has no stage; the row must still render
	if strings.Contains(row, "%!") || strings.Contains(row, "<nil>") {
		t.Error("template artefact in crashed row")
	}
	if strings.Contains(row, "exit 137 after step 4") {
		t.Error("the note is in the row; it belongs to the detail only")
	}
	// crashed has its own count and filter; the need-you filter holds needs-you only
	_, f, _ := fetch(t, Handler(&fakeSrc{loops: loopsFixture()}, nil), "/?state=crashed")
	if !strings.Contains(f, "Broken run") || strings.Contains(f, "Add the thing") || strings.Contains(f, "Pick a name") {
		t.Error("state=crashed filter wrong")
	}
	_, f, _ = fetch(t, Handler(&fakeSrc{loops: loopsFixture()}, nil), "/?state=need")
	if !strings.Contains(f, "Pick a name") || strings.Contains(f, "Broken run") {
		t.Error("state=need filter wrong")
	}
}

// detailSrc serves a loop with steps, agents (one with a full model id) and a feed.
type detailSrc struct{ fakeSrc }

func (d *detailSrc) Loop(id string, step int) (model.LoopDetail, bool) {
	det, ok := d.fakeSrc.Loop(id, step)
	if !ok {
		return det, ok
	}
	det.Loop.Steps = []model.Step{
		{N: 1, Item: "alpha#6", What: "Earlier task", End: "ok", Mins: 18, Cost: 1.26},
		{N: 3, Item: "alpha#7", What: "Add the thing", End: "live", Mins: 2, Cost: 0.18},
	}
	det.Agents = []model.Agent{
		{Who: "implementer", Model: "claude-sonnet-5-5", State: "working", Doing: "editing page.js", Mins: 2, Tools: 6, Cost: 0.18},
		{Who: "gate", State: "done", Doing: "go test ./...", Mins: 1, Kind: "process"},
	}
	det.StepN = 3
	det.Issue.Last = model.Last{When: "2h", Who: "acme", Text: "looks good"}
	return det, true
}

func TestDetailHasStepChipsAndAgents(t *testing.T) {
	loops := loopsFixture()
	loops[0].Note = "line one of the note"
	loops[0].Run, loops[0].Up, loops[0].Cost = "20261114-1", "19m", 1.44
	feed := []model.FeedLine{
		{Time: time.Date(2026, 11, 14, 22, 12, 48, 0, time.Local), Who: "coordinator", Kind: "Bash", Text: "git status"},
		{Time: time.Date(2026, 11, 14, 22, 13, 6, 0, time.Local), Who: "coordinator", Kind: "say", Text: "the last line"},
	}
	h := Handler(&detailSrc{fakeSrc{loops: loops, feed: feed}}, nil)
	_, body, _ := fetch(t, h, "/?loop=example/alpha%237")
	d := between(t, body, `<section id="detail"`, "</section>")
	flat := regexp.MustCompile(`<[^>]*>`).ReplaceAllString(d, " ")
	flat = strings.Join(strings.Fields(flat), " ")
	for _, want := range []string{
		"run 20261114-1", "up 19m", "step 3", "$1.44 this run", // run line
		"✓ #1 alpha#6 18m · $1.26", // chip: glyph, number, item, mins, cost
		"INSIDE THIS STEP", "last comment 2h · ezjones: looks good",
		"implementer sonnet editing page.js 2m · 6 tools · $0.18", // short model, doing, stats
		"gate process go test ./... 1m",                           // a process row
		"22:12:48 coordinator Bash git status",                    // a feed line with its tool
		"22:13:06 coordinator the last line",                      // a say line has no tool column
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("detail lacks %q in:\n%s", want, flat)
		}
	}
	if strings.Contains(flat, "claude-sonnet-5-5") {
		t.Error("the long model id is shown, not the short name")
	}
	for _, cls := range []string{`class="note`, `class="chip`, `class="agent`, `class="line`} {
		if !strings.Contains(d, cls) {
			t.Errorf("detail has no element with %s", cls)
		}
	}
	if strings.Index(flat, "git status") > strings.Index(flat, "the last line") {
		t.Error("feed is not oldest first")
	}
}

func TestLogOrderOldestFirst(t *testing.T) {
	log := []model.LogEntry{ // deliberately newest first: the page must still print oldest first
		{At: 3000, Loop: "example/alpha#7", Repo: "example/alpha", Who: "coordinator", Kind: "say", Text: "third line"},
		{At: 1000, Loop: "example/alpha#7", Repo: "example/alpha", Who: "coordinator", Kind: "say", Text: "first line"},
		{At: 2000, Loop: "example/alpha#7", Repo: "example/alpha", Who: "coordinator", Kind: "say", Text: "second line"},
	}
	h := Handler(&fakeSrc{loops: loopsFixture(), log: log}, nil)
	_, body, _ := fetch(t, h, "/?view=log")
	l := between(t, body, `<section id="log"`, "</section>")
	a, b, c := strings.Index(l, "first line"), strings.Index(l, "second line"), strings.Index(l, "third line")
	if a < 0 || !(a < b && b < c) {
		t.Errorf("log is not oldest first: %d %d %d", a, b, c)
	}
	if !strings.Contains(body, `id="newlines"`) {
		t.Error("page has no new-lines pill")
	}
}

func flatText(s string) string {
	return strings.Join(strings.Fields(regexp.MustCompile(`<[^>]*>`).ReplaceAllString(s, " ")), " ")
}

func TestWebRowProgress(t *testing.T) {
	loops := loopsFixture()
	loops[0].Progress = &model.Progress{Plan: "site-chat", Done: 1, Total: 98}
	_, body, _ := fetch(t, Handler(&fakeSrc{loops: loops}, nil), "/?loop=example/alpha%237")
	row := flatText(between(t, body, `data-loop="example/alpha#7" data-state`, "</li>"))
	if !strings.Contains(row, "observe 1/98") {
		t.Errorf("row lacks progress after the scope: %q", row)
	}
	other := flatText(between(t, body, `data-loop="example/beta#2" data-state`, "</li>"))
	if regexp.MustCompile(`\d+/\d+`).MatchString(other) {
		t.Errorf("a loop without progress shows a count: %q", other)
	}
	d := flatText(between(t, body, `<section id="detail"`, "</section>"))
	if !strings.Contains(d, "plan site-chat · 1/98 tasks") {
		t.Errorf("detail lacks the plan progress: %q", d)
	}
}

func TestAcceptCountHiddenWhenEmpty(t *testing.T) {
	src := &emptyAccept{}
	src.loops = loopsFixture()
	_, body, _ := fetch(t, Handler(src, nil), "/?loop=example/alpha%237")
	d := flatText(between(t, body, `<section id="detail"`, "</section>"))
	if strings.Contains(d, "0/0 done") {
		t.Errorf("empty acceptance count shown: %q", d)
	}
	_, body, _ = fetch(t, Handler(&fakeSrc{loops: loopsFixture()}, nil), "/?loop=example/alpha%237")
	if d := flatText(between(t, body, `<section id="detail"`, "</section>")); !strings.Contains(d, "1/2 done") {
		t.Errorf("acceptance count missing when there are bullets: %q", d)
	}
}

type emptyAccept struct{ fakeSrc }

func (e *emptyAccept) Loop(id string, step int) (model.LoopDetail, bool) {
	d, ok := e.fakeSrc.Loop(id, step)
	d.Issue.Accept = nil
	return d, ok
}
