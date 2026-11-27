#!/usr/bin/env bash
# Shows which lifecycle stages of a feature are done, so orchestrators can resume from disk.
# A stage is "done" when its file exists and no longer contains the PLACEHOLDER marker.
#
# Usage: .claude/scripts/stage_status.sh docs/features/002-intent-intake
set -euo pipefail

feature_folder="${1:?usage: stage_status.sh <feature-folder>}"

if [[ ! -d "$feature_folder" ]]; then
  echo "no such feature folder: $feature_folder" >&2
  exit 1
fi

# stage name | owning skill | output file
stages=(
  "explain|prd-explain|01-explain.md"
  "requirements|prd-requirements|02-requirements.md"
  "questions|prd-grill-me|03-questions.md"
  "answers (GATE)|human via prd-grill-me|03-answers.json"
  "diagrams|prd-diagram|04-diagrams.md"
  "architecture|prd-architecture|05-architecture.md"
  "context|feature-exploration|06-context.md"
  "contracts|feature-exploration|06-contracts.md"
  "insight|prd-insight|07-insight.html"
  "workflow|feature-workflow|08-workflow.md"
  "rfc (GATE)|feature-rfc|09-rfc.md"
)

file_status() {
  local file_path="$1"
  if [[ ! -f "$file_path" ]]; then
    echo "missing"
  elif grep -q "PLACEHOLDER" "$file_path"; then
    echo "pending"
  else
    echo "done"
  fi
}

printf "%-16s %-24s %-22s %s\n" "STAGE" "SKILL" "FILE" "STATUS"
for stage_line in "${stages[@]}"; do
  IFS='|' read -r stage_name skill_name output_file <<< "$stage_line"
  printf "%-16s %-24s %-22s %s\n" "$stage_name" "$skill_name" "$output_file" "$(file_status "$feature_folder/$output_file")"
done

if grep -q "domain-model · done" "$feature_folder/progress.md" 2>/dev/null; then
  echo "domain-model     domain-model             docs/glossary.md       done"
else
  echo "domain-model     domain-model             docs/glossary.md       pending"
fi

echo
echo "SPECS"
shopt -s nullglob
spec_files=("$feature_folder"/specs/S[0-9][0-9]-*.md)
if [[ ${#spec_files[@]} -eq 0 ]]; then
  echo "  (none yet)"
fi
for spec_file in ${spec_files[@]+"${spec_files[@]}"}; do
  [[ "$spec_file" == *.tests.md ]] && continue
  spec_name="$(basename "$spec_file" .md)"
  spec_id="${spec_name%%-*}"
  tests_status="$(file_status "$feature_folder/specs/$spec_name.tests.md")"
  review_status="$(file_status "$feature_folder/reviews/$spec_id-review.md")"
  insight_status="$(file_status "$feature_folder/insight/$spec_id.html")"
  printf "  %-30s spec:%-8s tests:%-8s review:%-8s insight:%s\n" "$spec_name" "$(file_status "$spec_file")" "$tests_status" "$review_status" "$insight_status"
done

echo
echo "branch review: $(file_status "$feature_folder/reviews/branch-review.md")"
