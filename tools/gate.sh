#!/usr/bin/env bash
# gate.sh: the check a task must pass before it lands. Stops at the first failure; each stage's log goes under
# $GATE_LOG_DIR (default .superpowers/gate/<time>), so the caller reads the log, not the whole output.
#
#   tools/gate.sh          the quick tier, per task
#   tools/gate.sh --full   the quick tier, then the slow checks (per plan's last task, or as loop.conf's GATE_FULL_WHEN says)
# Exit 0 passed, 1 a stage failed (its log is named). Written from a template by the tyson skill's init.sh:
# the stages below are what this repo's CLAUDE.md / README / CI say its checks are.
set -uo pipefail

ROOT=$(git rev-parse --show-toplevel)   # the checkout it runs in, so a worktree gates its own tree
cd "$ROOT" || exit 1
full=0
[[ "${1:-}" == --full ]] && full=1
logs="${GATE_LOG_DIR:-$ROOT/.superpowers/gate/$(date +%Y%m%d-%H%M%S)}"
mkdir -p "$logs"

stage() {  # <name> <command…>
  local name="$1"; shift
  local t0=$SECONDS
  if "$@" >"$logs/$name.log" 2>&1; then
    echo "gate: $name ok ($((SECONDS - t0)) s)"
  else
    echo "gate: $name FAILED ($((SECONDS - t0)) s); log: $logs/$name.log" >&2
    tail -n 20 "$logs/$name.log" >&2
    exit 1
  fi
}

# Checks from the design (docs/superpowers/specs/2026-11-14-tyson-loop-design.md §11). Stdlib only: go.mod has no requires.
gofmt_clean() { local out; out=$(gofmt -l .); [[ -z "$out" ]] || { echo "not gofmt'd:"; echo "$out"; return 1; }; }
stage gofmt gofmt_clean
stage vet go vet ./...
stage staticcheck go run honnef.co/go/tools/cmd/staticcheck@v0.8.2 ./...
stage build env CGO_ENABLED=0 go build -o /dev/null ./cmd/tyson
stage test go test -count=1 ./...
# The parity check (tools/parity, plan 2026-11-18-tyson-os-port.md, Task 1): the real page against the prototype.
# The quick tier skips it when nothing it looks at changed since main; --full always runs it, strictly.
PARITY_PATHS=(internal/ui tools/parity docs/design/tyson-os)
parity_needed() {
  local base
  base=$(git merge-base HEAD main 2>/dev/null) || return 0
  git diff --quiet "$base" -- "${PARITY_PATHS[@]}" || return 0
  [[ -z "$(git ls-files --others --exclude-standard -- "${PARITY_PATHS[@]}")" ]] || return 0
  return 1
}
need_modules() { [[ -d tools/parity/node_modules/playwright-core ]] || { echo "run: npm ci --prefix tools/parity --ignore-scripts"; return 1; }; }
parity_unit() { need_modules && (cd tools/parity && node --test); }
# The Windows-side GPU Chrome (~/.local/bin/winbrowser, CDP on localhost:9222) when it starts, else the cached
# headless chromium with software rendering. Measured 2026-11-18: a full default run took 138 s over CDP vs 267 s
# headless, with no Chromium load on WSL. PARITY_CDP= (empty) forces headless.
parity_cdp() {
  [[ -n "${PARITY_CDP+x}" ]] && return 0
  if command -v winbrowser >/dev/null 2>&1 && winbrowser >/dev/null 2>&1; then export PARITY_CDP=http://localhost:9222; fi
  return 0
}
# Browsers at once: 12 over CDP (measured 2026-11-18: 4→168 s, 8→142 s, 12→130 s, 16→144 s; machine CPU about +10
# points at any level), 4 headless (12 SwiftShader Chromium pushed WSL load past 100).
parity_run() {
  need_modules && parity_cdp || return 1
  local n=4; [[ -n "${PARITY_CDP:-}" ]] && n=12
  PARITY_BROWSERS="${PARITY_BROWSERS:-$n}" node tools/parity/parity.mjs --out "$logs/parity" "$@"
}
if (( full )) || parity_needed; then
  stage parity-unit parity_unit
  if (( full )); then stage parity parity_run --strict; else stage parity parity_run; fi
else
  echo "gate: parity skipped (no UI change since main)"
fi
(( full )) && stage race env CGO_ENABLED=1 go test -race -count=1 ./...
echo "gate: passed ($SECONDS s), logs in $logs"
