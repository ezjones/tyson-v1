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
	h := Handler(&fakeSrc{loops: loopsFixture()}, nil)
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
  insertBefore(c, ref) { const i = this.children.indexOf(ref); this.children.splice(i < 0 ? this.children.length : i, 0, c); return c; }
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
const byId = { "#log .log": ol, "#log": scroller, "#newlines": pill };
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

func TestBuildsJS(t *testing.T) {
	runNode(t, `
assert.ok(T && T.renderBuilds && T.buildWhen, "page.js exposes no builds hooks");
const ul = new Node("ul"), runners = new Node("span"), err = new Node("span");
byId["#builds ul.builds"] = ul; byId["#builds .runners"] = runners; byId["#builds .builds-err"] = err;
const now = Date.now();
const mk = (id, state, runner, url) => ({ id, repo: "bw", workflow: "CI", title: "t", branch: "main", state, url, runner, created: now - 300000, started: now - 240000, updated: now - 60000 });
T.renderBuilds({ active: [mk(1, "running", "fw", "https://x/1"), mk(2, "queued", "", "http://x/2")],
  history: [mk(3, "ok", "runner2", "https://x/3"), mk(4, "failed", "fw", "javascript:alert(1)"), mk(5, "stopped", "fw", "")],
  runners: [{ name: "fw", online: true, busy: true }, { name: "p", online: true }, { name: "o", online: false }], err: "boom" });
assert.strictEqual(ul.children.length, 5);
const want = [["build-running", "ic-ring"], ["build-queued", "ic-pause"], ["build-ok", "ic-done"], ["build-failed", "ic-alert"], ["build-stopped", "ic-stop"]];
ul.children.forEach((li, i) => {
  assert.strictEqual(li.className, "build " + want[i][0]);
  assert.strictEqual(li.children[0].className, "ic " + want[i][1]);
  assert.strictEqual(String(li.getAttribute("data-run")), String(i + 1));
});
const link = (li) => li.children[2];
assert.strictEqual(link(ul.children[0]).tag, "a");
assert.strictEqual(link(ul.children[0]).href, "https://x/1");
assert.strictEqual(link(ul.children[0]).target, "_blank");
assert.strictEqual(link(ul.children[0]).rel, "noopener noreferrer");
assert.strictEqual(link(ul.children[0]).children[0].className, "ic ic-external");
assert.strictEqual(link(ul.children[3]).tag, "span", "javascript: url became a link");
assert.strictEqual(link(ul.children[4]).tag, "span");
assert.ok(ul.children[0].getAttribute("data-since"), "running row does not tick");
assert.strictEqual(ul.children[2].getAttribute("data-since"), null);
assert.strictEqual(ul.children[1].children[5].textContent, "\u2014", "empty runner");
assert.strictEqual(ul.children[1].children[6].textContent, "queued 5m");
assert.strictEqual(ul.children[2].children[6].textContent, "3m \u00b7 1m ago");
assert.deepStrictEqual(runners.children.map((c) => c.className), ["rchip runner-busy", "rchip runner-idle", "rchip runner-offline"]);
assert.strictEqual(runners.children[0].children[0].className, "ic ic-ring");
assert.strictEqual(err.textContent, "boom"); assert.strictEqual(err.hidden, false);
T.renderBuilds({ active: [], history: [], runners: [], err: "" });
assert.strictEqual(ul.children.length, 1); assert.strictEqual(ul.children[0].textContent, "No builds");
assert.strictEqual(err.hidden, true);
`)
}

func TestRunnerSwitchJS(t *testing.T) {
	runNode(t, `
const ul = new Node("ul"), runners = new Node("span");
byId["#builds ul.builds"] = ul; byId["#builds .runners"] = runners;
T.renderBuilds({ active: [], history: [], err: "", runners: [
  { name: "on1", online: true, switch: true },
  { name: "off1", online: false, switch: true },
  { name: "drain1", online: true, busy: true, switch: true, draining: true },
  { name: "pend1", online: true, switch: true, pending: true },
  { name: "err1", online: false, switch: true, err: "ssh: <boom>" },
  { name: "plain", online: true } ] });
const c = runners.children, btn = (i) => c[i].children.find((x) => x.tag === "button");
assert.deepStrictEqual(c.map((x) => x.className), ["rchip runner-idle", "rchip runner-offline", "rchip runner-draining", "rchip runner-idle", "rchip runner-offline", "rchip runner-idle"]);
assert.strictEqual(btn(0).textContent, "Off"); assert.strictEqual(btn(0).getAttribute("data-action"), "off");
assert.strictEqual(btn(0).getAttribute("data-runner"), "on1"); assert.strictEqual(btn(0).getAttribute("type"), "button");
assert.strictEqual(btn(1).textContent, "On"); assert.strictEqual(btn(1).getAttribute("data-action"), "on");
assert.strictEqual(btn(2).textContent, "Keep on"); assert.strictEqual(btn(2).getAttribute("data-action"), "cancel-drain");
assert.ok(c[2].textContent.includes("off after this job"));
assert.strictEqual(c[3].children[0].className, "ic ic-ring"); assert.strictEqual(btn(3).disabled, true);
assert.strictEqual(btn(0).disabled, undefined);
const e = c[4].children.find((x) => x.className === "rerr");
assert.strictEqual(e.textContent, "ssh: <boom>"); assert.strictEqual(e.getAttribute("title"), "ssh: <boom>");
assert.strictEqual(btn(5), undefined); assert.strictEqual(c[5].children.length, 2);

// click: method, URL, header
const calls = []; let confirms = [], answer = true;
sandbox.confirm = (m) => { confirms.push(m); return answer; };
sandbox.fetch = (u, o) => { calls.push([u, o]); return Promise.resolve({ ok: true }); };
(async () => {
  const b = { disabled: false, a: { "data-runner": "a b", "data-action": "on" }, getAttribute(k) { return this.a[k]; } };
  await T.switchRunner(b);
  assert.strictEqual(calls[0][0], "/api/runners/a%20b/on"); assert.strictEqual(calls[0][1].method, "POST");
  assert.strictEqual(calls[0][1].headers["X-Tyson-Action"], "1"); assert.strictEqual(confirms.length, 0, "On asked to confirm");
  b.a["data-action"] = "off"; answer = false; await T.switchRunner(b);
  assert.strictEqual(calls.filter((x) => x[0].endsWith("/off")).length, 0, "cancelled confirm still sent"); assert.strictEqual(confirms[0], "Turn a b off as a runner?");
  assert.strictEqual(b.disabled, false);
  answer = true; await T.switchRunner(b);
  assert.ok(calls.some((x) => x[0] === "/api/runners/a%20b/off"));
  // failure shows the answer's err on the chip
  const chip = new Node("span"), kept = new Node("button"); chip.appendChild(kept);
  b.closest = () => chip; chip.querySelector = () => null;
  sandbox.fetch = () => Promise.resolve({ ok: false, status: 409, statusText: "Conflict", json: () => Promise.resolve({ err: "busy now" }) });
  await T.switchRunner(b);
  const re = chip.children.find((x) => x.className === "rerr"); assert.ok(re, "no error on the chip"); assert.strictEqual(re.textContent, "busy now");
  assert.strictEqual(b.disabled, false);
})().catch((e) => { console.error(e); process.exit(1); });
`)
}
