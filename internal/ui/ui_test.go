package ui

import (
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// appFiles walks internal/ui/app and calls fn for every regular file with its
// slash path relative to app.
func appFiles(t *testing.T, fn func(rel string, data []byte)) {
	t.Helper()
	root := "app"
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		fn(filepath.ToSlash(rel), b)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// budget is the number of each markup-rule violation a file may still carry
// while it is being ported. Every other file has budget zero.
type budget struct{ sinks, untagged, quoted, esc, href int }

// portBudget lists files with a nonzero allowance. Each port task lowers it;
// the test fails when a count is above or below its budget.
var portBudget = map[string]budget{
	"app.js": {3, 14, 1, 8, 0}, // the prototype verbatim; Tasks 6-12 drive this to zero
}

func TestUIMarkupThroughHelper(t *testing.T) {
	seenHelper := false
	appFiles(t, func(rel string, b []byte) {
		if !strings.HasSuffix(rel, ".js") && !strings.HasSuffix(rel, ".mjs") {
			return
		}
		if strings.HasPrefix(rel, "vendor/") || strings.HasSuffix(rel, ".test.mjs") {
			return
		}
		if rel == "html.js" {
			seenHelper = true
			return
		}
		got := scanMarkup(string(b))
		if want := portBudget[rel]; got != want {
			t.Errorf("%s markup violations %+v, budget %+v (sinks, untagged, quoted, esc, href)", rel, got, want)
		}
	})
	if !seenHelper {
		t.Error("app/html.js is missing")
	}
}

func TestScanMarkup(t *testing.T) {
	cases := []struct {
		name, src string
		want      budget
	}{
		{"innerHTML", "x.innerHTML=1", budget{sinks: 1}},
		{"untagged template", "const a = `<b>${x}</b>`", budget{untagged: 1}},
		{"tagged template", "const a = html`<b>${x}</b>`", budget{}},
		{"quoted markup", "const a = '<i>'", budget{quoted: 1}},
		{"plain template", "const a = `a < b ${x}`", budget{}},
		{"untagged href", "const a = html`<a href=\"${u}\">x</a>`", budget{href: 1}},
		{"attrURL href", "const a = html`<a href=\"${attrURL(u)}\">x</a>`", budget{}},
		{"esc call", "const a = esc(x); const b = this.esc(y); const c = desc(z)", budget{esc: 1}},
		{"nested tagged in untagged host", "const a = `${xs.map(x => html`<i>${x}</i>`)}`", budget{}},
		{"comment ignored", "// x.innerHTML = '<b>'\n/* eval( */", budget{}},
	}
	for _, c := range cases {
		dir := t.TempDir()
		p := filepath.Join(dir, "f.js")
		if err := os.WriteFile(p, []byte(c.src), 0o644); err != nil {
			t.Fatal(err)
		}
		b, _ := os.ReadFile(p)
		if got := scanMarkup(string(b)); got != c.want {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
}

var urlRE = regexp.MustCompile(`https?://[^\s"'<>)]*`)

func TestUINoOutsideURLs(t *testing.T) {
	appFiles(t, func(rel string, b []byte) {
		base := filepath.Base(rel)
		if strings.HasSuffix(rel, ".test.mjs") {
			return // test inputs, never shipped to a browser as a page script
		}
		if strings.HasPrefix(rel, "vendor/") && strings.HasPrefix(base, "LICENSE") {
			return
		}
		if strings.HasPrefix(rel, "fonts/") && (base == "OFL.txt" || base == "LICENSE.txt") {
			return // license text
		}
		if strings.HasPrefix(rel, "vendor/") && strings.HasSuffix(rel, ".js") {
			return // vendored three.js: URLs in comments and doc strings, it fetches nothing
		}
		for _, m := range urlRE.FindAllString(string(b), -1) {
			// the SVG namespace names a format, it is never fetched
			if strings.HasSuffix(rel, ".svg") && m == "http://www.w3.org/2000/svg" {
				continue
			}
			// links the page builds from API data at runtime
			if strings.HasPrefix(m, "https://github.com/") && strings.HasSuffix(rel, ".js") {
				continue
			}
			t.Errorf("%s has outside URL %q", rel, m)
		}
	})
}

func get(h http.Handler, path string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, path, nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestUICSPHeader(t *testing.T) {
	h := Handler()
	for _, p := range []string{"/", "/static/main.js", "/static/icons/gate.svg"} {
		w := get(h, p)
		if w.Code != 200 {
			t.Errorf("%s = %d", p, w.Code)
			continue
		}
		csp := w.Header().Get("Content-Security-Policy")
		for _, want := range []string{"default-src 'self'", "connect-src 'self'", "script-src 'self'", "base-uri 'none'", "frame-ancestors 'none'"} {
			if !strings.Contains(csp, want) {
				t.Errorf("%s CSP %q lacks %q", p, csp, want)
			}
		}
		if w.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s lacks nosniff", p)
		}
	}
}

func TestUIServesAssets(t *testing.T) {
	h := Handler()
	cases := []struct{ path, typ, body string }{
		{"/", "text/html", "TYSON//OS"},
		{"/static/index.html", "text/html", "main.js"},
		{"/static/main.js", "text/javascript", "TYSON//OS"},
		{"/static/html.js", "text/javascript", "export"},
		{"/static/icons/gate.svg", "image/svg+xml", "<svg"},
		{"/static/vendor/three/three.module.min.js", "text/javascript", "import"},
		{"/static/fonts/fonts.css", "text/css", "@font-face"},
		{"/static/fonts/titillium-web/titillium-web-latin-400-normal.woff2", "font/woff2", "wOF2"},
	}
	for _, c := range cases {
		w := get(h, c.path)
		if w.Code != 200 {
			t.Errorf("%s = %d", c.path, w.Code)
			continue
		}
		if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, c.typ) {
			t.Errorf("%s Content-Type = %q, want %s", c.path, ct, c.typ)
		}
		if !strings.Contains(w.Body.String(), c.body) {
			t.Errorf("%s body lacks %q", c.path, c.body)
		}
	}
	if w := get(h, "/static/nope.js"); w.Code != 404 {
		t.Errorf("missing asset = %d, want 404", w.Code)
	}
	if w := get(h, "/elsewhere"); w.Code != 404 {
		t.Errorf("unknown path = %d, want 404", w.Code)
	}
}

// TestUIVendorPinned: VERSION names the vendored three.js release. The
// minified build holds only the revision (the minor number, "185" for
// 0.185.1) as REVISION, in three.core.min.js, which three.module.min.js imports.
func TestUIVendorPinned(t *testing.T) {
	v, err := os.ReadFile("app/vendor/three/VERSION")
	if err != nil {
		t.Fatal(err)
	}
	ver := strings.TrimSpace(string(v))
	m := regexp.MustCompile(`^0\.(\d+)\.\d+$`).FindStringSubmatch(ver)
	if m == nil {
		t.Fatalf("VERSION %q is not 0.<revision>.<patch>", ver)
	}
	for _, f := range []string{"three.module.min.js", "three.core.min.js"} {
		if _, err := os.Stat("app/vendor/three/" + f); err != nil {
			t.Error(err)
		}
	}
	core, _ := os.ReadFile("app/vendor/three/three.core.min.js")
	if !strings.Contains(string(core), `"`+m[1]+`"`) {
		t.Errorf("three.core.min.js lacks revision %q from VERSION %s", m[1], ver)
	}
	if _, err := os.Stat("app/vendor/three/LICENSE"); err != nil {
		t.Error(err)
	}
}

// TestUIFontsCSSResolves: every url() in fonts.css is a file, and every font
// family dir carries its OFL.txt.
func TestUIFontsCSSResolves(t *testing.T) {
	css, err := os.ReadFile("app/fonts/fonts.css")
	if err != nil {
		t.Fatal(err)
	}
	urls := regexp.MustCompile(`url\(\s*["']?([^"')]+)["']?\s*\)`).FindAllStringSubmatch(string(css), -1)
	if len(urls) == 0 {
		t.Fatal("fonts.css has no url()")
	}
	dirs := map[string]bool{}
	for _, m := range urls {
		if strings.Contains(m[1], "://") || strings.HasPrefix(m[1], "/") {
			t.Errorf("url %q is not relative", m[1])
			continue
		}
		if _, err := os.Stat(filepath.Join("app/fonts", m[1])); err != nil {
			t.Errorf("url %q: %v", m[1], err)
		}
		dirs[filepath.Dir(m[1])] = true
	}
	for d := range dirs {
		_, e1 := os.Stat(filepath.Join("app/fonts", d, "OFL.txt"))
		_, e2 := os.Stat(filepath.Join("app/fonts", d, "LICENSE.txt"))
		if e1 != nil && e2 != nil {
			t.Errorf("%s: no OFL.txt or LICENSE.txt", d)
		}
	}
	if !strings.Contains(string(css), "font-display: swap") {
		t.Error("fonts.css lacks font-display: swap")
	}
}

// TestUIFontsVendored: the faces the settings offer (Task 12) are all vendored, weight by weight, latin woff2.
func TestUIFontsVendored(t *testing.T) {
	css, err := os.ReadFile("app/fonts/fonts.css")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{
		"Michroma":  {"400"},
		"Tektur":    {"400", "600"},
		"Syncopate": {"400", "700"},
		"Iosevka":   {"200", "300", "400", "600"},
	}
	for fam, ws := range want {
		for _, w := range ws {
			re := regexp.MustCompile(`font-family:\s*"` + fam + `";[^}]*font-weight:\s*` + w + `;[^}]*url\("([^"]+\.woff2)"\)`)
			m := re.FindStringSubmatch(string(css))
			if m == nil {
				t.Errorf("fonts.css has no @font-face for %s %s", fam, w)
				continue
			}
			b, err := os.ReadFile(filepath.Join("app/fonts", m[1]))
			if err != nil || len(b) < 1000 || string(b[:4]) != "wOF2" {
				t.Errorf("%s %s: %s is not a woff2 file (%v)", fam, w, m[1], err)
			}
		}
	}
	js, err := os.ReadFile("app/app.js")
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`function loadFont\(spec\)\{[^}]*\}`).Match(js) || strings.Contains(string(js), "createElement('link')") {
		t.Error("loadFont must stay a no-op and no stylesheet link is created")
	}
}

// TestUIPhoneNav: the text nav in #bar (Task 12): present in the markup, hidden above 860 px, shown at or below.
func TestUIPhoneNav(t *testing.T) {
	idx, err := os.ReadFile("app/index.html")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?s)<header id="bar">(.*?)</header>`).FindStringSubmatch(string(idx))
	if m == nil {
		t.Fatal("no header#bar")
	}
	nav := regexp.MustCompile(`(?s)<nav id="pnav"[^>]*>(.*?)</nav>`).FindStringSubmatch(m[1])
	if nav == nil {
		t.Fatal("no nav#pnav inside #bar")
	}
	btn := regexp.MustCompile(`<button ([^>]*)>([^<]*)</button>`).FindAllStringSubmatch(nav[1], -1)
	var labels []string
	for _, b := range btn {
		labels = append(labels, b[2])
	}
	if strings.Join(labels, ",") != "Home,Work,Loops,Builds,Learning,Settings" {
		t.Errorf("pnav entries %v", labels)
	}
	for i, b := range btn {
		hook := fmt.Sprintf(`data-ws="%d"`, i+1)
		if i == 5 {
			hook = `data-act="settings"`
		}
		if !strings.Contains(b[1], hook) {
			t.Errorf("pnav %s lacks %s", labels[i], hook)
		}
	}
	css, err := os.ReadFile("app/app.css")
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`#pnav\{[^}]*display:none`).Match(css) {
		t.Error("#pnav must be display:none by default")
	}
	if !regexp.MustCompile(`@media \(max-width:860px\)\{[^@]*#pnav\{[^}]*display:flex`).Match(css) {
		t.Error("#pnav must be display:flex at max-width:860px")
	}
}

