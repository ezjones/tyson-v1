package web

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/ezjones/tyson-loop/internal/model"
)

const modIcons = "../../herdr/desktop/mods/tyson-loops/icons"

var tagRe = regexp.MustCompile(`(?s)<[^>]*>`)

// textNodes returns the visible text of an HTML fragment, one trimmed entry per text node.
func textNodes(frag string) []string {
	var out []string
	for _, s := range strings.Split(tagRe.ReplaceAllString(frag, "\n"), "\n") {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// rowOf returns the <li> of the loop with that id.
func rowOf(t *testing.T, body, id string) string {
	t.Helper()
	i := strings.Index(body, `data-loop="`+id+`"`)
	if i < 0 {
		t.Fatalf("no row for %s", id)
	}
	i = strings.LastIndex(body[:i], "<li")
	return between(t, body[i:], "<li", "</li>")
}

// between returns the part of s from the first start to the next end.
func between(t *testing.T, s, start, end string) string {
	t.Helper()
	i := strings.Index(s, start)
	if i < 0 {
		t.Fatalf("no %q in page", start)
	}
	s = s[i:]
	if j := strings.Index(s, end); j > 0 {
		s = s[:j]
	}
	return s
}

func rowFixture() []model.Loop {
	now := time.Now().UnixMilli()
	return []model.Loop{
		{ID: "example/alpha#7", Repo: "example/alpha", Scope: "observe", State: "running", Item: "#7", Title: "Add the thing", Step: 3, Phase: "gate", Since: now - 60000,
			Stage: &model.Stage{Icon: "gate", Who: "gate", Doing: "go test ./...", Working: true}},
		{ID: "example/gamma#9", Repo: "example/gamma", Scope: "all", State: "crashed", Item: "#9", Title: "Broken run", Step: 4, Phase: "stopped early", Note: "exit 137 after step 4", Since: now - 3600000},
		{ID: "example/delta#4", Repo: "example/delta", Scope: "core", State: "done", Item: "#4", Title: "Finished work", Step: 2, Phase: "ready to land", Since: now - 7200000},
	}
}

func TestRowNoDoubledLabels(t *testing.T) {
	_, body, _ := fetch(t, Handler(&fakeSrc{loops: rowFixture()}), "/")
	icons := map[string]bool{}
	for _, n := range []string{"stop", "land", "gate", "alert", "pause", "ring", "done", "you", "hourglass", "coordinator", "implementer", "reviewer", "compare", "external", "restart", "play"} {
		icons[n] = true
	}
	for _, c := range []struct{ id, state string }{{"example/gamma#9", "crashed"}, {"example/delta#4", "done"}, {"example/alpha#7", "running"}} {
		row := rowOf(t, body, c.id)
		nodes := textNodes(row)
		text := strings.Join(nodes, " ")
		if n := len(regexp.MustCompile(`\b` + c.state + `\b`).FindAllString(text, -1)); n > 1 {
			t.Errorf("%s: state word %q appears %d times in %q", c.id, c.state, n, text)
		}
		if strings.Contains(text, "gate gate") {
			t.Errorf("%s: doubled label in %q", c.id, text)
		}
		for _, n := range nodes {
			if icons[n] && c.id != "example/alpha#7" {
				t.Errorf("%s: icon file name %q printed as text in %q", c.id, n, text)
			}
		}
		if !strings.Contains(row, "<svg") && !strings.Contains(row, `ic-`) {
			t.Errorf("%s: no icon element", c.id)
		}
	}
	// the gate row prints "gate" exactly once as a word (the chip); its icon is not text
	text := strings.Join(textNodes(rowOf(t, body, "example/alpha#7")), " ")
	if n := len(regexp.MustCompile(`\bgate\b`).FindAllString(text, -1)); n != 1 {
		t.Errorf("gate row prints gate %d times: %q", n, text)
	}
	done := strings.Join(textNodes(rowOf(t, body, "example/delta#4")), " ")
	if !strings.Contains(done, "ready to land") {
		t.Errorf("done row lacks its chip: %q", done)
	}
	if !strings.Contains(done, "step 2") {
		t.Errorf("row lacks the step line: %q", done)
	}
}

func TestNoteOnlyInDetail(t *testing.T) {
	h := Handler(&fakeSrc{loops: rowFixture()})
	const note = "exit 137 after step 4"
	_, body, _ := fetch(t, h, "/")
	if list := between(t, body, `<section id="loops"`, "</section>"); strings.Contains(list, note) {
		t.Error("the note is printed in the loop list")
	}
	_, open, _ := fetch(t, h, "/?loop=example/gamma%239")
	if list := between(t, open, `<section id="loops"`, "</section>"); strings.Contains(list, note) {
		t.Error("the note is printed in the loop list with the loop open")
	}
	if d := between(t, open, `<section id="detail"`, "</section>"); !strings.Contains(d, note) {
		t.Error("the note is missing from the detail")
	}
}

func TestIconsServed(t *testing.T) {
	h := Handler(&fakeSrc{})
	names := []string{"alert", "compare", "coordinator", "done", "external", "gate", "hourglass", "implementer", "land", "pause", "play", "restart", "reviewer", "ring", "stop", "you"}
	for _, n := range names {
		code, body, hdr := fetch(t, h, "/static/icons/"+n+".svg")
		if code != 200 || !strings.HasPrefix(hdr.Get("Content-Type"), "image/svg+xml") {
			t.Errorf("%s.svg: %d %q", n, code, hdr.Get("Content-Type"))
		}
		if !strings.Contains(body, "<svg") {
			t.Errorf("%s.svg is not an svg", n)
		}
	}
}

func TestIconsMatchMod(t *testing.T) {
	mod, err := os.ReadDir(modIcons)
	if err != nil {
		t.Fatal(err)
	}
	ours, err := os.ReadDir("icons")
	if err != nil {
		t.Fatal(err)
	}
	if len(mod) != len(ours) {
		t.Errorf("mod has %d icons, web has %d", len(mod), len(ours))
	}
	for _, e := range mod {
		a, _ := os.ReadFile(filepath.Join(modIcons, e.Name()))
		b, err := os.ReadFile(filepath.Join("icons", e.Name()))
		if err != nil {
			t.Errorf("web lacks %s", e.Name())
		} else if !bytes.Equal(a, b) {
			t.Errorf("%s differs from the mod's", e.Name())
		}
	}
}

func TestHeaderCounts(t *testing.T) {
	now := time.Now().UnixMilli()
	loops := append(rowFixture(),
		model.Loop{ID: "example/beta#2", Repo: "example/beta", Scope: "core", State: "needs-you", Item: "#2", Title: "Pick", Ask: "which?", Since: now},
		model.Loop{ID: "example/beta#3", Repo: "example/beta", Scope: "x", State: "waiting", Item: "#3", Title: "Wait", Since: now},
		model.Loop{ID: "example/beta#5", Repo: "example/beta", Scope: "y", State: "stopped", Item: "#5", Title: "Stopped one", Since: now},
	)
	_, body, _ := fetch(t, Handler(&fakeSrc{loops: loops}), "/")
	top := between(t, body, `<header`, "</header>")
	for filter, want := range map[string]string{"need": "1", "running": "1", "waiting": "1", "crashed": "1", "done": "2"} {
		m := regexp.MustCompile(`data-filter="` + filter + `"[^>]*>\s*<b>(\d+)</b>`).FindStringSubmatch(top)
		if m == nil {
			t.Errorf("no %s filter link with a count", filter)
		} else if m[1] != want {
			t.Errorf("%s count %s, want %s", filter, m[1], want)
		}
	}
	text := strings.Join(textNodes(top), " ")
	for _, want := range []string{"need you", "crashed", "hub:", "4 repos", "6 loops", "Loops", "Log"} {
		if !strings.Contains(text, want) {
			t.Errorf("header lacks %q in %q", want, text)
		}
	}
	// the crashed link filters to crashed loops only
	_, f, _ := fetch(t, Handler(&fakeSrc{loops: loops}), "/?state=crashed")
	list := between(t, f, `<section id="loops"`, "</section>")
	if !strings.Contains(list, "Broken run") || strings.Contains(list, "Pick") {
		t.Error("state=crashed filter wrong")
	}
}

func TestTabsAndBackLink(t *testing.T) {
	h := Handler(&fakeSrc{loops: rowFixture()})
	_, body, _ := fetch(t, h, "/")
	if !strings.Contains(body, `href="/?view=log`) || !strings.Contains(body, `class="tab on"`) {
		t.Error("Loops/Log tabs missing")
	}
	if strings.Contains(body, `class="back"`) {
		t.Error("back link without an open loop")
	}
	_, open, _ := fetch(t, h, "/?loop=example/gamma%239")
	if !strings.Contains(open, `class="back"`) || !strings.Contains(open, "has-detail") {
		t.Error("open loop lacks the back link or the single-column marker")
	}
	_, css, _ := fetch(t, h, "/static/page.css")
	for _, want := range []string{"monospace", "--bg", "--panel", "--border", "--text", "--dim", "--state-stopped", "--state-waiting", "max-width: 899px", "text-overflow: ellipsis"} {
		if !strings.Contains(css, want) {
			t.Errorf("css lacks %q", want)
		}
	}
}
