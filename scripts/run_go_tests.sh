#!/usr/bin/env bash
# Runs `go test` and says which tests did not run. `go test` alone prints "ok" for a package whose tests were skipped.
# Prints the usual package lines and the output of failed tests, then for every skipped test
# "<label>: NOT RUN <package> <test> (<reason>)", and at the end one line, like run_or_not_run.sh:
# "<label>: passed", "<label>: passed (<N> skipped: NOT RUN)" or "<label>: FAILED".
# The exit code is the one of go test.
#
# Usage: scripts/run_go_tests.sh <label> <go test arguments...>
# Example: scripts/run_go_tests.sh go-tests -timeout 30m ./...
set -euo pipefail

usage_exit_code=2

if [ "$#" -lt 2 ]; then
  echo "usage: $0 <label> <go test arguments...>" >&2
  exit "$usage_exit_code"
fi

label="$1"
shift
script_directory="$(cd "$(dirname "$0")" && pwd)"

# Run the tests and keep a copy of the report, to count the skipped tests in it.
report_file="$(mktemp)"
trap 'rm -f "$report_file"' EXIT
tests_exit_code=0
go test -json "$@" | go run "$script_directory/go_test_report/main.go" "$label" | tee "$report_file" || tests_exit_code=$?

if [ "$tests_exit_code" -ne 0 ]; then
  echo "${label}: FAILED"
  exit "$tests_exit_code"
fi
skipped_count="$(grep -c "^${label}: NOT RUN " "$report_file" || true)"
if [ "$skipped_count" -gt 0 ]; then
  echo "${label}: passed (${skipped_count} skipped: NOT RUN)"
  exit 0
fi
echo "${label}: passed"