// TestUINodeTests fails, never skips, without node: the injection tests live there.
func TestUINodeTests(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatalf("node is required for the page's unit tests: %v", err)
	}
	// Node 22 takes a directory only as a cwd, so run from app/ (same tests as `node --test internal/ui/app/`).
	cmd := exec.Command(node, "--test")
	cmd.Dir = "app"
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node --test in app/ failed: %v\n%s", err, out)
	}
}

func TestUIFavicon(t *testing.T) {
	h := Handler()
	for _, p := range []string{"/favicon.ico", "/static/favicon.svg"} {
		w := get(h, p)
		if w.Code != 200 {
			t.Errorf("%s = %d, want 200", p, w.Code)
			continue
		}
		if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "image/svg+xml") {
			t.Errorf("%s Content-Type = %q", p, ct)
		}
		if !strings.Contains(w.Body.String(), "<svg") {
			t.Errorf("%s is not an svg", p)
		}
		if w.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s lacks nosniff", p)
		}
	}
	w := get(h, "/")
	if !strings.Contains(w.Body.String(), `rel="icon"`) {
		t.Error("index.html has no <link rel=icon>")
	}
}

func TestUIRedirects(t *testing.T) {
	h := Handler()
	for _, c := range []struct{ from, to string }{
		{"/?loop=rcache%2Fm3-kit%4020261114-225448", "/#/loops/rcache%2Fm3-kit@20261114-225448"},
		{"/?loop=a%20b%23c", "/#/loops/a%20b%23c"},
		{"/?view=log", "/#/log"},
		{"/os", "/"},
		{"/os/", "/"},
	} {
		w := get(h, c.from)
		if w.Code != http.StatusFound || w.Header().Get("Location") != c.to {
			t.Errorf("%s = %d %q, want 302 %q", c.from, w.Code, w.Header().Get("Location"), c.to)
		}
	}
	if w := get(h, "/?state=need"); w.Code != 200 {
		t.Errorf("/?state=need = %d, want the index", w.Code)
	}
}

