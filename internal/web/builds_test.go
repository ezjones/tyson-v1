package web

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/ezjones/tyson-loop/internal/builds"
)

type fakeBuilds struct{ snap builds.Snapshot }

func (f fakeBuilds) Snapshot() builds.Snapshot            { return f.snap }
func (f fakeBuilds) Subscribe() (<-chan struct{}, func()) { return make(chan struct{}), func() {} }

func buildsFixture() builds.Snapshot {
	now := time.Now().UnixMilli()
	mk := func(id int64, state, runner, url string) builds.Run {
		return builds.Run{ID: id, Org: "o", Repo: "betaweb", Workflow: "CI " + state, Title: "title " + state, Branch: "main",
			State: state, URL: url, Runner: runner, Created: now - 300000, Started: now - 240000, Updated: now - 60000}
	}
	return builds.Snapshot{
		Active: []builds.Run{mk(1, "running", "fw", "https://github.com/o/r/actions/runs/1"), mk(2, "queued", "", "http://github.com/o/r/actions/runs/2")},
		History: []builds.Run{mk(3, "ok", "runner2", "https://github.com/o/r/actions/runs/3"), mk(4, "failed", "fw", "javascript:alert(1)"),
			mk(5, "stopped", "fw", "https://github.com/o/r/actions/runs/5")},
		Runners: []builds.RunnerInfo{{Name: "fw", Online: true, Busy: true}, {Name: "runner2", Online: true}, {Name: "old", Online: false}},
		Err:     "gh: rate limited <b>",
	}
}

func buildRowOf(t *testing.T, body string, id string) string {
	t.Helper()
	i := strings.Index(body, `data-run="`+id+`"`)
	if i < 0 {
		t.Fatalf("no build row %s", id)
	}
	i = strings.LastIndex(body[:i], "<li")
	return between(t, body[i:], "<li", "</li>")
}

func TestBuildsPanelRenders(t *testing.T) {
	_, body, _ := fetch(t, Handler(&fakeSrc{}, fakeBuilds{buildsFixture()}), "/")
	panel := between(t, body, `<section id="builds"`, "</section>")
	if strings.Index(body, `id="builds"`) < strings.Index(body, `id="log"`) {
		t.Error("builds is not after loops and log")
	}
	for id, c := range map[string]struct{ icon, class string }{
		"1": {"ic-ring", "build-running"}, "2": {"ic-pause", "build-queued"}, "3": {"ic-done", "build-ok"},
		"4": {"ic-alert", "build-failed"}, "5": {"ic-stop", "build-stopped"},
	} {
		row := buildRowOf(t, panel, id)
		if !strings.Contains(row, `class="build `+c.class+`"`) || !strings.Contains(row, `class="ic `+c.icon+`"`) {
			t.Errorf("row %s lacks %s / %s: %s", id, c.class, c.icon, row)
		}
	}
	// order: active first, then history
	if strings.Index(panel, `data-run="2"`) > strings.Index(panel, `data-run="3"`) {
		t.Error("active rows do not come first")
	}
	r1 := buildRowOf(t, panel, "1")
	if !regexp.MustCompile(`<a class="gh wf" href="https://github.com/o/r/actions/runs/1" target="_blank" rel="noopener noreferrer">CI running<span class="ic ic-external"`).MatchString(r1) {
		t.Errorf("workflow is not a safe external link: %s", r1)
	}
	if !strings.Contains(r1, `data-since=`) || !strings.Contains(r1, `>fw</span>`) {
		t.Errorf("running row lacks data-since or runner: %s", r1)
	}
	if r2 := buildRowOf(t, panel, "2"); !strings.Contains(r2, "queued 5m") || !strings.Contains(r2, "—") {
		t.Errorf("queued row: %s", r2)
	}
	if r3 := buildRowOf(t, panel, "3"); !strings.Contains(r3, "3m · 1m ago") || strings.Contains(r3, "data-since") {
		t.Errorf("finished row time: %s", r3)
	}
	if r4 := buildRowOf(t, panel, "4"); strings.Contains(r4, "<a ") || strings.Contains(r4, "javascript") {
		t.Errorf("non-http url became a link: %s", r4)
	}
	for _, want := range []string{"runner-busy", "runner-idle", "runner-offline", ">old<", ">offline<", "builds-err", `title="gh: rate limited &lt;b&gt;"`} {
		if !strings.Contains(panel, want) {
			t.Errorf("panel lacks %q", want)
		}
	}
	if strings.Contains(panel, "<b>") && strings.Contains(panel, "rate limited <b>") {
		t.Error("error text not escaped")
	}
}

