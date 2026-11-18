// The Home 3D scenes (three.js, vendored): fleet view, loops gyroscope, builds towers.
// What to draw comes from ../scene.js (pure); this file only turns those descriptions into meshes.
// One render when a scene is still (nothing running, or Calm); a frame loop only while something runs.
// Missing WebGL or a failed import leaves the slot empty: no throw.
import { fleetModel, loopsModel, buildsModel } from "../scene.js";

const ROLE = [0xc678dd, 0xff7eb6, 0x5b9cff, 0x3fb8af, 0x4fc1e9, 0xe3f1a6];
const MINT = 0xa8efdf, RUN = 0xe59039, DIM = 0x5d7880, BAD = 0xe6493e;
const CUBE = { done: MINT, running: RUN, pending: DIM, failed: BAD };
const LAYERS = 8;
const JOBS_EVERY = 10000;

let threeP = null;
const loadThree = () => (threeP = threeP || import("../vendor/three/three.module.min.js").catch(() => null));

const MODELS = { fleet: fleetModel, loops: loopsModel, builds: buildsModel };
const CAM = { fleet: [0, 2.6, 6.2], loops: [0, 0.4, 4.2], builds: [0, 2.4, 5.2] };

// The phone draws every head as its still frame, like Calm.
const isCalm = (doc) => !!(doc.body && doc.body.classList && doc.body.classList.contains("phone")) || !!(doc.documentElement && doc.documentElement.classList.contains("calm")) ||
  !!(doc.defaultView && doc.defaultView.matchMedia && doc.defaultView.matchMedia("(prefers-reduced-motion: reduce)").matches);

/** Fill a Group from a model. Everything made goes in `own` so it can be disposed. */
function build(T, kind, model, own) {
  const g = new T.Group();
  const line = (geo, color, op) => {
    const m = new T.LineBasicMaterial({ color, transparent: true, opacity: op });
    own.push(geo, m);
    return new T.LineSegments(geo, m);
  };
  const box = (w, h, d, color, op) => {
    const bg = new T.BoxGeometry(w, h, d);
    const eg = new T.EdgesGeometry(bg);
    bg.dispose();
    return line(eg, color, op);
  };
  const circle = (r, color, op) => {
    const pts = [];
    for (let i = 0; i < 64; i++) {
      const a = (i / 64) * Math.PI * 2, b = ((i + 1) / 64) * Math.PI * 2;
      pts.push(Math.cos(a) * r, 0, Math.sin(a) * r, Math.cos(b) * r, 0, Math.sin(b) * r);
    }
    const geo = new T.BufferGeometry();
    geo.setAttribute("position", new T.Float32BufferAttribute(pts, 3));
    return line(geo, color, op);
  };
  if (kind === "fleet") {
    const nT = model.towers.length;
    model.towers.forEach((t, i) => {
      const h = 0.25 + Math.min(t.n, 20) * 0.1;
      const b = box(0.4, h, 0.4, MINT, 0.7);
      b.position.set((i - (nT - 1) / 2) * 0.7, h / 2 - 0.5, -1.2);
      g.add(b);
    });
    model.orbs.forEach((o, i) => {
      const geo = new T.EdgesGeometry(new T.SphereGeometry(0.1, 8, 6));
      const s = line(geo, ROLE[i % ROLE.length], 1);
      const a = (i / Math.max(1, model.orbs.length)) * Math.PI * 2;
      s.position.set(Math.cos(a) * 1.7, 0.9 + (i % 3) * 0.25, Math.sin(a) * 1.7 - 0.6);
      g.add(s);
    });
    const nR = model.runners.length;
    model.runners.forEach((r, i) => {
      const x = (i - (nR - 1) / 2) * 1.1;
      const base = circle(0.45, r.busy ? RUN : MINT, r.busy ? 0.7 : 0.25);
      base.position.set(x, -0.5, 1.2);
      g.add(base);
      r.cubes.forEach((c, k) => {
        const cb = box(0.16, 0.16, 0.16, CUBE[c] || DIM, 0.95);
        cb.position.set(x + ((k % 3) - 1) * 0.2, -0.38 + Math.floor(k / 3) * 0.2, 1.2);
        g.add(cb);
      });
    });
  } else if (kind === "loops") {
    const core = box(0.25, 0.25, 0.25, MINT, model.rings.length ? 0.9 : 0.3);
    g.add(core);
    model.rings.forEach((r, i) => {
      const ring = circle(1.4 - Math.min(i, 8) * 0.13, ROLE[i % ROLE.length], 0.85);
      ring.rotation.set(Math.PI / 2 + i * 0.5, i * 0.7, 0);
      ring.userData.spin = 0.5 + i * 0.17;
      g.add(ring);
    });
  } else {
    const n = model.towers.length;
    model.towers.forEach((t, i) => {
      const x = (i - (n - 1) / 2) * 0.9;
      const ghost = box(0.5, LAYERS * 0.16, 0.5, MINT, t.busy ? 0.25 : 0.4);
      ghost.position.set(x, 0, 0);
      g.add(ghost);
      const filled = Math.ceil(t.height * LAYERS - 1e-9);
      for (let k = 0; k < filled; k++) {
        const l = box(0.5, 0.14, 0.5, RUN, 0.9);
        l.position.set(x, -LAYERS * 0.08 + 0.08 + k * 0.16, 0);
        g.add(l);
      }
    });
  }
  return g;
}