func TestIndexUsesRootStaticPaths(t *testing.T) {
	w := get(Handler(), "/")
	if strings.Contains(w.Body.String(), "/os/") {
		t.Error("index.html still names /os/")
	}
	appFiles(t, func(rel string, b []byte) {
		if strings.HasPrefix(rel, "vendor/") || strings.HasSuffix(rel, ".test.mjs") {
			return
		}
		if strings.Contains(string(b), "/os/static") {
			t.Errorf("%s still names /os/static", rel)
		}
	})
}

func TestOldWebPackageGone(t *testing.T) {
	if _, err := os.Stat(filepath.Join("..", "web")); !os.IsNotExist(err) {
		t.Errorf("internal/web still exists (err %v)", err)
	}
}

func TestUIStaticDirectoriesAre404(t *testing.T) {
	h := Handler()
	for _, p := range []string{"/static/", "/static", "/static/icons/", "/static/icons", "/static/pages/", "/static/fonts/"} {
		if w := get(h, p); w.Code != 404 {
			t.Errorf("%s = %d, want 404", p, w.Code)
		}
	}
}

// TestUIFixtureNotServed: the prototype's data files never ship with the page;
// fixture data reaches it only through an injected init script in the parity run.
func TestUIFixtureNotServed(t *testing.T) {
	h := Handler()
	for _, p := range []string{"/fixture/data.js", "/static/data.js", "/static/board.js", "/static/steps.js", "/static/jobs.js"} {
		if w := get(h, p); w.Code != 404 {
			t.Errorf("%s = %d, want 404", p, w.Code)
		}
	}
	appFiles(t, func(rel string, b []byte) {
		switch filepath.Base(rel) {
		case "data.js", "board.js", "steps.js", "jobs.js":
			t.Errorf("app/%s must not exist", rel)
		}
	})
}

