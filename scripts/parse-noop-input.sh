#!/usr/bin/env bash
# parse-noop-input.sh — translates the composite actions' `include-noop:` and
# deprecated `changed-only:` inputs into tfreport CLI flags, printed one per
# line for mapfile consumption.
#
# Inputs (env vars):
#   TFREPORT_INPUT_INCLUDE_NOOP  — "true" keeps plain no-ops (--include-noop).
#   TFREPORT_INPUT_CHANGED_ONLY  — deprecated. Plain no-ops are excluded by
#                                  default since v0.5.0.
#
# Output (stdout): flags, one per line. Deprecation notices go to stderr as
# GitHub `::warning::` annotations.
#
# Mapping:
#   include-noop "true"             → --include-noop
#   changed-only "true"             → --changed-only (tfreport warns; no effect)
#   changed-only "false"            → --include-noop + ::warning:: (that was the
#                                     old way to keep no-ops)
#   both include-noop and changed-only "true"
#                                   → both flags; tfreport rejects the pair
#   anything else / empty           → nothing
#
# Caller pattern:
#   mapfile -t NOOP_ARGS < <(TFREPORT_INPUT_INCLUDE_NOOP="$INPUT_INCLUDE_NOOP" \
#       TFREPORT_INPUT_CHANGED_ONLY="$INPUT_CHANGED_ONLY" \
#       bash "$SCRIPT/parse-noop-input.sh")
#   tfreport ... "${NOOP_ARGS[@]}"
set -euo pipefail

include="$(printf '%s' "${TFREPORT_INPUT_INCLUDE_NOOP:-}" | tr '[:upper:]' '[:lower:]')"
changed="$(printf '%s' "${TFREPORT_INPUT_CHANGED_ONLY:-}" | tr '[:upper:]' '[:lower:]')"

case "$changed" in
  true)
    echo "--changed-only"
    ;;
  false)
    echo "::warning::tfreport: 'changed-only: false' is deprecated — use 'include-noop: true' to keep plain no-ops" >&2
    [ "$include" = "true" ] || echo "--include-noop"
    ;;
esac

if [ "$include" = "true" ]; then
  echo "--include-noop"
fi
