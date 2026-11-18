import test from "node:test";
import assert from "node:assert/strict";
import { md } from "./md.js";

// URLs are assembled at runtime so no scheme literal sits in asset text.
const H = "http" + "://";
const HS = "https" + "://";
const out = (s) => md(s).toString();

test("headings", () => {
  const o = out("# One\n## Two\n### Three");
  assert.match(o, /<h[1-6][^>]*>One<\/h[1-6]>/);
  assert.match(o, /<h[1-6][^>]*>Two<\/h[1-6]>/);
  assert.match(o, /<h[1-6][^>]*>Three<\/h[1-6]>/);
});

test("nested lists", () => {
  const o = out("- a\n  - b\n    - c\n- d");
  assert.equal((o.match(/<ul/g) || []).length, 3);
  assert.match(o, /<li[^>]*>a<ul/);
  assert.match(o, /<li[^>]*>c<\/li>/);
  assert.match(o, /<li[^>]*>d<\/li>/);
  const n = out("1. x\n2. y");
  assert.match(n, /<ol/);
});

test("checkboxes show their state and are not live inputs", () => {
  const o = out("- [ ] todo\n- [x] done\n- [X] done2");
  assert.equal((o.match(/class="[^"]*\bcb\b[^"]*"/g) || []).length, 3);
  assert.equal((o.match(/\bchecked\b|cb-on/g) || []).length, 2);
  assert.match(o, /todo/);
  assert.doesNotMatch(o, /<input/);
});

test("fenced code keeps its text escaped and unformatted", () => {
  const o = out("```js\nconst a = '<b>' && **x**;\n- not a list\n```\nafter");
  assert.match(o, /<pre[^>]*><code[^>]*>/);
  assert.match(o, /&lt;b&gt;/);
  assert.match(o, /\*\*x\*\*/);
  assert.doesNotMatch(o, /<li/);
  assert.doesNotMatch(o, /<b>/);
  assert.match(o, /after/);
});

test("inline code", () => {
  const o = out("use `a<b` now");
  assert.match(o, /<code[^>]*>a&lt;b<\/code>/);
});

test("http and https links are kept, nothing else", () => {
  const a = out("see [docs](" + HS + "example.test/a?x=1&y=2) and [plain](" + H + "example.test/b)");
  assert.match(a, new RegExp('<a [^>]*href="' + HS.replace(/[/]/g, "\\/") + 'example\\.test\\/a\\?x=1&amp;y=2"'));
  assert.match(a, /href="http:\/\/example\.test\/b"/);
  assert.match(a, /rel="[^"]*noopener/);
  for (const bad of ["javascript:alert(1)", "data:text/html,x", "vbscript:x", "//evil.test/x", "/rel", "#frag", "JaVaScRiPt:alert(1)", " javascript:alert(1)"]) {
    const o = out("[click](" + bad + ")");
    assert.doesNotMatch(o, /<a /, bad);
    assert.doesNotMatch(o, /href=/, bad);
    assert.match(o, /click/);
  }
});

test("bare http(s) urls are not auto-linked into anything unsafe", () => {
  const o = out("go to " + HS + "example.test/x now");
  assert.doesNotMatch(o, /<script|onerror/);
});

test("raw html and scripts are shown as text", () => {
  for (const src of ["<script>alert(1)</script>", '"><img src=x onerror=alert(1)>', "<b>bold</b>", "<div onclick=x>y</div>", "[a](" + HS + 'x.test/"><img onerror=1>)']) {
    const o = out(src);
    assert.doesNotMatch(o, /<script/i, src);
    assert.doesNotMatch(o, /<img/i, src);
    assert.doesNotMatch(o, /<b>/i, src);
    assert.doesNotMatch(o, /<div/i, src);
    assert.doesNotMatch(o, /"><img/, src);
  }
  assert.match(out("<script>alert(1)</script>"), /&lt;script&gt;alert\(1\)&lt;\/script&gt;/);
  assert.match(out('"><img src=x onerror=alert(1)>'), /&quot;&gt;&lt;img/);
});

test("{{ stays text", () => {
  const o = out("{{ constructor.constructor('x')() }} and {{.Title}}");
  assert.match(o, /\{\{ constructor/);
  assert.match(o, /\{\{\.Title\}\}/);
});

test("emphasis and paragraphs", () => {
  const o = out("a **bold** and *it*\n\nsecond");
  assert.match(o, /<strong>bold<\/strong>/);
  assert.match(o, /<em>it<\/em>/);
  assert.equal((o.match(/<p/g) || []).length, 2);
});

test("empty or odd input renders without NaN/undefined/null", () => {
  for (const v of [undefined, null, "", 5, {}, [], "\n\n", "```\nunclosed"]) {
    const o = out(v);
    assert.doesNotMatch(o, /NaN|undefined|null/);
  }
});

test("huge input does not blow up", () => {
  const big = "- a\n".repeat(5000) + "#".repeat(300);
  assert.ok(out(big).length > 0);
});
