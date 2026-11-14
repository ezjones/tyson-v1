#!/usr/bin/env bash
# Runs the tyson skill's shared engine (~/.claude/skills/tyson/engine/, same file name) for this repo, with
# tools/loop.conf. Installed by the skill's init.sh; the engine and its docs live in the skill.
LOOP_REPO="$(cd "$(dirname "$0")/.." && pwd)" exec "${STEP_LOOP_ENGINE:-$HOME/.claude/skills/tyson/engine}/$(basename "$0")" "$@"
