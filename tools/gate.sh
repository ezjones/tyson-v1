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
(( full )) && stage race env CGO_ENABLED=1 go test -race -count=1 ./...
echo "gate: passed ($SECONDS s), logs in $logs"
