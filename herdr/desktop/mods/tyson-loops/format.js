// Display helpers with no imports, so they can be run on their own.

const FAMILIES = ["sonnet", "opus", "haiku", "fable"];

// shortModel turns a model id into the short name the 52px column fits.
export function shortModel(name) {
  if (!name) return "";
  const s = String(name);
  for (const f of FAMILIES) {
    if (s.startsWith(`claude-${f}`)) return f;
  }
  return s.length > 8 ? s.slice(0, 8) : s;
}
