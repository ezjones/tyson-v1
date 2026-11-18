import test from "node:test";
import assert from "node:assert/strict";
import { parse, watch, HOME } from "./router.js";

test("each route parses", () => {
  const cases = [
    ["#/home", "home", {}],
    ["#/loops", "loops", {}],
    ["#/loops/abc", "loop", { id: "abc" }],
    ["#/loops/abc/step/7", "step", { id: "abc", n: 7 }],
    ["#/log", "log", {}],
    ["#/builds", "builds", {}],
    ["#/builds/123", "build", { id: "123" }],
    ["#/backlog", "backlog", {}],
    ["#/backlog/acme%2F4/55", "item", { board: "acme/4", number: 55 }],
    ["#/brain", "brain", {}],
  ];
  for (const [hash, name, params] of cases) assert.deepEqual(parse(hash), { name, params }, hash);
});

test("unknown, empty and malformed routes fall back to home", () => {
  for (const h of ["", "#", "#/", "#/nope", "#/loops/a/step/x", "#/loops/a/step", "#/builds/1/2", "#/backlog/b/NaN", "#/home/extra", "#/loops/%E0%A4%A"]) {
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
