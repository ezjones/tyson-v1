// tyson-loops: every tyson loop across repos, read from the hub's API (./api.js, polled every 3 s). Read-only.
// One mod, two copies in the layout: props.part "list" (Loops / Log views) and "detail" (the selected
// loop: its steps and the selected step's feed, coloured like loop-watch). The copies talk through shared state.

import { View, div, svg, list } from "gpui-kit";
import { v_flex, h_flex, Scrollbar } from "gpui-base";
import { props, shared, setShared, theme, settings, exec } from "herdr";
import { LOOPS, HUB, DEFAULT_HUB, feedFor, agentsFor, issueFor, buildLog, issueUrl, refresh } from "./api.js";
import { shortModel, shortScope } from "./format.js";

const SPIN = ["⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"];
const GROUPS = [
  { id: "needs-you", label: "Needs you", empty: "Nothing needs you" },
  { id: "running", label: "Running", empty: "Nothing running" },
  { id: "waiting", label: "Waiting (not on you)", empty: "Nothing waiting" },
  { id: "crashed", label: "Crashed", empty: "Nothing crashed" },
  { id: "done", label: "Done / stopped", empty: "Nothing finished" },
];
const VIEWS = ["Loops", "Log"];
const groupOf = (l) => (l.state === "stopped" ? "done" : l.state === "crashed" ? "crashed" : l.state);
// The order loops are listed in (the API's own order); an unknown state sorts last, so the comparator never sees NaN.
const RANK = { "needs-you": 0, running: 1, waiting: 2, crashed: 3, stopped: 4, done: 5 };
const rank = (l) => RANK[l.state] ?? 9;
// A loop with no steps yet still draws: its row and header fall back to the loop's own item.
const lastStep = (l) => l.steps?.[l.steps.length - 1] ?? { n: l.step, item: l.item, what: l.title, end: "live", mins: 0, cost: 0 };

function dur(ms) {
  const m = Math.floor(ms / 60000);
  if (m < 1) return "<1m";
  if (m < 60) return `${m}m`;
  const h = Math.floor(m / 60);
  return `${h}h ${m % 60}m`;
}

// The colours a state draws in, from the theme so it follows the user's.
function stateColor(t, s) {
  return { running: t.working, "needs-you": t.blocked, crashed: t.blocked, waiting: t.ansi3 ?? t.muted, done: t.done, stopped: t.dim }[s] ?? t.dim;
}

function mark(t, s) {
  if (s === "running") return svg("mods/tyson-loops/icons/ring.svg").size(13).flex_none().text_color(t.working).spin(900);
  if (s === "stopped") return svg("mods/tyson-loops/icons/stop.svg").size(13).flex_none().text_color(t.dim);
  if (s === "needs-you" || s === "crashed") return div().size(14).flex_none().rounded(4).bg(t.blocked + "26").text_size(10.5).font_bold().text_color(t.blocked).flex().items_center().justify_center().child("!");
  if (s === "waiting") return div().size(8).mx(2).flex_none().rounded(4).border(1.5).border_color(stateColor(t, s));
  return div().size(8).mx(2).flex_none().rounded(4).bg(stateColor(t, s));
}

// A step's result as one glyph, for the history strip on each card.
function stepGlyph(t, end) {
  const [g, c] = { ok: ["✓", t.done], sidelined: ["✗", t.blocked], waits: ["!", t.blocked], waiting: ["…", t.ansi3 ?? t.muted], live: ["●", t.working], cut: ["✂", t.ansi3 ?? t.muted], blocked: ["■", t.blocked] }[end] ?? ["·", t.dim];
  return div().text_color(c).child(g);
}

// An agent's state inside a step: spinner while it works, the rest as one glyph.
function agentMark(t, st) {
  if (st === "working") return svg("mods/tyson-loops/icons/ring.svg").size(11).flex_none().text_color(t.working).spin(900);
  const [g, c] = { done: ["✓", t.done], failed: ["✗", t.blocked], waiting: ["◔", t.ansi3 ?? t.muted], queued: ["○", t.dim] }[st] ?? ["·", t.dim];
  return div().w(10).flex_none().text_color(c).child(g);
}

