// Pure image math for the parity run. Runs in node tests and inside Chromium (no imports, no node APIs).
// Images are RGBA byte arrays (w*h*4). A rect is {x, y, w, h}.

const CHANNEL = 40; // a pixel differs when any channel differs by more than this
const BLOCK = 32;

function masked(w, h, rects) {
  const m = new Uint8Array(w * h);
  for (const r of rects || []) {
    const x0 = Math.max(0, Math.floor(r.x)), y0 = Math.max(0, Math.floor(r.y));
    const x1 = Math.min(w, Math.ceil(r.x + r.w)), y1 = Math.min(h, Math.ceil(r.y + r.h));
    for (let y = y0; y < y1; y++) m.fill(1, y * w + x0, y * w + Math.max(x0, x1));
  }
  return m;
}

// ratio: differing share of the unmasked pixels. worstBlock: the largest differing share of any
// 32x32 block (edge blocks are smaller; masked pixels never differ). img: a diff picture (RGBA).
export function diffRGBA(a, b, w, h, rects) {
  const m = masked(w, h, rects);
  const img = new Uint8Array(w * h * 4);
  const bw = Math.ceil(w / BLOCK), bh = Math.ceil(h / BLOCK);
  const bd = new Float64Array(bw * bh), bn = new Float64Array(bw * bh);
  let diff = 0, total = 0;
  for (let y = 0; y < h; y++) {
    for (let x = 0; x < w; x++) {
      const p = y * w + x, i = p * 4, k = ((y / BLOCK) | 0) * bw + ((x / BLOCK) | 0);
      bn[k]++;
      if (m[p]) {
        img[i] = 40; img[i + 1] = 40; img[i + 2] = 90; img[i + 3] = 255;
        continue;
      }
      total++;
      const d = Math.abs(a[i] - b[i]) > CHANNEL || Math.abs(a[i + 1] - b[i + 1]) > CHANNEL || Math.abs(a[i + 2] - b[i + 2]) > CHANNEL || Math.abs(a[i + 3] - b[i + 3]) > CHANNEL;
      if (d) {
        diff++;
        bd[k]++;
        img[i] = 255; img[i + 1] = 0; img[i + 2] = 60; img[i + 3] = 255;
      } else {
        const g = (a[i] + a[i + 1] + a[i + 2]) / 3 / 4;
        img[i] = img[i + 1] = img[i + 2] = g; img[i + 3] = 255;
      }
    }
  }
  let worstBlock = 0;
  for (let k = 0; k < bd.length; k++) if (bn[k] > 0) worstBlock = Math.max(worstBlock, bd[k] / bn[k]);
  return { ratio: total ? diff / total : 0, worstBlock, img };
}

// The bounding box of rects, or null for none.
export function unionRects(rs) {
  if (!rs || !rs.length) return null;
  let x0 = Infinity, y0 = Infinity, x1 = -Infinity, y1 = -Infinity;
  for (const r of rs) {
    x0 = Math.min(x0, r.x); y0 = Math.min(y0, r.y);
    x1 = Math.max(x1, r.x + r.w); y1 = Math.max(y1, r.y + r.h);
  }
  return { x: x0, y: y0, w: x1 - x0, h: y1 - y0 };
}

const median = (xs) => {
  const s = Uint8Array.from(xs).sort();
  return s[s.length >> 1];
};

// The share of pixels in rect more than 24 (in any channel) from the rect's median colour.
export function ink(rgba, w, h, rect) {
  const x0 = Math.max(0, Math.floor(rect.x)), y0 = Math.max(0, Math.floor(rect.y));
  const x1 = Math.min(w, Math.ceil(rect.x + rect.w)), y1 = Math.min(h, Math.ceil(rect.y + rect.h));
  const n = Math.max(0, x1 - x0) * Math.max(0, y1 - y0);
  if (!n) return 0;
  const ch = [[], [], []];
  for (let y = y0; y < y1; y++) for (let x = x0; x < x1; x++) for (let c = 0; c < 3; c++) ch[c].push(rgba[(y * w + x) * 4 + c]);
  const med = ch.map(median);
  let k = 0;
  for (let y = y0; y < y1; y++) {
    for (let x = x0; x < x1; x++) {
      const i = (y * w + x) * 4;
      if (Math.abs(rgba[i] - med[0]) > 24 || Math.abs(rgba[i + 1] - med[1]) > 24 || Math.abs(rgba[i + 2] - med[2]) > 24) k++;
    }
  }
  return k / n;
}
