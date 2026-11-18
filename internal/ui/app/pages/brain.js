// The Brain page: three square buttons (Spend, Commits, Problems) and the chart or empty state under them.
// Pure models (dayKeys, chartModel) take plain data and a clock; the view is a string. No WebGL, no timers:
// nothing here moves, so there is no animation loop to stop.
import { html, mount } from "../html.js";

const arr = (v) => (Array.isArray(v) ? v : []);
const rows = (v) => arr(v).filter((x) => x && typeof x === "object");
const obj = (v) => (v && typeof v === "object" && !Array.isArray(v) ? v : {});
const pad = (n) => String(n).padStart(2, "0");

export const TABS = ["spend", "commits", "problems"];
const LABEL = { spend: "Spend", commits: "Commits", problems: "Problems" };
const DAYS = { spend: 7, commits: 30 }; // fallback when /api/brain omits days

/** n consecutive local days "YYYY-MM-DD", oldest first, ending on the day of `now`. */
export function dayKeys(now, n) {
  const out = [];
  for (let i = n - 1; i >= 0; i--) {
    const d = new Date(now);
    d.setHours(12, 0, 0, 0);
    d.setDate(d.getDate() - i);
    out.push(d.getFullYear() + "-" + pad(d.getMonth() + 1) + "-" + pad(d.getDate()));
  }
  return out;
}

/**
 * Stacked per-day model from [{repo, days: [{day, <key>}]}].
 * -> {days [{day, total, h 0..1, segs [{repo, v, h}]}], repos [], max, total, empty}
 * h is relative to the tallest day; a day's segment heights add up to its h. Values outside the
 * window, non-positive or non-numeric are ignored.
 */
export function chartModel(repos, n, now, key) {
  const keys = dayKeys(now, n);
  const byDay = new Map(keys.map((k) => [k, []]));
  const names = [];
  for (const r of rows(repos)) {
    const repo = typeof r.repo === "string" ? r.repo : "";
    for (const d of rows(r.days)) {
      const v = d[key];
      const cell = byDay.get(d.day);
      if (!cell || typeof v !== "number" || !Number.isFinite(v) || v <= 0) continue;
      cell.push({ repo, v });
      if (!names.includes(repo)) names.push(repo);
    }
  }
  const order = (a, b) => names.indexOf(a.repo) - names.indexOf(b.repo);
  const days = keys.map((day) => {
    const segs = byDay.get(day).sort(order);
    return { day, total: segs.reduce((a, s) => a + s.v, 0), segs };
  });
  const max = days.reduce((a, d) => Math.max(a, d.total), 0);
  for (const d of days) {
    d.h = max ? d.total / max : 0;
    for (const s of d.segs) s.h = max ? s.v / max : 0;
  }
  return { days, repos: names, max, total: days.reduce((a, d) => a + d.total, 0), empty: max === 0 };
}

const fmt = (key, v) => (key === "cost" ? "$" + v.toFixed(2) : String(Math.round(v)));
const W = 600;
const H = 160;
const BASE = H - 4;

function chartSvg(m, key, what) {
  const n = m.days.length;
  const slot = W / n;
  const bw = Math.max(2, slot * 0.64);
  const bars = m.days.map((d, i) => {
    let y = BASE;
    const x = i * slot + (slot - bw) / 2;
    return html`<g>${d.segs.map((s) => {
      const h = s.h * (BASE - 8);
      y -= h;
      return html`<rect class="seg c${m.repos.indexOf(s.repo) % 6}" x="${x.toFixed(1)}" y="${y.toFixed(1)}" width="${bw.toFixed(1)}" height="${h.toFixed(1)}"><title>${d.day} ${s.repo} ${fmt(key, s.v)}</title></rect>`;
    })}</g>`;
  });
  return html`<svg class="bchart" viewBox="0 0 ${W} ${H}" role="img" aria-label="${what}">${bars}<line class="base" x1="0" x2="${W}" y1="${BASE}" y2="${BASE}"/></svg>`;
}

function chartPane(brain, tab, now) {
  const key = tab === "spend" ? "cost" : "n";
  const sec = obj(obj(brain)[tab]);
  const n = Number.isInteger(sec.days) && sec.days > 0 && sec.days <= 366 ? sec.days : DAYS[tab];
  const m = chartModel(sec.repos, n, now, key);
  const span = `last ${n} days`;
  const noun = tab === "spend" ? "spend recorded" : "commits";
  if (m.empty) {
    return html`<div class="bpane"><h2>${LABEL[tab]} <span class="span">${span}</span></h2><p class="empty">${tab === "spend" ? "No spend recorded" : "No commits"} in the ${span}</p></div>`;
  }
  const first = m.days[0].day;
  const last = m.days[n - 1].day;
  return html`<div class="bpane"><h2>${LABEL[tab]} <span class="span">${span}</span></h2>
    <p class="btot">${fmt(key, m.total)} <span class="lab">${noun}, peak day ${fmt(key, m.max)}</span></p>
    ${tab === "spend" ? html`<p class="quiet">Covers repos with loops in the current run window.</p>` : ""}
    ${chartSvg(m, key, `${LABEL[tab]} per day, ${span}`)}
    <div class="baxis"><span>${first}</span><span>${last}</span></div>
    <ul class="blegend">${m.repos.map((r, i) => html`<li><i class="sw c${i % 6}"></i>${r}</li>`)}</ul></div>`;
}

function problemsPane() {
  return html`<div class="bpane"><h2>Problems</h2>
    <p class="empty">Problems comes with Measuring (#51).</p>
    <p class="quiet">Measuring will score finished steps and show what keeps going wrong, so the Brain can point at it.</p></div>`;
}

/** The whole page as a template. ui: {tab} (default "spend"). */
export function brainView(state, now, ui) {
  const tab = TABS.includes(obj(ui).tab) ? ui.tab : "spend";
  const brain = obj(state).brain;
  return html`<div class="brain">
    <div class="bbtns">${TABS.map((t) => html`<button class="bbtn ${t === tab ? "on" : ""}" data-tab="${t}" aria-pressed="${t === tab}"><span class="cube"><i></i></span><span class="bn">${LABEL[t]}</span></button>`)}</div>
    ${tab === "problems" ? problemsPane() : chartPane(brain, tab, now)}
  </div>`;
}

const inst = new WeakMap();

/** Fill el with the page. ctx: {state, now}. */
export function brainPage(el, ctx) {
  let p = inst.get(el);
  if (!p) {
    p = { ctx, ui: { tab: "spend" } };
    p.draw = () => mount(el, brainView(p.ctx.state, Date.now(), p.ui));
    el.addEventListener("click", (ev) => {
      const b = ev.target.closest && ev.target.closest("button[data-tab]");
      if (!b || !el.contains(b) || !TABS.includes(b.dataset.tab)) return;
      p.ui = { tab: b.dataset.tab };
      p.draw();
    });
    inst.set(el, p);
    el.dataset.page = "brain";
  }
  p.ctx = ctx;
  p.draw();
}
