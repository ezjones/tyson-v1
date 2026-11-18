// md.js: light markdown -> html``. Headings, nested lists, checkboxes, fenced code, inline code,
// bold/italic and http(s) links. Everything goes through the escaping html helper: raw HTML in the
// source, and links with any other scheme, stay visible as plain text.
import { html } from "./html.js";

const MAX_DEPTH = 8;

/** The url when it is an http or https URL with no spaces or control characters, else "". */
export function httpURL(u) {
  if (typeof u !== "string") return "";
  const s = u.trim();
  if (/[\u0000-\u001f\u007f\s\\]/.test(s)) return "";
  return /^https?:\/\/[^/]/i.test(s) ? s : "";
}

const INLINE = /`([^`\n]+)`|\[([^\]\n]*)\]\(([^)\s]*)\)|\*\*([^*\n]+)\*\*|\*([^*\s][^*\n]*)\*/g;

function inline(s) {
  const out = [];
  let last = 0;
  INLINE.lastIndex = 0;
  let m;
  while ((m = INLINE.exec(s)) !== null) {
    if (m.index > last) out.push(s.slice(last, m.index));
    if (m[1] !== undefined) out.push(html`<code>${m[1]}</code>`);
    else if (m[2] !== undefined) {
      const url = httpURL(m[3]);
      out.push(url ? html`<a href="${url}" target="_blank" rel="noopener noreferrer nofollow">${m[2] || url}</a>` : m[0]);
    } else if (m[4] !== undefined) out.push(html`<strong>${m[4]}</strong>`);
    else out.push(html`<em>${m[5]}</em>`);
    last = m.index + m[0].length;
  }
  if (last < s.length) out.push(s.slice(last));
  return out;
}

const FENCE = /^\s{0,3}```/;
const HEAD = /^(#{1,6})\s+(.*)$/;
const ITEM = /^(\s*)([-*+]|\d{1,9}[.)])\s+(.*)$/;

function itemBody(text) {
  const c = /^\[([ xX])\]\s+(.*)$/.exec(text);
  if (!c) return inline(text);
  const on = c[1] !== " ";
  return [html`<span class="cb ${on ? "cb-on" : ""}" role="img" aria-label="${on ? "done" : "not done"}">${on ? "☑" : "☐"}</span> `, inline(c[2])];
}

// items: [{indent, ordered, text}] -> nested <ul>/<ol>, by indentation.
function renderList(items) {
  const root = { kids: [], ordered: items[0].ordered };
  const stack = [{ indent: items[0].indent, list: root }];
  for (const it of items) {
    while (stack.length > 1 && it.indent < stack[stack.length - 1].indent) stack.pop();
    let top = stack[stack.length - 1];
    if (it.indent > top.indent && top.list.kids.length && stack.length < MAX_DEPTH) {
      const parent = top.list.kids[top.list.kids.length - 1];
      const sub = { kids: [], ordered: it.ordered };
      parent.sub = parent.sub || [];
      parent.sub.push(sub);
      top = { indent: it.indent, list: sub };
      stack.push(top);
    }
    top.list.kids.push({ text: it.text });
  }
  const draw = (l) => {
    const kids = l.kids.map((k) => html`<li>${itemBody(k.text)}${(k.sub || []).map(draw)}</li>`);
    return l.ordered ? html`<ol>${kids}</ol>` : html`<ul>${kids}</ul>`;
  };
  return draw(root);
}

/** md(text) -> an html`` template. Non-strings render as nothing. */
export function md(src) {
  if (typeof src !== "string" || !src) return html`<article class="md"></article>`;
  const lines = src.replace(/\r\n?/g, "\n").split("\n");
  const blocks = [];
  let i = 0;
  while (i < lines.length) {
    const ln = lines[i];
    if (!ln.trim()) { i++; continue; }
    if (FENCE.test(ln)) {
      const code = [];
      i++;
      while (i < lines.length && !FENCE.test(lines[i])) code.push(lines[i++]);
      i++;
      blocks.push(html`<pre class="mcode"><code>${code.join("\n")}</code></pre>`);
      continue;
    }
    const h = HEAD.exec(ln);
    if (h) {
      const lv = Math.min(h[1].length + 2, 6);
      blocks.push(lv === 3 ? html`<h3 class="mh">${inline(h[2])}</h3>` : lv === 4 ? html`<h4 class="mh">${inline(h[2])}</h4>` : lv === 5 ? html`<h5 class="mh">${inline(h[2])}</h5>` : html`<h6 class="mh">${inline(h[2])}</h6>`);
      i++;
      continue;
    }
    if (ITEM.test(ln)) {
      const items = [];
      while (i < lines.length) {
        const m = ITEM.exec(lines[i]);
        if (!m) break;
        items.push({ indent: m[1].replace(/\t/g, "    ").length, ordered: /\d/.test(m[2]), text: m[3] });
        i++;
      }
      blocks.push(renderList(items));
      continue;
    }
    const para = [];
    while (i < lines.length && lines[i].trim() && !FENCE.test(lines[i]) && !HEAD.test(lines[i]) && !ITEM.test(lines[i])) para.push(lines[i++]);
    blocks.push(html`<p>${para.map((p, k) => [k ? html`<br>` : "", inline(p)])}</p>`);
  }
  return html`<article class="md">${blocks}</article>`;
}
