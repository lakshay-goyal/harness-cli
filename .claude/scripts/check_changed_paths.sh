#!/usr/bin/env bash
# Guard used by feature-tdd and feature-execute: makes sure a stage only changed the
# files it is allowed to change. Prints every violation and exits 1 if there is any.
#
# Usage:
#   .claude/scripts/check_changed_paths.sh tests-only      <base-ref>
#   .claude/scripts/check_changed_paths.sh production-only <base-ref>
set -euo pipefail

mode="${1:?usage: check_changed_paths.sh <tests-only|production-only> <base-ref>}"
base_ref="${2:?usage: check_changed_paths.sh <tests-only|production-only> <base-ref>}"

# Committed changes since base + uncommitted changes + new untracked files.
changed_files="$( {
  git diff --name-only "$base_ref"...HEAD
  git diff --name-only HEAD
  git ls-files --others --exclude-standard
} | sort -u )"

# Go tests, e2e tests and test helpers, plus the TypeScript tests (*.test.ts and test/ folders),
# the Python sidecar tests (tests/ folders, test_*.py) and test data (testdata/ folders).
is_test_path() {
  [[ "$1" == *_test.go || "$1" == tests/* || "$1" == internal/testutil/* ]] && return 0
  [[ "$1" == *.test.ts || "$1" == */test/* || "$1" == */tests/* ]] && return 0
  [[ "$1" == */test_*.py || "$1" == */testdata/* ]] && return 0
  return 1
}

is_feature_doc() {
  [[ "$1" == docs/features/* ]]
}

violations=0
while IFS= read -r changed_file; do
  [[ -z "$changed_file" ]] && continue
  is_feature_doc "$changed_file" && continue

  if [[ "$mode" == "tests-only" ]] && ! is_test_path "$changed_file"; then
    echo "NOT ALLOWED in tests-only stage: $changed_file"
    violations=$((violations + 1))
  fi
  if [[ "$mode" == "production-only" ]] && is_test_path "$changed_file"; then
    echo "NOT ALLOWED in production-only stage: $changed_file"
    violations=$((violations + 1))
  fi
done <<< "$changed_files"

if [[ $violations -gt 0 ]]; then
  echo "check_changed_paths: $violations violation(s). Revert them before hand-over."
  exit 1
fi
echo "check_changed_paths: ok ($mode)"
