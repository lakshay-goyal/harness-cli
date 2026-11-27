#!/usr/bin/env bash
# Deterministic spec gate (no model involved). Used by feature-spec before review.
# Checks: required sections exist, every requirement is in the test plan, no TODOs left.
#
# Usage: .claude/scripts/check_spec.sh docs/features/002-x/specs/S01-y.md
set -euo pipefail

spec_file="${1:?usage: check_spec.sh <spec-file>}"
problems=0

required_sections=(
  "## 1. Problem"
  "## 2. Requirements"
  "## 3. Decisions"
  "## 4. Contracts"
  "## 5. Changes in build order"
  "## 6. Edge cases"
  "## 7. Test plan"
  "## 8. Out of scope"
  "## 9. Open questions"
  "## 10. Verification"
)

for section in "${required_sections[@]}"; do
  if ! grep -qF "$section" "$spec_file"; then
    echo "BLOCK missing section: $section"
    problems=$((problems + 1))
  fi
done

# Every requirement id (R01, R02 …) defined in section 2 must appear in the test plan (section 7).
requirement_ids="$(awk '/^## 2\./,/^## 3\./' "$spec_file" | grep -oE '\bR[0-9]{2}\b' | sort -u || true)"
test_plan_text="$(awk '/^## 7\./,/^## 8\./' "$spec_file")"
for requirement_id in $requirement_ids; do
  if ! grep -q "$requirement_id" <<< "$test_plan_text"; then
    echo "BLOCK requirement $requirement_id has no row in the test plan"
    problems=$((problems + 1))
  fi
done

if [[ -z "$requirement_ids" ]]; then
  echo "BLOCK no requirement ids (R01 …) found in section 2"
  problems=$((problems + 1))
fi

if grep -qE '<title>|\| … \||WHEN … THE SYSTEM|Sxx ·' "$spec_file"; then
  echo "BLOCK spec still contains unfilled template text (<title>, …, Sxx)"
  problems=$((problems + 1))
fi

if grep -qE 'TODO|TBD|PLACEHOLDER' "$spec_file"; then
  echo "BLOCK spec still contains TODO / TBD / PLACEHOLDER"
  problems=$((problems + 1))
fi

if [[ $problems -gt 0 ]]; then
  echo "check_spec: $problems blocking problem(s)"
  exit 1
fi
echo "check_spec: ok"
