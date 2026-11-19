// html.js: the one place markup is built and the one place innerHTML is set.
// Every interpolated value is escaped (text and double-quoted attribute
// context), so always quote attributes: <a title="${x}">.

/** Names of the icons under icons/ (the hub's icon set). */
export const ICONS = [
  "alert", "compare", "coordinator", "done", "external", "gate", "hourglass",
  "implementer", "land", "pause", "play", "restart", "reviewer", "ring", "stop", "you",
];

export class Tpl {
  constructor(s) {
    this.s = s;
  }
  toString() {
    return this.s;
  }
}

const ESC = { "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;", "`": "&#96;" };

export function esc(v) {
  return String(v).replace(/[&<>"'`]/g, (c) => ESC[c]);
}

function part(v) {
  if (v === null || v === undefined || v === false) return "";
  if (v instanceof Tpl) return v.s;
  if (Array.isArray(v)) return v.map(part).join("");
  return esc(v);
}

export function html(strings, ...vals) {
  let out = strings[0];
  for (let i = 0; i < vals.length; i++) out += part(vals[i]) + strings[i + 1];
  return new Tpl(out);
}

/** raw(name): an icon from the embedded set, as an <img>; any other name throws. */
export function raw(name) {
  if (!ICONS.includes(name)) throw new Error("unknown icon: " + name);
  return new Tpl(`<img class="ic" src="/static/icons/${name}.svg" alt="">`);
}

/** attrURL(u): u for http(s), same-page # and same-origin / URLs, else "#". */
export function attrURL(u) {
  if (typeof u !== "string") return "#";
  const s = u.trim();
  if (/[\u0000-\u001f\u007f\\]/.test(s)) return "#";
  if (/^https?:\/\/[^/\s]/i.test(s)) return s;
  if (s.startsWith("#")) return s;
  if (s.startsWith("/") && !s.startsWith("//")) return s;
  return "#";
}

/** mount(el, tpl): the only innerHTML assignment in the page. */
export function mount(el, tpl) {
  if (!(tpl instanceof Tpl)) throw new Error("mount needs an html`` template");
  el.innerHTML = tpl.s;
}

const WHERE = ["beforebegin", "afterbegin", "beforeend", "afterend"];

/** mountAppend(el, tpl, where): the only insertAdjacentHTML in the page. */
export function mountAppend(el, tpl, where) {
  if (!(tpl instanceof Tpl)) throw new Error("mountAppend needs an html`` template");
  if (!WHERE.includes(where)) throw new Error("mountAppend: unknown position " + where);
  el.insertAdjacentHTML(where, tpl.s);
}
