package web

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestPageJSNoInnerHTML(t *testing.T) {
	b, err := os.ReadFile("page.js")
	if err != nil {
		t.Fatal(err)
	}
	js := string(b)
	for _, bad := range []string{"innerHTML", "outerHTML", "insertAdjacentHTML", "document.write", "eval(", "new Function"} {
		if strings.Contains(js, bad) {
			t.Errorf("page.js uses %s", bad)
		}
	}
	for _, want := range []string{"textContent", "/api/events", "/api/loops/", "encodeURIComponent", "?step=", "2000"} {
		if !strings.Contains(js, want) {
			t.Errorf("page.js lacks %q", want)
		}
	}
}

func TestPageJSServedAndLinked(t *testing.T) {
	h := Handler(&fakeSrc{loops: loopsFixture()})
	code, js, hdr := fetch(t, h, "/static/page.js")
	if code != 200 || !strings.Contains(hdr.Get("Content-Type"), "javascript") || js == "" {
		t.Fatalf("page.js: %d %q", code, hdr.Get("Content-Type"))
	}
	_, body, _ := fetch(t, h, "/")
	if !regexp.MustCompile(`<script\s+[^>]*src="/static/page\.js"`).MatchString(body) {
		t.Error("page.html has no script tag with src=/static/page.js")
	}
}

func TestPageJSSyntax(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	if out, err := exec.Command(node, "--check", "page.js").CombinedOutput(); err != nil {
		t.Fatalf("node --check: %v\n%s", err, out)
	}
}

// runNode loads page.js under node with a minimal fake DOM and runs script
// against the test hook (T) that page.js exposes when __TYSON_TEST__ is set.
func runNode(t *testing.T, script string) {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	dir := t.TempDir()
	harness := `
const fs = require("fs"), vm = require("vm");
class Node {
  constructor(tag) { this.tag = tag; this.children = []; this.className = ""; this.attrs = {}; this.handlers = {}; this._text = ""; this.hidden = false; this.scrollTop = 0; }
  get firstChild() { return this.children[0] || null; }
  appendChild(c) { this.children.push(c); return c; }
  removeChild(c) { this.children = this.children.filter((x) => x !== c); return c; }
  setAttribute(k, v) { this.attrs[k] = v; }
  getAttribute(k) { return this.attrs[k] ?? null; }
  addEventListener(k, f) { this.handlers[k] = f; }
  querySelector() { return null; }
  querySelectorAll() { return []; }
  set textContent(v) { this._text = String(v); this.children = []; }
  get textContent() { return this._text + this.children.map((c) => c.textContent).join(""); }
  get classList() { const n = this; return { add(c) { n.className += " " + c; }, remove() {}, toggle() {}, contains() { return false; } }; }
}
const ol = new Node("ol"), scroller = new Node("div"), pill = new Node("button");
pill.hidden = true;
Object.defineProperty(scroller, "scrollHeight", { get() { return ol.children.length * 20; } });
scroller.clientHeight = 100;
const byId = { "#log .log": ol, ".pane.left": scroller, "#newlines": pill };
const sandbox = {
  __TYSON_TEST__: true, console, URLSearchParams, Date, Math, String, Number, JSON, parseInt, setInterval() {},
  location: { search: "?view=log" },
  history: { replaceState() {} },
  fetch: () => Promise.reject(new Error("no network")),
  document: { querySelector: (s) => byId[s] || null, querySelectorAll: () => [], createElement: (t) => new Node(t),
    createTextNode: (s) => { const n = new Node("#text"); n._text = s; return n; }, addEventListener() {}, body: new Node("body") },
};
sandbox.window = sandbox;
vm.createContext(sandbox);
vm.runInContext(fs.readFileSync("page.js", "utf8"), sandbox);
const T = sandbox.__tyson, assert = require("assert");
` + script
	f := filepath.Join(dir, "h.js")
	if err := os.WriteFile(f, []byte(harness), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(node, f)
	cmd.Dir = "." // page.js is read relative to the package dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
}

func TestPageJSShortModel(t *testing.T) {
	runNode(t, `
assert.ok(T && typeof T.shortModel === "function", "page.js exposes no shortModel");
const sm = T.shortModel;
assert.strictEqual(sm("claude-sonnet-5-5"), "sonnet");
assert.strictEqual(sm("claude-opus-4-1"), "opus");
assert.strictEqual(sm("claude-haiku-5"), "haiku");
assert.strictEqual(sm("claude-fable-1"), "fable");
assert.strictEqual(sm(""), "");
assert.strictEqual(sm(undefined), "");
assert.strictEqual(sm("short"), "short");
assert.strictEqual(sm("some-long-model-name"), "some-lon");
`)
}

func TestPageJSFollowsLog(t *testing.T) {
	runNode(t, `
assert.ok(T && T.addLog && T.scrollLogToEnd && T.onLogScroll, "page.js exposes no log hooks");
const entry = (i) => ({ at: 1000 + i, loop: "a#1", step: 1, repo: "a", who: "coordinator", kind: "say", text: "line " + i });
const end = () => scroller.scrollHeight - scroller.clientHeight;
for (let i = 0; i < 12; i++) ol.appendChild(new Node("li"));
T.scrollLogToEnd();
assert.strictEqual(scroller.scrollTop, end(), "not at the end on load");
T.addLog(entry(1)); T.addLog(entry(2));
assert.strictEqual(scroller.scrollTop, end(), "did not follow while at the bottom");
assert.strictEqual(pill.hidden, true, "pill shown while following");
scroller.scrollTop = 0; T.onLogScroll();
T.addLog(entry(3));
assert.strictEqual(scroller.scrollTop, 0, "jumped after the user scrolled up");
assert.strictEqual(pill.hidden, false, "no new-lines pill after scrolling up");
pill.handlers.click({ preventDefault() {} });
assert.strictEqual(scroller.scrollTop, end(), "pill did not jump to the end");
assert.strictEqual(pill.hidden, true, "pill stays after the jump");
`)
}

func TestShortScopeJS(t *testing.T) {
	runNode(t, `
assert.ok(T && typeof T.shortScope === "function", "page.js exposes no shortScope");
const ss = T.shortScope;
assert.strictEqual(ss("plan-x"), "plan-x");
assert.strictEqual(ss("mediakit#354 mediakit#353 mediakit#188"), "mediakit#354 +2");
assert.strictEqual(ss(""), "");
assert.strictEqual(ss(undefined), "");
`)
}
