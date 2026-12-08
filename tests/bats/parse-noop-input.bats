#!/usr/bin/env bats
# parse-noop-input.bats — exercises scripts/parse-noop-input.sh, which maps
# the composite actions' include-noop / deprecated changed-only inputs.

load helpers

run_parser() {
  run env TFREPORT_INPUT_INCLUDE_NOOP="$1" TFREPORT_INPUT_CHANGED_ONLY="$2" \
    bash "$SCRIPTS_DIR/parse-noop-input.sh"
}

@test "both empty → no flags (plain no-ops excluded by default)" {
  run_parser "" ""
  [ "$status" -eq 0 ]
  [ -z "$output" ]
}

@test "include-noop true → --include-noop" {
  run_parser "true" ""
  [ "$status" -eq 0 ]
  assert_lines_equal "--include-noop"
}

@test "include-noop is case-insensitive" {
  run_parser "TRUE" ""
  [ "$status" -eq 0 ]
  assert_lines_equal "--include-noop"
}

@test "include-noop false → no flags" {
  run_parser "false" ""
  [ "$status" -eq 0 ]
  [ -z "$output" ]
}

@test "changed-only true → --changed-only (tfreport warns, no effect)" {
  run_parser "" "true"
  [ "$status" -eq 0 ]
  assert_lines_equal "--changed-only"
}

@test "changed-only false → --include-noop plus deprecation warning" {
  mktemp_test_dir
  run bash -c 'TFREPORT_INPUT_INCLUDE_NOOP="" TFREPORT_INPUT_CHANGED_ONLY="false" \
    bash "$1/parse-noop-input.sh" 2>"$2/err"' _ "$SCRIPTS_DIR" "$TMP_TEST_DIR"
  [ "$status" -eq 0 ]
  assert_lines_equal "--include-noop"
  grep -q '::warning::.*include-noop: true' "$TMP_TEST_DIR/err"
}

@test "changed-only false + include-noop true → single --include-noop" {
  run_parser "true" "false"
  [ "$status" -eq 0 ]
  [[ "$output" == *"--include-noop"* ]]
  [ "$(printf '%s\n' "$output" | grep -c -- '^--include-noop$')" -eq 1 ]
}

@test "both true → both flags (tfreport rejects the pair)" {
  run_parser "true" "true"
  [ "$status" -eq 0 ]
  assert_lines_equal "--changed-only
--include-noop"
}
