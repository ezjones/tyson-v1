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
	h := Handler(&fakeSrc{loops: loopsFixture()})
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
	_, body, _ := fetch(t, Handler(src), "/?loop=example/alpha%237")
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
	h := Handler(src)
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
	_, body, _ := fetch(t, Handler(&fakeSrc{loops: loopsFixture()}), "/")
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
	_, f, _ := fetch(t, Handler(&fakeSrc{loops: loopsFixture()}), "/?state=crashed")
	if !strings.Contains(f, "Broken run") || strings.Contains(f, "Add the thing") || strings.Contains(f, "Pick a name") {
		t.Error("state=crashed filter wrong")
	}
	_, f, _ = fetch(t, Handler(&fakeSrc{loops: loopsFixture()}), "/?state=need")
	if !strings.Contains(f, "Pick a name") || strings.Contains(f, "Broken run") {
		t.Error("state=need filter wrong")
	}
}