function makeScene(T, kind, canvas) {
  let renderer;
  try {
    renderer = new T.WebGLRenderer({ canvas, antialias: true, alpha: true });
  } catch (e) {
    return null;
  }
  const scene = new T.Scene();
  const cam = new T.PerspectiveCamera(40, 2, 0.1, 50);
  cam.position.set(...CAM[kind]);
  cam.lookAt(0, 0, 0);
  let group = null, own = [], raf = 0, model = null, last = 0, dead = false;

  const size = () => {
    const w = canvas.clientWidth || 300, h = canvas.clientHeight || 150;
    renderer.setPixelRatio(Math.min((canvas.ownerDocument.defaultView && canvas.ownerDocument.defaultView.devicePixelRatio) || 1, 2));
    renderer.setSize(w, h, false);
    cam.aspect = w / h;
    cam.updateProjectionMatrix();
  };
  const render = () => { if (!dead) renderer.render(scene, cam); };
  const frame = (t) => {
    raf = 0;
    if (dead || !model || model.still || !canvas.isConnected) return;
    const dt = Math.min((t - last) / 1000 || 0, 0.1);
    last = t;
    if (kind === "loops") group.children.forEach((c) => { if (c.userData.spin) c.rotation.y += dt * c.userData.spin; });
    else group.rotation.y += dt * 0.15;
    render();
    raf = canvas.ownerDocument.defaultView.requestAnimationFrame(frame);
  };
  const clear = () => {
    if (group) scene.remove(group);
    own.forEach((o) => o.dispose());
    own = [];
    group = null;
  };
  const ro = typeof ResizeObserver === "function" ? new ResizeObserver(() => { if (!dead) { size(); render(); } }) : null;
  if (ro) ro.observe(canvas);
  size();
  return {
    update(m) {
      if (dead) return;
      model = m;
      clear();
      group = build(T, kind, m, own);
      scene.add(group);
      size();
      render();
      if (!m.still && !raf && canvas.isConnected) { last = 0; raf = canvas.ownerDocument.defaultView.requestAnimationFrame(frame); }
    },
    dispose() {
      dead = true;
      if (raf) canvas.ownerDocument.defaultView.cancelAnimationFrame(raf);
      raf = 0;
      if (ro) ro.disconnect();
      clear();
      renderer.dispose();
    },
  };
}

const pages = new WeakMap();

/** Put a canvas in every [data-scene] slot under el and draw state into them. Safe to call on every repaint. */
export function scenesAttach(el, state) {
  const doc = el.ownerDocument;
  let p = pages.get(el);
  if (!p) {
    p = { slots: {}, jobs: new Map(), fetched: 0, state, gone: false };
    pages.set(el, p);
  }
  p.state = state;
  if (p.gone) return;
    const calm = isCalm(doc);
  loadThree().then((T) => {
    if (!T || p.gone) return;
    for (const slot of el.querySelectorAll("[data-scene]")) {
      const kind = slot.dataset.scene;
      if (!MODELS[kind]) continue;
      let s = p.slots[kind];
      if (s === undefined) {
        const canvas = doc.createElement("canvas");
        canvas.className = "scene-canvas";
        canvas.setAttribute("aria-hidden", "true");
        s = p.slots[kind] = { canvas, scene: null, tried: false };
      }
      if (s.canvas.parentNode !== slot) slot.appendChild(s.canvas);
      if (!s.tried) {
        s.tried = true;
        try { s.scene = makeScene(T, kind, s.canvas); } catch (e) { s.scene = null; }
        if (!s.scene) s.canvas.remove();
      }
      if (s.scene) s.scene.update(MODELS[kind]({ ...p.state, jobs: Object.fromEntries(p.jobs) }, { calm }));
    }
  });
  pullJobs(p, el, state);
}

// Task 8 jobs for the active runs a runner took; refreshed at most every JOBS_EVERY ms, only while a run is active.
function pullJobs(p, el, state) {
  const win = el.ownerDocument.defaultView;
  const f = win && win.fetch ? win.fetch.bind(win) : null;
  const b = state && state.builds && typeof state.builds === "object" ? state.builds : {};
  const ids = (Array.isArray(b.active) ? b.active : []).filter((r) => r && r.runner && Number.isFinite(r.id)).map((r) => r.id);
  for (const id of [...p.jobs.keys()]) if (!ids.includes(id)) p.jobs.delete(id);
  if (!f || !ids.length || p.busy || Date.now() - p.fetched < JOBS_EVERY) return;
  p.busy = true;
  p.fetched = Date.now();
  Promise.all(ids.map((id) => f("/api/builds/" + id + "/jobs").then((r) => (r.ok ? r.json() : null)).then((j) => { if (Array.isArray(j)) p.jobs.set(id, j); }).catch(() => {})))
    .then(() => { p.busy = false; if (!p.gone) scenesAttach(el, p.state); });
}

/** Cancel frames and free every renderer and geometry of el's scenes (the page is unmounting). */
export function scenesStop(el) {
  const p = pages.get(el);
  if (!p) return;
  p.gone = true;
  for (const s of Object.values(p.slots)) {
    if (s.scene) s.scene.dispose();
    s.canvas.remove();
  }
  pages.delete(el);
}