// TestUINoPrototypeFakes: the prototype's literal fakes (#50 §8) are gone from the page's own files.
// Each area task appends the strings it removed. (docs/design holds the prototype and is not under app/.)
func TestUINoPrototypeFakes(t *testing.T) {
	fakes := []string{
		"13 NEED YOU", "13 need you", "ask me anything", "runner2 · 1 runner on", "10*3600", "breakerToast",
		"Ruling: a ‘not a card’", "ERR 845", "twemoji", "Q.decide",
		"||'acme'",                        // Task 8: issueUrl guessed the org of a repo it could not find
		"r.switch?'on':'off'", "on:x.switch", // Task 9: the runner pill read the switch flag, not runnerState
		"function rigScene",                                                                 // Task 9: the unused rotating-cube scene (towersScene draws #rig)
		"No board snapshot in this build", "On the real board this writes the Status field", // Task 10: the fake move toast and the old empty text
		"New issues nobody has sorted", "x.l=['sorted']", // Task 10: the derived Triage list and the label the fake move invented
		"$2,429", "1,464", `gl">B+<`, "38 of 142", "A fast week with costly reviews", // Task 11: the sample grade and counters
		"const PROPS", "const LEARN", "REP_DAYS", "REP_ROLES", "const PRB", "const COMMITS", "LOG0", "LOGQ", // Task 11: the sample proposals, track, role split and day arrays
		"function typeInto", "function learnModal", "function propModal", "Two of shimmer", "Opus · reads events", // Task 11: typed thinking, the fake modals and the pass line
		"function addCss", "wght@", "Share+Tech+Mono", "'@iosevka'", "fall back until Task 12", // Task 12: the Google Fonts specs and the stylesheet loader
	}
	appFiles(t, func(rel string, b []byte) {
		if strings.HasSuffix(rel, ".test.mjs") || strings.HasPrefix(rel, "vendor/") {
			return
		}
		for _, f := range fakes {
			if strings.Contains(string(b), f) {
				t.Errorf("app/%s still contains the prototype fake %q", rel, f)
			}
		}
	})
}

// TestUIRoutesThroughRouter: app.js reads routes through router.js, writes the hash with
// history.replaceState (a pane switch is not a history entry), and the old route names are gone.
func TestUIRoutesThroughRouter(t *testing.T) {
	appFiles(t, func(rel string, b []byte) {
		src := string(b)
		switch rel {
		case "app.js":
			if !strings.Contains(src, "history.replaceState") {
				t.Error("app.js never calls history.replaceState: a pane switch must update the hash")
			}
			if !strings.Contains(src, "selectionFor") && !strings.Contains(src, "deepLink") {
				t.Error("app.js does not select by route through router.js")
			}
			for _, bad := range []string{"'#/backlog", "'#/brain", "\"#/backlog", "\"#/brain", "r.name==='backlog'", "r.name==='brain'"} {
				if strings.Contains(src, bad) {
					t.Errorf("app.js still names the old route %s", bad)
				}
			}
		case "router.js":
			for _, want := range []string{"\"work\"", "\"learning\"", "backlog", "flow", "brain"} {
				if !strings.Contains(src, want) {
					t.Errorf("router.js lacks %s", want)
				}
			}
		}
	})
}
