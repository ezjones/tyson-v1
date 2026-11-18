// The shell: top mark, sidebar, window manager (tile modes, float, workspaces), Alt keys,
// power-on once per session and the detail reveal. The state functions are pure and take
// injected storage so node can test them; createShell is the DOM part and needs a document.
import { html, mount } from "./html.js";
import { href } from "./router.js";
import { loopsPage } from "./pages/loops.js";
import { logPage } from "./pages/log.js";
import { detailPage, detailStop } from "./pages/detail.js";
import { buildsPage, buildsStop } from "./pages/builds.js";
import { buildPage, buildStop } from "./pages/build.js";
import { backlogPage, backlogStop } from "./pages/backlog.js";
import { homePage, homeStop } from "./pages/home.js";
import { brainPage } from "./pages/brain.js";
import { itemPage } from "./pages/item.js";
import { loadPrefs, savePrefs, applyPrefs, settingsView, setPref } from "./settings.js";

/** Under this width the shell is one column with a top text nav: no tiles, no float, no Alt keys. */
export const PHONE_MAX = 900;
export const layoutFor = (width) => (width < PHONE_MAX ? "phone" : "desk");

export const LAYOUT_KEY = "tyson-layout";
export const POWER_KEY = "tyson-poweron";
const GAP = 12;
const LAYOUTS = ["dwindle", "master", "grid"];

export const NAV = [
  { id: "home", label: "Home", ws: 1 },
  { id: "loops", label: "Loops", ws: 2 },
  { id: "builds", label: "Builds", ws: 3 },
  { id: "backlog", label: "Backlog", ws: 4 },
  { id: "brain", label: "Brain", ws: 5 },
  { id: "settings", label: "Settings", ws: 0 },
];
const PAGE_KEYS = NAV.map((n) => n.id);
const TITLE = Object.fromEntries(NAV.map((n) => [n.id, n.label]));

// Which page window a route lives in.
export const ROUTE_PAGE = {
  home: "home", log: "loops", loops: "loops", loop: "loops", step: "loops",
  builds: "builds", build: "builds", backlog: "backlog", item: "backlog", brain: "brain",
};

/** Page bodies. Later tasks replace these; today each says its own name. */
export const PAGES = Object.fromEntries(NAV.map((n) => [n.id, () => html`<h2 class="ph">${n.label}</h2>`]));

// ---- footer ----

/** The sidebar footer: hub link from the store's status, runners online/total from builds. */
export function footerModel(status, builds) {
  const link = status === "reconnecting" ? "reconnecting" : "hub live";
  const rs = builds && Array.isArray(builds.runners) ? builds.runners : null;
  let runners = "no runner data";
  if (rs) runners = rs.length ? `${rs.filter((r) => r && r.online).length}/${rs.length} runners online` : "no runners";
  return { link, runners };
}

// ---- layout state ----

function floatDefaults() {
  const o = {};
  PAGE_KEYS.forEach((k, i) => {
    o[k] = { x: 16 + i * 40, y: 16 + i * 30, w: 560, h: 420, open: i < 2 ? 1 : 0 };
  });
  return o;
}

export function freshLayout() {
  return {
    mode: "tile", layout: "dwindle", ratio: 0.5, ws: 1, full: null,
    wss: { 1: ["home"], 2: ["loops"], 3: ["builds"], 4: ["backlog"], 5: ["brain"] },
    apps: floatDefaults(),
  };
}

const num = (v) => typeof v === "number" && Number.isFinite(v);

function valid(l) {
  if (!l || typeof l !== "object" || Array.isArray(l)) return false;
  if (l.mode !== "tile" && l.mode !== "float") return false;
  if (!LAYOUTS.includes(l.layout)) return false;
  if (!num(l.ratio) || l.ratio < 0.2 || l.ratio > 0.75) return false;
  if (!Number.isInteger(l.ws) || l.ws < 1 || l.ws > 5) return false;
  if (l.full !== null && !PAGE_KEYS.includes(l.full)) return false;
  if (!l.wss || typeof l.wss !== "object") return false;
  for (let w = 1; w <= 5; w++) if (!Array.isArray(l.wss[w]) || !l.wss[w].every((k) => PAGE_KEYS.includes(k))) return false;
  if (!l.apps || typeof l.apps !== "object") return false;
  for (const k of PAGE_KEYS) {
    const a = l.apps[k];
    if (!a || !num(a.x) || !num(a.y) || !num(a.w) || !num(a.h) || (a.open !== 0 && a.open !== 1)) return false;
  }
  return true;
}

