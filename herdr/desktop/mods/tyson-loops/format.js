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

// shortScope shows a scope of several space-separated items as its first item and " +<rest>"
// ("mediakit#354 mediakit#353 mediakit#188" becomes "mediakit#354 +2"); one item stays as it is.
export function shortScope(scope) {
  if (!scope) return "";
  const s = String(scope);
  const items = s.split(/\s+/).filter(Boolean);
  return items.length < 2 ? s : `${items[0]} +${items.length - 1}`;
}