func TestBuildsPanelEmpty(t *testing.T) {
	for _, bs := range []*fakeBuilds{nil, {}} {
		var src = Handler(&fakeSrc{}, nil)
		if bs != nil {
			src = Handler(&fakeSrc{}, *bs)
		}
		_, body, _ := fetch(t, src, "/")
		panel := between(t, body, `<section id="builds"`, "</section>")
		if !strings.Contains(panel, "No builds") || !strings.Contains(panel, `builds-err" hidden`) {
			t.Errorf("empty panel: %s", panel)
		}
	}
}

func TestBuildsLayoutCSS(t *testing.T) {
	_, css, _ := fetch(t, Handler(&fakeSrc{}, nil), "/static/page.css")
	for _, want := range []string{"--build-ok", ".build-ok > .ic", ".pane.left > .panel", "flex: 1 1 0"} {
		if !strings.Contains(css, want) {
			t.Errorf("css lacks %q", want)
		}
	}
}

func TestRunnerSwitchChips(t *testing.T) {
	snap := builds.Snapshot{Runners: []builds.RunnerInfo{
		{Name: "on1", Online: true, Switch: true},
		{Name: "off1", Online: false, Switch: true},
		{Name: "drain1", Online: true, Busy: true, Switch: true, Draining: true},
		{Name: "pend1", Online: true, Switch: true, Pending: true},
		{Name: "err1", Online: false, Switch: true, Err: "ssh: <boom>"},
		{Name: "plain", Online: true},
	}}
	_, body, _ := fetch(t, Handler(&fakeSrc{}, fakeBuilds{snap}), "/")
	panel := between(t, body, `<section id="builds"`, "</section>")
	chip := func(name string) string {
		i := strings.Index(panel, `<span class="rname">`+name+`</span>`)
		if i < 0 {
			t.Fatalf("no chip %s", name)
		}
		i = strings.LastIndex(panel[:i], `<span class="rchip`)
		return between(t, panel[i:], `<span class="rchip`, "</button></span>")
	}
	btn := func(name, action, label string) string {
		return `<button type="button" class="rsw" data-runner="` + name + `" data-action="` + action + `"`
	}
	if c := chip("on1"); !strings.Contains(c, btn("on1", "off", "Off")) || !strings.Contains(c, ">Off") || !strings.Contains(c, "runner-idle") {
		t.Errorf("online: %s", c)
	}
	if c := chip("off1"); !strings.Contains(c, btn("off1", "on", "On")) || !strings.Contains(c, ">On") || !strings.Contains(c, "runner-offline") {
		t.Errorf("offline: %s", c)
	}
	c := chip("drain1")
	if !strings.Contains(c, "runner-draining") || !strings.Contains(c, "off after this job") || !strings.Contains(c, btn("drain1", "cancel-drain", "")) || !strings.Contains(c, ">Keep on") {
		t.Errorf("draining: %s", c)
	}
	c = chip("pend1")
	if !strings.Contains(c, "ic-ring") || !strings.Contains(c, " disabled>") {
		t.Errorf("pending: %s", c)
	}
	c = chip("err1")
	if !strings.Contains(c, `class="rerr" title="ssh: &lt;boom&gt;">ssh: &lt;boom&gt;<`) {
		t.Errorf("err: %s", c)
	}
	i := strings.Index(panel, `<span class="rname">plain</span>`)
	plain := panel[i : i+strings.Index(panel[i:], "</span></span>")]
	if strings.Contains(plain, "button") || strings.Contains(plain, "rerr") {
		t.Errorf("no-switch chip changed: %s", plain)
	}
}