export function loadLayout(storage) {
  try {
    const l = JSON.parse(storage.getItem(LAYOUT_KEY));
    return valid(l) ? l : freshLayout();
  } catch (e) {
    return freshLayout();
  }
}

export function saveLayout(storage, l) {
  try {
    storage.setItem(LAYOUT_KEY, JSON.stringify(l));
  } catch (e) { /* private mode or full: the layout just is not kept */ }
}

/** Once per session: true the first time, false after (and when storage is unusable). */
export function powerOnOnce(session) {
  try {
    if (session.getItem(POWER_KEY) === "1") return false;
    session.setItem(POWER_KEY, "1");
    return true;
  } catch (e) {
    return false;
  }
}

// ---- tiling ----

/** n rectangles filling [GAP, W-GAP] x [GAP, H-GAP] for l.layout (dwindle, master, grid). */
export function tileRects(l, n, W, H) {
  const X = GAP, Y = GAP, w0 = W - 2 * GAP, h0 = H - 2 * GAP, G = GAP, r = l.ratio;
  const out = [];
  if (n < 1) return out;
  if (n === 1) return [{ x: X, y: Y, w: w0, h: h0 }];
  if (l.layout === "grid") {
    const cols = Math.ceil(Math.sqrt(n)), rows = Math.ceil(n / cols);
    let i = 0;
    for (let ro = 0; ro < rows; ro++) {
      const inRow = Math.min(cols, n - i), cw = (w0 - G * (inRow - 1)) / inRow, rh = (h0 - G * (rows - 1)) / rows;
      for (let co = 0; co < inRow; co++, i++) out.push({ x: X + co * (cw + G), y: Y + ro * (rh + G), w: cw, h: rh });
    }
    return out;
  }
  if (l.layout === "master") {
    const mw = w0 * r - G / 2;
    out.push({ x: X, y: Y, w: mw, h: h0 });
    const m = n - 1, sx = X + mw + G, sw = w0 - mw - G, cols = m > 3 ? 2 : 1, rows = Math.ceil(m / cols);
    let i = 0;
    for (let co = 0; co < cols; co++) {
      const cw = (sw - G * (cols - 1)) / cols, inCol = Math.min(rows, m - i), rh = (h0 - G * (inCol - 1)) / inCol;
      for (let ro = 0; ro < inCol; ro++, i++) out.push({ x: sx + co * (cw + G), y: Y + ro * (rh + G), w: cw, h: rh });
    }
    return out;
  }
  let a = { x: X, y: Y, w: w0, h: h0 };
  for (let i = 0; i < n; i++) {
    if (i === n - 1) { out.push(a); break; }
    const q = i === 0 ? r : 0.6;
    if (i % 2 === 0) {
      const w1 = a.w * q - G / 2;
      out.push({ x: a.x, y: a.y, w: w1, h: a.h });
      a = { x: a.x + w1 + G, y: a.y, w: a.w - w1 - G, h: a.h };
    } else {
      const h1 = a.h * q - G / 2;
      out.push({ x: a.x, y: a.y, w: a.w, h: h1 });
      a = { x: a.x, y: a.y + h1 + G, w: a.w, h: a.h - h1 - G };
    }
  }
  return out;
}

/** Alt+key in tile mode: 1-5 workspace, l next layout, f full-screen toggle. Returns l itself when nothing applies. */
export function altKey(l, key, focused) {
  if (l.mode !== "tile") return l;
  const k = String(key).toLowerCase();
  if (["1", "2", "3", "4", "5"].includes(k)) return { ...l, ws: +k, full: null };
  if (k === "l") return { ...l, layout: LAYOUTS[(LAYOUTS.indexOf(l.layout) + 1) % LAYOUTS.length] };
  if (k === "f" && focused && l.wss[l.ws].includes(focused)) return { ...l, full: l.full === focused ? null : focused };
  return l;
}

// ---- the DOM shell ----

/**
 * createShell({doc, win, store, storage, session}) builds the page into doc and returns
 * {show(route), destroy()}. win defaults to doc.defaultView.
 */