// Same fallbacks as forge-issues' openUrl: whichever opener this machine has.
function openUrl(url) {
  if (!/^https?:\/\//.test(url ?? "")) return;
  exec("xdg-open", [url]).catch(() => exec("open", [url]).catch(() => exec("rundll32", ["url.dll,FileProtocolHandler", url]).catch(() => {})));
}

// One colour per role, the same in every view: the stage column, the agent tree, the feed and the Log.
// Fixed hues rather than theme ANSI slots, so a role never shares a colour with a state (red, yellow, green).
const ROLE = { coordinator: "#5b9cff", implementer: "#c678dd", reviewer: "#ff7eb6", gate: "#3fb8af", compare: "#4fc1e9" };
const roleColor = (t, who) => ROLE[who] ?? t.muted;

const ICONS = new Set(["coordinator", "implementer", "reviewer", "gate", "compare", "you", "hourglass", "land", "stop", "alert"]);

const clock = (ms) => new Date(ms).toTimeString().slice(0, 8);

// Each repo keeps one colour in the Log, so mixed lines can be told apart at a glance.
function repoColor(t, repo) {
  const repos = [...new Set(LOOPS.map((l) => l.repo))];
  const pal = [t.ansi4, t.ansi5, t.ansi6, t.ansi2, t.ansi3, t.ansi12, t.ansi13, t.ansi14, t.ansi10];
  return pal[repos.indexOf(repo) % pal.length] ?? t.accent;
}

function pill(t, text, color) {
  return div().flex_none().px(7).h(20).rounded(10).flex().items_center().text_size(11).bg(color + "22").text_color(color).child(text);
}

export default class TysonLoops extends View {
  init(_props, cx) {
    this.part = props()?.part ?? "list";
    cx.timer.every(3000, (cx) => this.poll(cx));
    this.poll(cx);
  }

  hubUrl() { return shared("tyson.hub") ?? DEFAULT_HUB; }

  // One fetch round. The detail copy also asks for the shown loop's step; the list copy needs only the list.
  poll(cx) {
    cx.spawn(async (cx) => {
      await refresh(this.hubUrl(), this.part === "detail" ? this.sel() : null, shared("tyson.step") ?? 0);
      cx.notify();
    });
  }

  sel() { return shared("tyson.selected") ?? LOOPS[0]?.id; }
  view() { const v = shared("tyson.view"); return VIEWS.includes(v) ? v : "Loops"; }
  select(id) { setShared("tyson.selected", id); setShared("tyson.step", null); setShared("tyson.agent", null); }

  // ---- list copy ---------------------------------------------------------------------------------------------

  filter() { return shared("tyson.filter") ?? null; }
  shown() { const f = this.filter(); return f ? LOOPS.filter((l) => groupOf(l) === f) : LOOPS; }

  // A count at the top is a filter: click to show only those loops (in every view), click again to show all.
  chip(t, id, text, color) {
    const on = this.filter() === id;
    return div().id(`chip-${id}`).px(8).h(22).rounded(11).flex().items_center().cursor_pointer()
      .bg(on ? color + "2e" : t.chrome).border(1).border_color(on ? color : t.chrome)
      .text_color(on ? color : id === "needs-you" || id === "running" ? color : t.dim)
      .when(on, (el) => el.font_medium())
      .hover((s) => s.bg(color + "1c"))
      .on_click(() => setShared("tyson.filter", on ? null : id))
      .child(text);
  }

  header(t) {
    const counts = Object.fromEntries(GROUPS.map((g) => [g.id, LOOPS.filter((l) => groupOf(l) === g.id).length]));
    return v_flex().flex_none().bg(t.chrome).border_b(1).border_color(t.border)
      .child(h_flex().h(44).px(14).gap(10).items_center()
        .child(div().text_size(14).font_bold().text_color(t.foreground).child("Loops"))
        .child(div().flex_1())
        .child(h_flex().gap(2).p(2).rounded(8).bg(t.surface).children(VIEWS.map((v) =>
          div().id(`view-${v}`).px(10).h(24).rounded(6).flex().items_center().text_size(12).cursor_pointer()
            .bg(this.view() === v ? t.selected : t.surface)
            .text_color(this.view() === v ? t.foreground : t.muted)
            .hover((s) => s.text_color(t.foreground))
            .on_click(() => setShared("tyson.view", v))
            .child(v)))))
      .child(h_flex().h(32).px(10).gap(6).items_center().text_size(11.5).text_color(t.dim)
        .child(this.chip(t, "needs-you", `${counts["needs-you"]} need you`, t.blocked))
        .child(this.chip(t, "running", `${counts.running} running`, t.working))
        .child(this.chip(t, "waiting", `${counts.waiting} waiting`, t.ansi3 ?? t.muted))
        .when(counts.crashed > 0, (el) => el.child(this.chip(t, "crashed", `${counts.crashed} crashed`, t.blocked)))
        .child(this.chip(t, "done", `${counts.done} done`, t.done))
        .when(Boolean(this.filter()), (el) => el.child(div().id("chip-clear").cursor_pointer().text_color(t.accent).hover((s) => s.underline()).on_click(() => setShared("tyson.filter", null)).child("show all")))
        .child(div().flex_1())
        .child(this.footer(t)));
  }

  // The hub's /api/health in one line, or where it was looked for when it cannot be reached.
  footer(t) {
    if (!HUB.ok) return div().text_color(t.blocked).child(`hub not reachable at ${this.hubUrl()}`);
    const h = HUB.health ?? {};
    return div().child(`hub: up ${h.up ?? "?"} · ${h.repos ?? 0} repos · ${h.loops ?? 0} loops${h.tailnet ? ` · ${h.tailnet}` : ""}`);
  }

  // ---- Loops: one simple row per loop ----

  // What the loop is at now: who works in its step (implementer, reviewer, gate…), or what it waits for.
  stage(l) {
    const color = { "needs-you": "blocked", crashed: "blocked", waiting: "wait", done: "done" }[l.state] ?? "dim";
    const st = l.stage;
    if (st) {
      const icon = ICONS.has(st.icon) ? st.icon : "coordinator";
      return { icon, label: st.who, doing: st.doing, color: st.working ? "working" : color };
    }
    if (l.state === "needs-you") return { icon: "you", label: "you", doing: l.ask, color };
    if (l.state === "waiting") return { icon: "hourglass", label: "idle", doing: l.wait ? `${l.phase} · ${l.wait}` : l.phase, color };
    if (l.state === "done") return { icon: "land", label: "ready to land", doing: l.title, color };
    if (l.state === "crashed") return { icon: "alert", label: "crashed", doing: l.note || l.phase, color };
    if (l.state === "stopped") return { icon: "stop", label: "stopped", doing: l.phase, color };
    return { icon: "coordinator", label: "coordinator", doing: l.phase, color: "working" };
  }

  // The state as one icon that moves while something happens: a spinning ring while it runs, a red pulse while
  // it needs you, a slow fade while it waits on something else; done and stopped hold still.
  stateIcon(t, l) {
    const ic = (name) => svg(`mods/tyson-loops/icons/${name}.svg`).size(15).flex_none();
    switch (l.state) {
      case "running": return ic("ring").text_color(t.working).spin(900);
      case "needs-you": return ic("alert").text_color(t.blocked).loop("opacity", { from: 0.35, to: 1, period: 1400 });
      case "crashed": return ic("alert").text_color(t.blocked); // still: it needs a look, but nothing is changing
      case "waiting": return ic("pause").text_color(t.ansi3 ?? t.muted).loop("opacity", { from: 0.3, to: 0.9, period: 2600 });
      case "done": return ic("done").text_color(t.done);
      default: return ic("stop").text_color(t.dim);
    }
  }

  // The stage icon pulses while that agent (or process) is at work, and holds still when nothing is.
  stageIcon(st, color) {
    const el = svg(`mods/tyson-loops/icons/${st.icon}.svg`).size(14).flex_none().text_color(color);
    return st.color === "working" ? el.loop("opacity", { from: 0.4, to: 1, period: 1200 }) : el;
  }

  // Narrow: the list is a side panel (under ~900 px), so the issue title gets the room.
  narrow() { return (this.size?.width ?? 1200) < 900; }

  stageCell(st, sc, w) {
    return h_flex().w(w).flex_none().gap(6).items_center().overflow_hidden()
      .child(this.stageIcon(st, sc))
      .child(div().truncate().text_size(12).text_color(sc).child(st.label));
  }

  loopCell(t, l, st, sc) {
    const name = h_flex().min_w(0).gap(5).items_center().overflow_hidden()
      .child(div().flex_none().text_size(13).font_medium().text_color(t.foreground).child(l.repo))
      .child(div().flex_1().min_w(0).truncate().text_size(12).text_color(t.dim).child(shortScope(l.scope)))
      .when(Boolean(l.progress), (el) => el.child(div().flex_none().text_size(11).text_color(l.progress.total > 0 && l.progress.done === l.progress.total ? t.done : t.dim).child(`${l.progress.done}/${l.progress.total}`)))
      .when(l.restarts > 0, (el) => el.child(h_flex().flex_none().gap(2).items_center().text_size(11).text_color(t.ansi3 ?? t.muted)
        .child(svg("mods/tyson-loops/icons/restart.svg").size(11)).child(String(l.restarts))));
    if (!this.narrow()) return h_flex().w(178).flex_none().min_w(0).overflow_hidden().child(name);
    return v_flex().w(150).flex_none().min_w(0).overflow_hidden().gap(1).child(name).child(this.stageCell(st, sc, 150));
  }

  row(t, l, now) {
    const on = l.id === this.sel();
    const st = this.stage(l);
    const sc = st.color === "working" ? roleColor(t, st.label) : { blocked: t.blocked, wait: t.ansi3 ?? t.muted, done: t.done, dim: t.dim }[st.color];
    const step = lastStep(l);
    return h_flex().id(`row-${l.id}`).h(46).px(10).gap(10).items_center().rounded(6).cursor_pointer()
      .bg(on ? t.selected : t.canvas).hover((s) => s.bg(on ? t.selected : t.raised))
      .on_click(() => this.select(l.id))
      // state
      .child(this.stateIcon(t, l))
      // loop, and the stage: side by side when wide, the stage under the loop's name when narrow
      .child(this.loopCell(t, l, st, sc))
      .when(!this.narrow(), (el) => el.child(this.stageCell(st, sc, 112)))
      // the issue being worked now (link + title), and under it what is happening now; both clip, never overflow
      .child(v_flex().flex_1().min_w(0).overflow_hidden().gap(1)
        .child(h_flex().min_w(0).gap(6).items_center()
          .child(h_flex().id(`gh-${l.id}`).flex_none().gap(3).items_center().text_size(12).text_color(t.accent)
            .hover((s) => s.underline())
            .on_click((_e, cx) => { cx.stop_propagation(); openUrl(issueUrl(step.item)); })
            .child(step.item).child(svg("mods/tyson-loops/icons/external.svg").size(11)))
          .child(div().flex_1().min_w(0).overflow_hidden().truncate().text_size(12.5).text_color(t.foreground).child(step.what)))
        .child(div().min_w(0).overflow_hidden().truncate().text_size(11.5).text_color(t.dim).child(`step ${l.step} · ${st.doing ?? ""}`)))
      // time in this state
      .child(div().w(52).flex_none().text_right().text_size(11.5).text_color(t.dim).child(dur(now - l.since)));
  }

  loops(t, now) {
    const ls = [...this.shown()].sort((a, b) => rank(a) - rank(b) || a.since - b.since);
    return v_flex().id("loops").flex_1().min_h(0).overflow_y_scrollbar().p(8).gap(1)
      .when(ls.length === 0, (el) => el.child(div().p(8).text_size(12).text_color(HUB.ok ? t.dim : t.blocked).child(HUB.ok ? (LOOPS.length ? "No loops in this filter" : "No loops running") : `hub not reachable at ${this.hubUrl()}`)))
      .children(ls.map((l) => this.row(t, l, now)));
  }

  // ---- Log: every loop's lines, mixed as they come or one section per loop ----
  // Drawn with list(): only the rows on screen are laid out, so a long log costs what one screen costs.
  // Rows in a list() can't hold their own click handlers: a whole row is one click (on_item_click with its key).

  logBar(t) {
    const mode = shared("tyson.logMode") ?? "Mixed";
    const repo = shared("tyson.logRepo") ?? null;
    const repos = [...new Set(LOOPS.map((l) => l.repo))];
    const tab = (id, label, on, color, click) => div().id(id).flex_none().px(8).h(22).rounded(11).flex().items_center().cursor_pointer().text_size(11.5)
      .bg(on ? (color ?? t.accent) + "2e" : t.surface).text_color(on ? color ?? t.foreground : color ?? t.muted)
      .hover((s) => s.text_color(t.foreground)).on_click(click).child(label);
    return v_flex().flex_none().px(10).py(6).gap(6).border_b(1).border_color(t.border).bg(t.surface)
      .child(h_flex().gap(6).items_center()
        .children(["Mixed", "By project"].map((m) => tab(`mode-${m}`, m, mode === m, null, () => setShared("tyson.logMode", m))))
        .child(div().flex_1())
        .child(div().size(7).rounded(4).bg(t.working))
        .child(div().text_size(11).text_color(t.dim).child("following")))
      .child(h_flex().gap(5).flex_wrap()
        .child(tab("repo-all", "All", !repo, null, () => setShared("tyson.logRepo", null)))
        .children(repos.map((r) => tab(`repo-${r}`, r, repo === r, repoColor(t, r), () => setShared("tyson.logRepo", repo === r ? null : r)))));
  }

  // A step's start or end: what it did, the issue (the row opens it on GitHub), and what that issue delivers.
  logMarker(t, e, tagged) {
    const ended = e.marker !== "started";
    const [glyph, verb, color] = {
      started: ["▸", "started", t.working], ok: ["✓", "finished", t.done], sidelined: ["✗", "sidelined", t.blocked],
      waits: ["!", "waits on you", t.blocked], waiting: ["…", "waiting", t.ansi3 ?? t.muted],
      cut: ["✂", "cut short", t.ansi3 ?? t.muted], blocked: ["■", "blocked", t.blocked],
    }[e.marker] ?? ["·", e.marker, t.muted];
    return v_flex().my(3).px(6).py(4).gap(2).rounded(6).min_w(0).cursor_pointer()
      .bg(ended ? color + "14" : t.background).border_l(2).border_color(color)
      .child(h_flex().gap(8).items_center().min_w(0)
        .child(div().flex_none().text_color(t.dim).child(clock(e.at)))
        .when(tagged, (el) => el.child(div().w(150).flex_none().truncate().text_color(repoColor(t, e.repo)).child(`${e.repo} · ${shortScope(e.scope)}`)))
        .child(div().flex_none().text_color(color).font_bold().child(`${glyph} step ${e.step} ${verb}`))
        .child(div().flex_none().text_color(t.accent).child(`${e.item} ↗`))
        .child(div().flex_1().min_w(0).truncate().text_color(t.foreground).child(e.what))
        .when(ended && e.mins != null, (el) => el.child(div().flex_none().text_color(t.dim).child(`${e.mins}m · $${e.cost.toFixed(2)}`))))
      .when(Boolean(e.desc), (el) => el.child(div().pl(68).text_color(t.muted).child(e.desc)))
      .when(Boolean(e.why), (el) => el.child(div().pl(68).text_color(color).child(e.why)));
  }

  logLine(t, e, tagged) {
    const tool = { Bash: t.ansi6, Read: t.ansi4, Grep: t.ansi4, Edit: t.ansi3, Write: t.ansi3, Agent: t.ansi5 }[e.kind];
    const mood = /BLOCKED|FAILED/.test(e.text) ? t.ansi1 ?? t.blocked : /CONTINUE|GATE OK|passed/.test(e.text) ? t.ansi2 ?? t.done : t.foreground;
    return h_flex().py(1).gap(8).items_start().min_w(0).cursor_pointer()
      .child(div().flex_none().text_color(t.dim).child(clock(e.at)))
      .when(tagged, (el) => el.child(div().w(150).flex_none().truncate().text_color(repoColor(t, e.repo)).child(`${e.repo} · ${shortScope(e.scope)}`)))
      .child(div().w(84).flex_none().text_color(roleColor(t, e.who)).child(e.who))
      .when(e.kind !== "say", (el) => el.child(div().w(42).flex_none().text_color(tool ?? t.muted).child(e.kind)))
      .child(div().flex_1().min_w(0).text_color(e.kind === "say" ? mood : t.muted).when(e.kind === "say", (el) => el.font_bold()).child(e.text));
  }

  logHeader(t, l, count) {
    return h_flex().gap(8).items_center().mt(10).pb(3).mb(2).border_b(1).border_color(t.border)
      .child(div().font_bold().text_color(repoColor(t, l.repo)).child(`${l.repo} · ${shortScope(l.scope)}`))
      .child(div().text_color(t.dim).child(`${count} lines · run ${l.run}`));
  }

  // The rows the list shows, for the current mode and filters. Built only when those change, not every frame.
  logItems() {
    const mode = shared("tyson.logMode") ?? "Mixed";
    const repo = shared("tyson.logRepo") ?? null;
    const entries = buildLog();
    const key = `${mode}|${repo}|${this.filter()}|${entries.length}|${entries[entries.length - 1]?.at}|${LOOPS.length}`;
    if (this.logKey === key) return this.logRows;
    const ids = new Set(this.shown().filter((l) => !repo || l.repo === repo).map((l) => l.id));
    const all = entries.filter((e) => ids.has(e.loop));
    this.logRows = mode === "Mixed"
      ? all.map((e) => ({ e, tagged: true }))
      : [...ids].flatMap((id) => {
          const mine = all.filter((e) => e.loop === id);
          return [{ header: LOOPS.find((x) => x.id === id), count: mine.length }, ...mine.map((e) => ({ e, tagged: false }))];
        });
    this.logKey = key;
    return this.logRows;
  }

  log(t) {
    const rows = this.logItems();
    const mono = settings()?.font_family ?? "JetBrains Mono";
    return v_flex().flex_1().min_h(0)
      .child(this.logBar(t))
      .child(v_flex().relative().flex_1().min_h(0).px(10).font_family(mono).text_size(11.5)
        .child(list("log-list", rows.length, (i) => String(i), (i) => {
          const r = rows[i];
          if (r.header) return this.logHeader(t, r.header, r.count);
          return r.e.marker ? this.logMarker(t, r.e, r.tagged) : this.logLine(t, r.e, r.tagged);
        }).size_full().on_item_click((k) => {
          const r = rows[Number(k)];
          if (!r?.e) return;
          if (r.e.marker) { openUrl(issueUrl(r.e.item)); return; }
          this.select(r.e.loop); setShared("tyson.step", r.e.step);
        }))
        .child(Scrollbar.vertical("log-list").absolute().inset_0()));
  }

  renderList(t) {
    const now = Date.now();
    const v = this.view();
    return v_flex().id("root").size_full().min_w(0).bg(t.canvas)
      .on_size_change((size, cx) => { this.size = size; cx.notify(); })
      .child(this.header(t))
      .child(v === "Log" ? this.log(t) : this.loops(t, now));
  }

  // ---- detail copy -------------------------------------------------------------------------------------------

  button(t, label, click) {
    return div().id(`btn-${label}`).px(10).h(26).rounded(6).flex().items_center().text_size(12).cursor_pointer()
      .border(1).border_color(t.border).text_color(t.foreground)
      .hover((s) => s.bg(t.raised)).on_click(click).child(label);
  }

  feedLine(t, [time, who, kind, text], i) {
    const tool = { Bash: t.ansi6, Read: t.ansi4, Grep: t.ansi4, Edit: t.ansi3, Write: t.ansi3, Agent: t.ansi5 }[kind];
    const whoC = roleColor(t, who);
    const mood = /BLOCKED|FAILED|CHANGES REQUIRED/.test(text) ? t.ansi1 ?? t.blocked
      : /CONTINUE|GATE OK|passed/.test(text) ? t.ansi2 ?? t.done : t.foreground;
    return h_flex().id(`feed-${i}`).gap(8).items_start().min_w(0)
      .child(div().flex_none().text_color(t.dim).child(time))
      .child(div().w(92).flex_none().text_color(whoC).child(who))
      .when(kind !== "say", (el) => el.child(div().w(48).flex_none().text_color(tool ?? t.muted).child(kind)))
      .child(div().flex_1().min_w(0).text_color(kind === "say" ? mood : t.muted).when(kind === "say", (el) => el.font_bold()).child(text));
  }

  // The issue the loop works on: a summary here, the whole issue one click away on GitHub.
  issue(t, l) {
    const i = issueFor(l);
    const open = shared("tyson.issueOpen") ?? true;
    const accept = i.accept ?? [];
    const done = accept.filter(([d]) => d).length;
    const link = (id, text, url) => div().id(id).flex_none().cursor_pointer().text_color(t.accent).hover((s) => s.underline()).on_click(() => openUrl(url)).child(text);
    return v_flex().flex_none().px(16).py(8).gap(6).border_b(1).border_color(t.border)
      .child(h_flex().gap(8).items_center().min_w(0)
        .child(div().id("issue-toggle").flex_none().w(12).cursor_pointer().text_color(t.dim).on_click(() => setShared("tyson.issueOpen", !open)).child(open ? "▾" : "▸"))
        .child(link("issue-ref", i.ref, i.url))
        .child(div().flex_1().min_w(0).truncate().text_size(13).font_medium().text_color(t.foreground).child(i.title))
        .when(Boolean(i.status), (el) => el.child(pill(t, i.status, i.status === "Waiting on you" ? t.blocked : i.status === "Done" ? t.done : t.working)))
        .child(link("issue-gh", "GitHub ↗", i.url)))
      .when(open, (el) => el
        .child(h_flex().gap(6).pl(20).items_center().flex_wrap().text_size(11.5)
          .children((i.labels ?? []).map((x) => pill(t, x, t.muted)))
          .child(div().text_color(t.dim).child(`· ${i.plan}`))
          .when(accept.length > 0, (e2) => e2.child(div().text_color(t.dim).child(`· ${done}/${accept.length} done`))))
        .child(v_flex().pl(20).gap(2).text_size(12).children(accept.map(([d, text], k) =>
          h_flex().id(`acc-${k}`).gap(7).items_start().min_w(0)
            .child(div().flex_none().text_color(d ? t.done : t.dim).child(d ? "☑" : "☐"))
            .child(div().flex_1().min_w(0).text_color(d ? t.muted : t.foreground).child(text)))))
        .when(Boolean(i.last?.[2]), (el) => el.child(h_flex().pl(20).gap(6).text_size(11.5).min_w(0)
          .child(div().flex_none().text_color(t.dim).child(`last comment ${i.last[0]} · ${i.last[1]}:`))
          .child(div().flex_1().min_w(0).truncate().text_color(t.muted).child(i.last[2])))));
  }

  inside(t, l, step) {
    const ags = agentsFor(l, step);
    const pick = shared("tyson.agent");
    return v_flex().flex_none().px(12).py(8).gap(3).border_b(1).border_color(t.border)
      .child(h_flex().px(4).h(22).items_center().text_size(11.5).text_color(t.dim)
        .child(div().flex_1().child("INSIDE THIS STEP"))
        .when(Boolean(pick), (el) => el.child(div().id("all-agents").cursor_pointer().text_color(t.accent).on_click(() => setShared("tyson.agent", null)).child("show all"))))
      .children(ags.map((a) => {
        const on = pick === a.who;
        return h_flex().id(`ag-${a.who}`).h(30).px(8).gap(8).items_center().rounded(6).cursor_pointer()
          .when(Boolean(a.under), (el) => el.ml(18).border_l(1.5).border_color(t.border))
          .bg(on ? t.selected : t.background).hover((s) => s.bg(t.raised))
          .on_click(() => setShared("tyson.agent", on ? null : a.who))
          .child(agentMark(t, a.state))
          .child(svg(`mods/tyson-loops/icons/${{ implementer: "implementer", reviewer: "reviewer", gate: "gate", compare: "compare" }[a.who] ?? "coordinator"}.svg`).size(13).flex_none().text_color(roleColor(t, a.who)))
          .child(div().w(92).flex_none().text_size(12.5).font_medium().text_color(roleColor(t, a.who)).child(a.who))
          .child(div().w(52).flex_none().text_size(11).text_color(t.dim).child(a.kind === "process" ? "process" : shortModel(a.model)))
          .child(div().flex_1().min_w(0).truncate().text_size(12).text_color(a.state === "failed" ? t.blocked : t.muted).child(a.doing))
          .child(div().flex_none().text_size(11).text_color(t.dim).child(a.kind === "process" ? `${a.mins}m` : `${a.mins}m · ${a.tools} tools · $${a.cost.toFixed(2)}`));
      }));
  }

  renderDetail(t) {
    const l = LOOPS.find((x) => x.id === this.sel()) ?? LOOPS[0];
    if (!l) {
      return v_flex().size_full().min_w(0).bg(t.background).p(16)
        .child(div().text_size(12.5).text_color(HUB.ok ? t.dim : t.blocked).child(HUB.ok ? "No loop to show" : `hub not reachable at ${this.hubUrl()}`));
    }
    const steps = l.steps ?? [];
    const stepN = shared("tyson.step") ?? lastStep(l).n;
    const step = steps.find((s) => s.n === stepN) ?? lastStep(l);
    const live = step.end === "live";
    const mono = settings()?.font_family ?? "JetBrains Mono";
    return v_flex().size_full().min_w(0).bg(t.background)
      // Header: which loop, what state.
      .child(v_flex().flex_none().px(16).py(12).gap(8).bg(t.chrome).border_b(1).border_color(t.border)
        .child(h_flex().gap(10).items_center()
          .child(mark(t, l.state))
          .child(div().text_size(16).font_bold().text_color(t.foreground).child(l.repo))
          .child(div().flex_1().min_w(0).truncate().text_size(14).text_color(t.muted).child(`· ${l.scope}`))
          .when(Boolean(l.host), (el) => el.child(pill(t, `builds ${l.host}`, t.accent)))
          .child(div().flex_1())
          .child(pill(t, l.state.replace("-", " "), stateColor(t, l.state))))
        .child(h_flex().gap(14).text_size(11.5).text_color(t.dim)
          .child(div().child(`run ${l.run}`)).child(div().child(`up ${l.up}`))
          .child(div().child(`step ${l.step}`)).child(div().child(`$${l.cost.toFixed(2)} this run`))
          .when(Boolean(l.progress), (el) => el.child(div().child(`plan ${l.progress.plan} · ${l.progress.done}/${l.progress.total} tasks`)))
          .when(l.restarts > 0, (el) => el.child(div().text_color(t.ansi3 ?? t.muted).child(`↻ restarted ${l.restarts}×`))))
        .when(Boolean(l.ask), (el) => el.child(h_flex().gap(10).items_center().px(10).py(8).rounded(8).bg(t.blocked + "18").border(1).border_color(t.blocked + "60")
          .child(div().flex_1().text_size(12.5).text_color(t.foreground).child(l.ask))
          .child(this.button(t, "Open issue", () => openUrl(issueUrl(l.item))))))
        .when(Boolean(l.note), (el) => el.child(div().text_size(12).text_color(t.ansi3 ?? t.muted).child(l.note))))
      // The issue being worked on.
      .child(this.issue(t, l))
      // Steps: the run's history; pick one to replay it.
      .child(h_flex().id("steps").flex_none().h(64).px(12).gap(6).items_center().overflow_x_scrollbar().border_b(1).border_color(t.border).bg(t.surface)
        .children(steps.map((s) => {
          const on = s.n === step.n;
          return v_flex().id(`step-${s.n}`).flex_none().w(170).px(9).py(6).gap(2).rounded(8).cursor_pointer()
            .bg(on ? t.selected : t.background).border(1).border_color(on ? t.accent : t.border)
            .hover((x) => x.bg(t.raised)).on_click(() => { setShared("tyson.step", s.n); setShared("tyson.agent", null); })
            .child(h_flex().gap(6).items_center().text_size(12)
              .child(stepGlyph(t, s.end))
              .child(div().text_color(t.foreground).font_medium().child(`#${s.n}`))
              .child(div().flex_1().min_w(0).truncate().text_color(t.muted).child(s.item)))
            .child(div().truncate().text_size(11).text_color(t.dim).child(`${s.mins}m · $${s.cost.toFixed(2)} · ${s.what}`));
        })))
      // Inside: who works in this step, as a tree. Click one to see only its lines below.
      .child(this.inside(t, l, step))
      // Feed: the selected step as loop-watch shows it.
      .child(h_flex().flex_none().h(30).px(16).gap(8).items_center().text_size(11.5).text_color(t.dim)
        .child(div().child(live ? "LIVE" : "REPLAY")).when(live, (el) => el.child(div().text_color(t.working).frames(SPIN, 90).child("⠋")))
        .child(div().child(`step ${step.n} · ${step.item} · ${step.what}`))
        .when(Boolean(step.why), (el) => el.child(div().text_color(step.end === "sidelined" ? t.blocked : t.ansi3 ?? t.muted).child(`· ${step.why}`))))
      .child(v_flex().id("feed").flex_1().min_h(0).overflow_y_scrollbar().px(16).pb(12).gap(3).font_family(mono).text_size(12)
        .children(feedFor(l, step).filter((line) => !shared("tyson.agent") || line[1] === shared("tyson.agent")).map((line, i) => this.feedLine(t, line, i)))
        .when(live, (el) => el.child(div().text_color(t.dim).frames(SPIN, 90).child("⠋"))));
  }

  render() {
    const t = theme();
    return this.part === "detail" ? this.renderDetail(t) : this.renderList(t);
  }
}
