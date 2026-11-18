// A windowed list: only the rows in view plus an overscan are in the DOM.
// windowRange is pure; mountList(el, {rowH, overscan, render}) drives a scroll container el
// (anything html.js can mount into, with clientHeight, scrollTop and addEventListener, so node can fake it).
import { html, mount } from "./html.js";

export function windowRange(total, scrollTop, viewH, rowH, overscan = 6) {
  const n = Math.max(0, total | 0);
  if (!n || !(rowH > 0)) return { start: 0, end: 0 };
  const top = Math.max(0, Number.isFinite(scrollTop) ? scrollTop : 0);
  const h = Math.max(rowH, Number.isFinite(viewH) ? viewH : 0);
  const end = Math.min(n, Math.ceil((top + h) / rowH) + overscan);
  const start = Math.max(0, Math.min(Math.floor(top / rowH) - overscan, end));
  return { start, end };
}

/** render(row, index) must return an html`` template of one rowH-high element. */
export function mountList(el, { rowH, overscan = 6, render }) {
  let rows = [];
  const draw = () => {
    const { start, end } = windowRange(rows.length, el.scrollTop, el.clientHeight || 400, rowH, overscan);
    const items = [];
    for (let i = start; i < end; i++) items.push(render(rows[i], i));
    mount(el, html`<div class="vl" style="height:${rows.length * rowH}px"><div class="vi" style="top:${start * rowH}px">${items}</div></div>`);
  };
  el.addEventListener("scroll", draw);
  return {
    set(next) {
      rows = Array.isArray(next) ? next : [];
      draw();
    },
    destroy() {
      if (el.removeEventListener) el.removeEventListener("scroll", draw);
    },
  };
}