export function createShell(deps) {
  const doc = deps.doc;
  const win = deps.win || doc.defaultView;
  const store = deps.store;
  const storage = deps.storage || win.localStorage;
  const session = deps.session || win.sessionStorage;

  let state = loadLayout(storage);
  let prefs = loadPrefs(storage);
  applyPrefs(doc, prefs, win.matchMedia && win.matchMedia.bind(win));
  let focusK = null;
  let z = 10;
  let lastSrc = null;
  let route = null;
  let phone = layoutFor(win.innerWidth) === "phone";
  let phoneKey = "home";

  const calm = () => doc.documentElement.classList.contains("calm") ||
    !!(win.matchMedia && win.matchMedia("(prefers-reduced-motion: reduce)").matches);

  mount(doc.getElementById("app"), html`
    <header id="bar"><button class="brand" data-home="1" aria-label="Go home">TYSON</button></header>
    <nav id="dock" aria-label="Sections"></nav>
    <main id="desk"></main>`);
  const desk = doc.getElementById("desk");
  const dock = doc.getElementById("dock");
  const gut = doc.createElement("div");
  gut.className = "gutter";
  desk.appendChild(gut);

  const save = () => saveLayout(storage, state);
  const wsOf = (k) => +(Object.keys(state.wss).find((w) => state.wss[w].includes(k)) || 0);
  const visible = () => (phone ? [phoneKey] : state.mode === "tile" ? state.wss[state.ws] : PAGE_KEYS.filter((k) => state.apps[k].open));
  const isOn = (n) => (phone ? n.id === phoneKey : n.ws ? (state.mode === "tile" ? state.ws === n.ws : state.wss[n.ws].some((k) => state.apps[k].open)) : visible().includes(n.id));

  // The loops window follows the route (Loops or Log) and the store; other windows are static for now.
  function paintBuilds() {
    const e = doc.getElementById("w-builds");
    if (!e || !route || ROUTE_PAGE[route.name] !== "builds") return;
    const body = e.querySelector(".wb");
    const ctx = { state: store.state, now: Date.now(), store, route, fetch: win.fetch ? win.fetch.bind(win) : undefined, confirm: win.confirm ? win.confirm.bind(win) : undefined };
    if (route.name === "build") {
      buildsStop(body);
      return buildPage(body, ctx);
    }
    buildStop(body);
    buildsPage(body, ctx);
  }

  function paintBacklog() {
    const e = doc.getElementById("w-backlog");
    if (!e || !route || ROUTE_PAGE[route.name] !== "backlog") return;
    const body = e.querySelector(".wb");
    const ctx = { state: store.state, now: Date.now(), route, fetch: win.fetch ? win.fetch.bind(win) : undefined, confirm: win.confirm ? win.confirm.bind(win) : undefined };
    if (route.name === "item") {
      backlogStop(body);
      return itemPage(body, ctx);
    }
    backlogPage(body, ctx);
  }

  function paintHome() {
    const e = doc.getElementById("w-home");
    if (!e) return;
    if (!route || ROUTE_PAGE[route.name] !== "home") return homeStop(e.querySelector(".wb"));
    homePage(e.querySelector(".wb"), { state: store.state, now: Date.now() });
  }

  function paintBrain() {
    const e = doc.getElementById("w-brain");
    if (!e || !route || ROUTE_PAGE[route.name] !== "brain") return;
    brainPage(e.querySelector(".wb"), { state: store.state, now: Date.now() });
  }

  function paint() {
    paintHome();
    paintBrain();
    paintBuilds();
    paintBacklog();
    const e = doc.getElementById("w-loops");
    if (!e || !route || ROUTE_PAGE[route.name] !== "loops") return;
    const body = e.querySelector(".wb");
    if (route.name === "loop" || route.name === "step") return detailPage(body, { route, state: store.state, store });
    detailStop(body);
    (route.name === "log" ? logPage : loopsPage)(body, { state: store.state, now: Date.now() });
  }

  // ---- sidebar ----
  function drawDock() {
    mount(dock, html`
      <div class="nvh"><span class="lab">Tyson</span></div>
      ${NAV.filter((n) => n.ws).map((n) => html`<button class="nv ${isOn(n) ? "open" : ""}" data-nav="${n.id}">${n.label}</button>`)}
      <div class="nvfoot">
        <button class="nv ${isOn(NAV[5]) ? "open" : ""}" data-nav="settings">Settings</button>
        <div id="foot"></div>
      </div>`);
    drawFoot();
  }
  function drawFoot() {
    const f = doc.getElementById("foot");
    if (!f) return;
    const m = footerModel(store.status, store.state.builds);
    mount(f, html`<div class="link ${m.link === "reconnecting" ? "bad" : ""}">${m.link}</div><div class="runners">${m.runners}</div>`);
  }

  // ---- windows ----
  function winEl(k) {
    let e = doc.getElementById("w-" + k);
    if (e) return e;
    e = doc.createElement("section");
    e.className = "win";
    e.id = "w-" + k;
    e.setAttribute("aria-label", TITLE[k]);
    e.style.display = "none";
    mount(e, html`<span class="cd a"></span><span class="cd b"></span><span class="cd c"></span><span class="cd d"></span>
      <div class="tb"><span class="nm">${TITLE[k]}</span><span class="ctl"><button data-max="${k}" class="tonly" aria-label="Full screen">+</button><button data-close="${k}" aria-label="Close">×</button></span></div>
      <div class="wb"></div>`);
    mount(e.querySelector(".wb"), k === "settings" ? settingsView(prefs) : PAGES[k]());
    desk.appendChild(e);
    if (win.ResizeObserver) {
      new win.ResizeObserver(() => {
        if (state.mode === "float" && e.style.display !== "none" && e.offsetWidth) {
          const a = state.apps[k];
          a.w = e.offsetWidth;
          a.h = e.offsetHeight;
          save();
        }
      }).observe(e);
    }
    drag(e, k);
    e.addEventListener("pointerdown", () => focus(e));
    return e;
  }
  function focus(e) {
    doc.querySelectorAll(".win").forEach((w) => w.classList.remove("focus"));
    e.classList.add("focus");
    e.style.zIndex = String(++z);
    focusK = e.id.slice(2);
  }
  function tile() {
    const list = state.wss[state.ws], W = desk.clientWidth, H = desk.clientHeight;
    const show = state.full && list.includes(state.full) ? [state.full] : list;
    list.forEach((k) => { if (!show.includes(k) && doc.getElementById("w-" + k)) winEl(k).style.display = "none"; });
    const rs = tileRects(state, show.length, W, H);
    show.forEach((k, i) => {
      const r = rs[i];
      Object.assign(winEl(k).style, { display: "flex", left: r.x + "px", top: r.y + "px", width: r.w + "px", height: r.h + "px" });
    });
    if (show.length > 1 && state.layout !== "grid") {
      Object.assign(gut.style, { display: "block", left: rs[0].x + rs[0].w + "px", top: GAP + "px", height: H - 2 * GAP + "px" });
    } else gut.style.display = "none";
  }
  function render() {
    doc.body.classList.toggle("phone", phone);
    if (phone) {
      doc.body.classList.remove("float");
      PAGE_KEYS.forEach((k) => {
        const e = doc.getElementById("w-" + k);
        if (e && k !== phoneKey) e.style.display = "none";
      });
      const e = winEl(phoneKey);
      Object.assign(e.style, { display: "flex", left: "", top: "", width: "", height: "" });
      gut.style.display = "none";
      return drawDock();
    }
    doc.body.classList.toggle("float", state.mode === "float");
    desk.classList.toggle("tile", state.mode === "tile");
    const vis = visible();
    PAGE_KEYS.forEach((k) => {
      const e = doc.getElementById("w-" + k);
      if (e && !vis.includes(k)) e.style.display = "none";
    });
    if (state.mode === "tile") tile();
    else {
      gut.style.display = "none";
      vis.forEach((k) => {
        const a = state.apps[k];
        Object.assign(winEl(k).style, { display: "flex", left: a.x + "px", top: a.y + "px", width: a.w + "px", height: a.h + "px" });
      });
    }
    drawDock();
    save();
  }

  // Open a page: its workspace in tile mode, its window in float mode.
  function open(k, src) {
    if (phone) {
      phoneKey = k;
      render();
      focus(winEl(k));
      return;
    }
    if (state.mode === "tile") {
      const w = wsOf(k);
      if (w) state.ws = w;
      else state.wss[state.ws].push(k);
      state.full = null;
    } else state.apps[k].open = 1;
    render();
    const e = winEl(k);
    focus(e);
    if (src) win.requestAnimationFrame(() => reveal(e, src));
  }
  function close(k) {
    if (phone) return;
    if (state.mode === "tile") {
      const w = wsOf(k);
      if (w) state.wss[w] = state.wss[w].filter((x) => x !== k);
      if (state.full === k) state.full = null;
    } else state.apps[k].open = 0;
    render();
  }

  // ---- drag, swap, gutter ----
  function drag(e, k) {
    const tb = e.querySelector(".tb");
    tb.addEventListener("pointerdown", (ev) => {
      if (phone || ev.target.closest("button")) return;
      focus(e);
      tb.setPointerCapture(ev.pointerId);
      const ox = ev.clientX - e.offsetLeft, oy = ev.clientY - e.offsetTop, sx = ev.clientX, sy = ev.clientY;
      let moving = false, target = null;
      const mv = (m) => {
        if (state.mode === "float") {
          const x = Math.max(-e.offsetWidth + 80, Math.min(desk.clientWidth - 80, m.clientX - ox));
          const y = Math.max(0, Math.min(desk.clientHeight - 32, m.clientY - oy));
          e.style.left = x + "px";
          e.style.top = y + "px";
          state.apps[k].x = x;
          state.apps[k].y = y;
          return;
        }
        if (!moving && Math.hypot(m.clientX - sx, m.clientY - sy) < 5) return;
        if (!moving) { moving = true; e.classList.add("dragging"); desk.classList.add("live"); }
        e.style.left = m.clientX - ox + "px";
        e.style.top = m.clientY - oy + "px";
        const hit = doc.elementsFromPoint(m.clientX, m.clientY).map((x) => x.closest && x.closest(".win")).find((w) => w && w !== e) || null;
        if (hit !== target) {
          if (target) target.classList.remove("target");
          target = hit;
          if (target) target.classList.add("target");
        }
      };
      const up = () => {
        tb.removeEventListener("pointermove", mv);
        tb.removeEventListener("pointerup", up);
        if (state.mode === "tile" && moving) {
          e.classList.remove("dragging");
          desk.classList.remove("live");
          if (target) {
            target.classList.remove("target");
            const l = state.wss[state.ws], a = l.indexOf(k), b = l.indexOf(target.id.slice(2));
            if (a >= 0 && b >= 0) [l[a], l[b]] = [l[b], l[a]];
          }
          win.requestAnimationFrame(tile);
        }
        save();
      };
      tb.addEventListener("pointermove", mv);
      tb.addEventListener("pointerup", up);
    });
  }
  gut.addEventListener("pointerdown", (ev) => {
    gut.setPointerCapture(ev.pointerId);
    desk.classList.add("live");
    const mv = (m) => {
      const left = desk.getBoundingClientRect().left;
      state.ratio = Math.max(0.2, Math.min(0.75, (m.clientX - left - GAP) / (desk.clientWidth - 2 * GAP)));
      tile();
    };
    const up = () => {
      gut.removeEventListener("pointermove", mv);
      gut.removeEventListener("pointerup", up);
      desk.classList.remove("live");
      save();
    };
    gut.addEventListener("pointermove", mv);
    gut.addEventListener("pointerup", up);
  });

  // ---- motion: the detail reveal and power-on ----
  function morph(a, b, dur) {
    const f = doc.createElement("div");
    f.className = "mframe";
    mount(f, html`<i></i><i></i><i></i><i></i>`);
    doc.body.appendChild(f);
    const kf = (r) => ({ left: r.left + "px", top: r.top + "px", width: r.width + "px", height: r.height + "px" });
    f.animate([{ ...kf(a), opacity: 0.4 }, { ...kf(b), opacity: 1 }], { duration: dur, easing: "cubic-bezier(.65,0,.2,1)", fill: "forwards" });
    win.setTimeout(() => f.animate([{ opacity: 1 }, { opacity: 0 }], { duration: 280, fill: "forwards" }), dur + 60);
    win.setTimeout(() => f.remove(), dur + 380);
  }
  // The frame and brackets fly from what was clicked to the pane, then the pane fades in and its blocks cascade.
  function reveal(el, src) {
    if (!el.animate || !src || !src.isConnected) return;
    if (win.matchMedia && win.matchMedia("(prefers-reduced-motion: reduce)").matches) return;
    if (calm()) { el.animate([{ opacity: 0 }, { opacity: 1 }], { duration: 160, easing: "ease-out" }); return; }
    const b = el.getBoundingClientRect(), a = src.getBoundingClientRect(), dur = 624, openMs = 442;
    el.style.visibility = "hidden";
    morph(a, b, dur);
    win.setTimeout(() => {
      el.style.visibility = "visible";
      el.animate([{ opacity: 0 }, { opacity: 1 }], { duration: openMs * 0.7, easing: "cubic-bezier(.2,.8,.2,1)" });
      const box = el.querySelector(".wb") || el;
      [...box.children].slice(0, 14).forEach((k, i) =>
        k.animate([{ opacity: 0, transform: "translateY(10px)" }, { opacity: 1, transform: "none" }],
          { duration: openMs * 1.3, delay: openMs * 0.25 + i * 34, easing: "cubic-bezier(.2,.8,.2,1)", fill: "backwards" }));
    }, dur * 0.85);
  }
  // First load of the session: each visible pane switches on like a monitor.
  function powerOn() {
    if (calm() || phone || !powerOnOnce(session)) return;
    visible().map((k) => doc.getElementById("w-" + k)).filter((e) => e && e.style.display !== "none" && e.animate).forEach((e, i) => {
      const r = e.getBoundingClientRect(), delay = i * 140;
      e.style.visibility = "hidden";
      const ln = doc.createElement("div");
      ln.className = "poweron-line";
      Object.assign(ln.style, { left: r.left + "px", top: r.top + r.height / 2 - 1 + "px", width: r.width + "px" });
      doc.body.appendChild(ln);
      ln.animate([{ transform: "scaleX(0)" }, { transform: "scaleX(1)" }], { duration: 300, delay, easing: "cubic-bezier(.65,0,.2,1)", fill: "forwards" });
      win.setTimeout(() => {
        e.style.visibility = "visible";
        e.animate([{ clipPath: "inset(50% 0 50% 0)", filter: "brightness(1.8)" }, { clipPath: "inset(0 0 0 0)", filter: "brightness(1)" }], { duration: 420, easing: "cubic-bezier(.2,.8,.2,1)" });
        ln.animate([{ opacity: 1 }, { opacity: 0 }], { duration: 380, fill: "forwards" });
        win.setTimeout(() => ln.remove(), 400);
      }, delay + 300);
    });
  }

  // ---- events ----
  function onClick(ev) {
    const t = ev.target.closest && ev.target.closest("button");
    if (!t) return;
    const d = t.dataset;
    lastSrc = t;
    if (d.pref) {
      const next = setPref(prefs, d.pref, d.val);
      if (next !== prefs) {
        prefs = next;
        savePrefs(storage, prefs);
        applyPrefs(doc, prefs, win.matchMedia && win.matchMedia.bind(win));
        const sw = doc.getElementById("w-settings");
        if (sw) mount(sw.querySelector(".wb"), settingsView(prefs));
      }
      lastSrc = null;
    } else if (d.nav) {
      if (d.nav === "settings") open("settings", t);
      else {
        if (phone) open(d.nav, t);
        win.location.hash = href(d.nav);
      }
    } else if (d.home) win.location.hash = href("home");
    else if (d.max) { state.full = state.full === d.max ? null : d.max; tile(); save(); }
    else if (d.close) close(d.close);
  }
  function onKey(ev) {
    if (phone || !ev.altKey) return;
    const next = altKey(state, ev.key, focusK);
    if (next === state) return;
    ev.preventDefault();
    state = next;
    render();
    const first = visible()[0];
    if (first && !(focusK && visible().includes(focusK))) focus(winEl(first));
  }
  const onResize = () => {
    const now = layoutFor(win.innerWidth) === "phone";
    if (now !== phone) { phone = now; render(); }
    else if (!phone && state.mode === "tile") tile();
  };
  doc.addEventListener("click", onClick);
  doc.addEventListener("keydown", onKey);
  win.addEventListener("resize", onResize);
  const unsub = store.subscribe(() => { drawFoot(); paint(); });

  render();
  const first = visible()[0];
  if (first) focus(winEl(first));
  powerOn();

  return {
    // Bring up the page a route belongs to. An unknown route is home.
    show(r) {
      const k = ROUTE_PAGE[r && r.name] || "home";
      const src = lastSrc;
      lastSrc = null;
      route = r;
      open(k, src);
      paint();
    },
    destroy() {
      doc.removeEventListener("click", onClick);
      doc.removeEventListener("keydown", onKey);
      win.removeEventListener("resize", onResize);
      unsub();
    },
  };
}
