#!/usr/bin/env bash
# Runs one TypeScript or Python test suite, or says clearly why it did not run.
# A suite that cannot run (no folder, no toolchain, toolchain too old, no pytest) prints
# "<label>: NOT RUN (<reason>)" and exits 0, like the lint target. A suite that runs
# prints "<label>: passed", or "<label>: FAILED" and exits with the suite's exit code.
#
# Usage: scripts/run_or_not_run.sh <label> <suite-directory> <tool> <minimum-version> <command> [arguments...]
# Example: scripts/run_or_not_run.sh typescript-runtime internal/assets/typescript/runtime node 22.18 node --test
set -euo pipefail

usage_exit_code=2

if [ "$#" -lt 5 ]; then
  echo "usage: $0 <label> <suite-directory> <tool> <minimum-version> <command> [arguments...]" >&2
  exit "$usage_exit_code"
fi

label="$1"
suite_directory="$2"
tool="$3"
minimum_version="$4"
shift 4
# Everything left in "$@" is the command that runs the suite.

# not_run prints the NOT RUN line and stops with exit 0: a missing toolchain is reported, not failed.
not_run() {
  echo "${label}: NOT RUN ($1)"
  exit 0
}

# first_major_minor prints the first "major.minor" found in its input (a leading "v" is skipped).
first_major_minor() {
  grep -oE '[0-9]+\.[0-9]+' | head -n 1 || true
}

# 1. The suite folder must exist.
if [ ! -d "$suite_directory" ]; then
  not_run "no tests in ${suite_directory}"
fi

# 2. The tool must be on PATH.
if ! command -v "$tool" >/dev/null 2>&1; then
  not_run "${tool} is not installed"
fi

# 3. The tool must be at least the minimum version. Numbers are compared as numbers, so 22.9 < 22.18.
# "|| true": a tool whose --version fails is reported below as printing no version, not a crash.
found_version="$("$tool" --version 2>&1 | first_major_minor || true)"
if [ -z "$found_version" ]; then
  not_run "${tool} did not print a version"
fi
found_major="${found_version%%.*}"
found_minor="${found_version#*.}"
minimum_major="${minimum_version%%.*}"
# A minimum without a dot, such as "22", means "22.0".
minimum_minor=0
if [[ "$minimum_version" == *.* ]]; then
  minimum_minor="${minimum_version#*.}"
fi
# 10# reads each part as base 10, so a part such as "08" is not taken as octal.
if (( 10#$found_major < 10#$minimum_major )) ||
   (( 10#$found_major == 10#$minimum_major && 10#$found_minor < 10#$minimum_minor )); then
  not_run "${tool} ${found_version} is older than ${minimum_version}"
fi

# 4. Python suites also need pytest.
if [ "$tool" = "python3" ] && ! python3 -c 'import pytest' >/dev/null 2>&1; then
  not_run "pytest is not installed"
fi

# Run the suite inside its folder and report the result.
cd "$suite_directory"
suite_exit_code=0
"$@" || suite_exit_code=$?

if [ "$suite_exit_code" -eq 0 ]; then
  echo "${label}: passed"
  exit 0
fi
echo "${label}: FAILED"
exit "$suite_exit_code"
