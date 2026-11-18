import test from "node:test";
import assert from "node:assert/strict";
import { html, raw, attrURL, mount, ICONS } from "./html.js";

const evil = [
  "<script>alert(1)</script>",
  '"><img src=x onerror=alert(1)>',
  "{{ .Secret }}",
  "a & b 'c' `d`",
];

test("text context escapes", () => {
  for (const e of evil) {
    const s = String(html`<p>${e}</p>`);
    assert.ok(!s.includes("<script"), s);
    assert.ok(!s.includes("<img"), s);
    assert.match(s, /^<p>[^<>]*<\/p>$/, s);
  }
  assert.ok(String(html`<p>${"{{ x }}"}</p>`).includes("{{ x }}"));
});

test("attribute context escapes", () => {
  for (const e of evil) {
    const s = String(html`<a title="${e}">x</a>`);
    assert.match(s, /^<a title="[^"<>]*">x<\/a>$/, s);
  }
});

test("arrays are joined and nested Tpl is not double escaped", () => {
  const s = String(html`<ul>${["a", "<b>"].map((x) => html`<li>${x}</li>`)}</ul>`);
  assert.equal(s, "<ul><li>a</li><li>&lt;b&gt;</li></ul>");
  assert.equal(String(html`${["<", ">"]}`), "&lt;&gt;");
});

test("null and undefined render as nothing", () => {
  assert.equal(String(html`<p>${null}${undefined}</p>`), "<p></p>");
});

test("attrURL keeps http, https, # and / only", () => {
  assert.equal(attrURL("https://github.com/a/b/issues/1"), "https://github.com/a/b/issues/1");
  assert.equal(attrURL("http://x.test/"), "http://x.test/");
  assert.equal(attrURL("#/loops"), "#/loops");
  assert.equal(attrURL("/static/a.js"), "/static/a.js");
  for (const bad of [
    "javascript:alert(1)", " JavaScript:alert(1)", "java\tscript:alert(1)",
    "data:text/html,<script>", "vbscript:x", "//evil.test/x", "/\\evil.test", "", "mailto:a@b", "file:///etc/passwd",
  ]) {
    assert.equal(attrURL(bad), "#", bad);
  }
  assert.equal(attrURL(undefined), "#");
  assert.equal(attrURL(null), "#");
});

test("raw only serves icon-set names", () => {
  assert.ok(ICONS.includes("gate"));
  assert.ok(String(raw("gate")).length > 0);
  for (const bad of ["nope", "../x", "gate/../x", "<script>", "", undefined]) {
    assert.throws(() => raw(bad), bad);
  }
  assert.ok(String(html`<i>${raw("gate")}</i>`).includes("gate"));
});

test("mount sets the element's markup from a Tpl", () => {
  const el = { innerHTML: "" };
  mount(el, html`<b>${"<x>"}</b>`);
  assert.equal(el.innerHTML, "<b>&lt;x&gt;</b>");
  assert.throws(() => mount(el, "<b>raw string</b>"));
});

// Task 6: mountAppend is the only insertAdjacentHTML in the page.
import * as HTML from "./html.js";

test("mountAppend inserts an html`` template at the given position, escaped like mount", () => {
  assert.equal(typeof HTML.mountAppend, "function", "html.js must export mountAppend(el, tpl, where)");
  const calls = [];
  const el = { insertAdjacentHTML: (where, s) => calls.push([where, s]) };
  HTML.mountAppend(el, HTML.html`<b>${"<x>"}</b>`, "beforeend");
  assert.deepEqual(calls, [["beforeend", "<b>&lt;x&gt;</b>"]]);
});

test("mountAppend refuses a plain string and an unknown position", () => {
  assert.equal(typeof HTML.mountAppend, "function");
  const el = { insertAdjacentHTML: () => assert.fail("must not insert") };
  assert.throws(() => HTML.mountAppend(el, "<b>x</b>", "beforeend"));
  assert.throws(() => HTML.mountAppend(el, HTML.html`<b>x</b>`, "sideways"));
});
