import test from "node:test";
import assert from "node:assert/strict";
import { parse, watch, HOME, href, redirect, wsOf, hashFor, selectionFor } from "./router.js";

test("each route parses", () => {
  const cases = [
    ["#/home", "home", {}],
    ["#/loops", "loops", {}],
    ["#/loops/abc", "loop", { id: "abc" }],
    ["#/loops/abc/step/7", "step", { id: "abc", n: 7 }],
    ["#/log", "log", {}],
    ["#/builds", "builds", {}],
    ["#/builds/123", "build", { id: "123" }],
    ["#/work", "work", {}],
    ["#/work/acme%2F4/55", "item", { board: "acme/4", number: 55 }],
    ["#/learning", "learning", {}],
    ["#/backlog", "work", {}],
    ["#/backlog/acme%2F4/55", "item", { board: "acme/4", number: 55 }],
    ["#/flow", "work", {}],
    ["#/flow/acme%2F4/55", "item", { board: "acme/4", number: 55 }],
    ["#/brain", "learning", {}],
  ];
  for (const [hash, name, params] of cases) assert.deepEqual(parse(hash), { name, params }, hash);
});

test("unknown, empty and malformed routes fall back to home", () => {
  for (const h of ["", "#", "#/", "#/nope", "#/loops/a/step/x", "#/loops/a/step", "#/builds/1/2", "#/work/b/NaN", "#/backlog/b/NaN", "#/flow/b", "#/learning/x", "#/work/a/1/2", "#/home/extra", "#/loops/%E0%A4%A"]) {
    assert.deepEqual(parse(h), { name: "home", params: {} }, h);
  }
  assert.equal(HOME, "#/home");
});

test("watch calls back on hashchange, rewrites unknown to #/home, and stops", () => {
  const ls = {};
  const win = {
    location: { hash: "#/nonsense" },
    addEventListener: (k, f) => { ls[k] = f; },
    removeEventListener: (k, f) => { if (ls[k] === f) delete ls[k]; },
  };
  const seen = [];
  const stop = watch(win, (r) => seen.push(r.name));
  assert.equal(win.location.hash, "#/home");
  assert.deepEqual(seen, ["home"]);
  win.location.hash = "#/loops/x"; // Back and forward arrive as hashchange too
  ls.hashchange();
  win.location.hash = "#/builds";
  ls.hashchange();
  assert.deepEqual(seen, ["home", "loop", "builds"]);
  stop();
  assert.equal(ls.hashchange, undefined);
});

test("href is the inverse of parse for every route", () => {
  for (const h of ["#/home", "#/work", "#/work/acme%2F4/55", "#/loops", "#/loops/a%2Fb", "#/loops/a%2Fb/step/3", "#/log", "#/builds", "#/builds/9", "#/learning"]) {
    const r = parse(h);
    assert.equal(href(r.name, r.params), h, h);
  }
});

test("old names redirect: backlog and flow to work, brain to learning; the rest does not", () => {
  assert.equal(redirect("#/backlog"), "#/work");
  assert.equal(redirect("#/flow"), "#/work");
  assert.equal(redirect("#/backlog/acme%2F4/55"), "#/work/acme%2F4/55");
  assert.equal(redirect("#/flow/acme%2F4/55"), "#/work/acme%2F4/55");
  assert.equal(redirect("#/brain"), "#/learning");
  assert.equal(redirect("#/work"), null);
  assert.equal(redirect("#/loops/x"), null);
  assert.equal(redirect("#/nope"), null);
});

test("watch rewrites a redirected hash to its new name", () => {
  const ls = {};
  const win = { location: { hash: "#/backlog/b%2F1/4" }, addEventListener: (k, f) => { ls[k] = f; }, removeEventListener() {} };
  const seen = [];
  watch(win, (r) => seen.push(r));
  assert.equal(win.location.hash, "#/work/b%2F1/4");
  assert.deepEqual(seen, [{ name: "item", params: { board: "b/1", number: 4 } }]);
});

test("each route belongs to a workspace: Home 1, Work 2, Loops 3, Builds 4, Learning 5; the Log is in Loops", () => {
  const ws = (h) => wsOf(parse(h));
  assert.deepEqual(["#/home", "#/work", "#/work/a/1", "#/loops", "#/loops/x", "#/loops/x/step/2", "#/log", "#/builds", "#/builds/7", "#/learning", "#/nope"].map(ws), [1, 2, 2, 3, 3, 3, 3, 4, 4, 5, 1]);
});

test("hashFor names the pane and its selection; replaceState writes it", () => {
  assert.equal(hashFor(1, {}), "#/home");
  assert.equal(hashFor(2, {}), "#/work");
  assert.equal(hashFor(2, { board: "fixture/1", number: 12 }), "#/work/fixture%2F1/12");
  assert.equal(hashFor(3, {}), "#/loops");
  assert.equal(hashFor(3, { id: "a/b@1" }), "#/loops/a%2Fb%401");
  assert.equal(hashFor(3, { id: "a/b", step: 4 }), "#/loops/a%2Fb/step/4");
  assert.equal(hashFor(4, { id: "55" }), "#/builds/55");
  assert.equal(hashFor(5, { id: "x" }), "#/learning");
  assert.equal(parse(hashFor(3, { id: "a/b@1", step: 2 })).params.id, "a/b@1");
});

test("selectionFor picks the loop, build or item by id, never by position", () => {
  const data = {
    loops: [{ id: "x/one" }, { id: "x/two@1" }, { id: "y/three" }],
    builds: [{ id: 41 }, { id: 42 }],
    items: [{ bd: "fixture/1", n: 5 }, { bd: "fixture/1", n: 6 }, { bd: "o/2", n: 6 }],
  };
  const pick = (h) => selectionFor(parse(h), data);
  assert.deepEqual(pick("#/loops/x%2Ftwo%401"), { ws: 3, log: false, loop: 1, step: null });
  assert.deepEqual(pick("#/loops/y%2Fthree/step/2"), { ws: 3, log: false, loop: 2, step: 2 });
  assert.deepEqual(pick("#/loops/nope"), { ws: 3, log: false, loop: -1, step: null });
  assert.deepEqual(pick("#/loops"), { ws: 3, log: false });
  assert.deepEqual(pick("#/log"), { ws: 3, log: true });
  assert.deepEqual(pick("#/builds/42"), { ws: 4, log: false, build: 1 });
  assert.deepEqual(pick("#/builds/99"), { ws: 4, log: false, build: -1 });
  assert.deepEqual(pick("#/work/o%2F2/6"), { ws: 2, log: false, item: 2 });
  assert.deepEqual(pick("#/flow/fixture%2F1/6"), { ws: 2, log: false, item: 1 });
  assert.deepEqual(pick("#/learning"), { ws: 5, log: false });
  assert.deepEqual(pick("#/nope"), { ws: 1, log: false });
  assert.deepEqual(selectionFor(parse("#/loops/a"), {}), { ws: 3, log: false, loop: -1, step: null }, "no data yet");
});
