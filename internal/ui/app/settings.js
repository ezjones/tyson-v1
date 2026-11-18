// Settings: the preferences, their defaults and how they land on the page.
// Palettes change only chrome variables (css/palettes.css); data colours are fixed in base.css.
import { html } from "./html.js";

export const PREFS_KEY = "tyson-prefs";

export const DEFAULTS = {
  palette: "teal", font: "Titillium Web", mono: "JetBrains Mono",
  retro: false, sweep: true, texture: "dots", motion: "full",
};

/** The data colours (roles, states). No palette sets any of these. */
export const DATA_VARS = ["--orange", "--red", "--crit"];

export const OPTIONS = {
  palettes: [
    { id: "teal", label: "Teal", sw: "#a8efdf" }, { id: "amber", label: "Amber", sw: "#f6c08f" },
    { id: "graphite", label: "Graphite", sw: "#e2e6e8" }, { id: "arc", label: "Arc", sw: "#7fe3ff" },
    { id: "blueprint", label: "Blueprint", sw: "#5ad8f5" }, { id: "nebula", label: "Nebula", sw: "#6cc8ff" },
    { id: "void", label: "Void", sw: "#9fd8db" }, { id: "glass", label: "Glass", sw: "#cfeaff" },
  ],
  fonts: ["Titillium Web", "Chakra Petch", "Jura", "Oxanium", "Rajdhani"],
  monos: ["JetBrains Mono", "Share Tech Mono"],
  textures: [{ id: "dots", label: "Dots and scanlines" }, { id: "none", label: "None" }],
  motions: [{ id: "full", label: "Full" }, { id: "calm", label: "Calm" }],
};

const CHECK = {
  palette: (v) => OPTIONS.palettes.some((p) => p.id === v),
  font: (v) => OPTIONS.fonts.includes(v),
  mono: (v) => OPTIONS.monos.includes(v),
  retro: (v) => typeof v === "boolean",
  sweep: (v) => typeof v === "boolean",
  texture: (v) => OPTIONS.textures.some((t) => t.id === v),
  motion: (v) => OPTIONS.motions.some((m) => m.id === v),
};

/** Stored prefs; any key that is missing or not one of the options falls back to its default. Never throws. */
export function loadPrefs(storage) {
  let raw = null;
  try {
    raw = JSON.parse(storage.getItem(PREFS_KEY));
  } catch (e) { /* corrupt or unreadable: defaults */ }
  const o = raw && typeof raw === "object" && !Array.isArray(raw) ? raw : {};
  const out = {};
  for (const k of Object.keys(DEFAULTS)) out[k] = Object.prototype.hasOwnProperty.call(o, k) && CHECK[k](o[k]) ? o[k] : DEFAULTS[k];
  return out;
}

export function savePrefs(storage, prefs) {
  try {
    storage.setItem(PREFS_KEY, JSON.stringify(prefs));
  } catch (e) { /* private mode or full: the choice just is not kept */ }
}

/**
 * Put prefs on the page: one data-palette and a few classes on <html>, two font variables.
 * `calm` is set for Calm and for prefers-reduced-motion (mm is window.matchMedia, injected).
 */
export function applyPrefs(doc, prefs, mm) {
  const root = doc.documentElement, cl = root.classList;
  let reduce = false;
  try {
    reduce = !!(mm && mm("(prefers-reduced-motion: reduce)").matches);
  } catch (e) { /* no media query support: not reduced */ }
  root.setAttribute("data-palette", prefs.palette);
  root.style.setProperty("--t", `"${prefs.font}",system-ui,sans-serif`);
  root.style.setProperty("--mono", `"${prefs.mono}",ui-monospace,monospace`);
  cl.toggle("retro", !!prefs.retro);
  cl.toggle("no-sweep", !prefs.sweep);
  cl.toggle("no-texture", prefs.texture === "none");
  cl.toggle("calm", prefs.motion === "calm" || reduce);
}

// ---- the page ----

const seg = (key, items, cur, cls = "") => html`<span class="segc ${cls}">${items.map((it) =>
  html`<button data-pref="${key}" data-val="${it.id}" class="${it.id === cur ? "on" : ""}" aria-pressed="${it.id === cur}">${it.sw ? html`<span class="sw" style="background:${it.sw}"></span>` : ""}${it.label}</button>`)}</span>`;
const onOff = (key, cur) => seg(key, [{ id: "on", label: "On" }, { id: "off", label: "Off" }], cur ? "on" : "off");

/** The Settings window body for the current prefs. Buttons carry data-pref / data-val; the shell applies them. */
export function settingsView(p) {
  const fonts = (list) => list.map((f) => ({ id: f, label: f }));
  return html`<div class="setg">
    <span class="lab">Palette</span>${seg("palette", OPTIONS.palettes, p.palette)}
    <span class="lab">Font</span>${seg("font", fonts(OPTIONS.fonts), p.font, "fonts")}
    <span class="lab">Code font</span>${seg("mono", fonts(OPTIONS.monos), p.mono, "fonts")}
    <span class="lab">Retro screen</span>${onOff("retro", p.retro)}
    <span class="lab">Scan line</span>${onOff("sweep", p.sweep)}
    <span class="lab">Background</span>${seg("texture", OPTIONS.textures, p.texture)}
    <span class="lab">Motion</span>${seg("motion", OPTIONS.motions, p.motion)}
    <p>Palettes change the chrome only. Roles and states keep their colours. Calm also applies when your system asks for reduced motion.</p>
  </div>`;
}

/** Apply one button press (data-pref, data-val) to prefs; returns a new object, or the same one when it does not apply. */
export function setPref(prefs, key, val) {
  if (!Object.prototype.hasOwnProperty.call(CHECK, key)) return prefs;
  const v = typeof DEFAULTS[key] === "boolean" ? val === "on" : val;
  return CHECK[key](v) ? { ...prefs, [key]: v } : prefs;
}
