#!/usr/bin/env bash
# Creates docs/features/<NNN>-<slug>/ from the template, with the next free number.
# Prints the new folder path on the last line.
#
# Usage: .claude/skills/feature-init/scripts/init_feature.sh <slug> "<Title>"
set -euo pipefail

feature_slug="${1:?usage: init_feature.sh <slug> \"<Title>\"}"
feature_title="${2:?usage: init_feature.sh <slug> \"<Title>\"}"

if ! [[ "$feature_slug" =~ ^[a-z0-9][a-z0-9-]*$ ]]; then
  echo "slug must be lowercase letters, digits and dashes: $feature_slug" >&2
  exit 1
fi

script_folder="$(cd "$(dirname "$0")" && pwd)"
template_folder="$script_folder/../template"
features_folder="docs/features"

existing_folder="$(find "$features_folder" -maxdepth 1 -type d -name "[0-9][0-9][0-9]-$feature_slug" | head -n 1)"
if [[ -n "$existing_folder" ]]; then
  echo "feature already exists, resuming: $existing_folder"
  echo "$existing_folder"
  exit 0
fi

highest_number="$(find "$features_folder" -maxdepth 1 -type d -name '[0-9][0-9][0-9]-*' -exec basename {} \; | cut -c1-3 | sort -n | tail -n 1)"
next_number="$(printf '%03d' $((10#${highest_number:-0} + 1)))"
feature_folder="$features_folder/$next_number-$feature_slug"
today="$(date +%Y-%m-%d)"

cp -R "$template_folder" "$feature_folder"

# Fill in the template variables in every text file.
find "$feature_folder" -type f \( -name '*.md' -o -name '*.json' -o -name '*.html' \) | while read -r template_file; do
  sed -i.bak \
    -e "s/{{FEATURE_ID}}/$next_number/g" \
    -e "s/{{FEATURE_SLUG}}/$feature_slug/g" \
    -e "s/{{FEATURE_TITLE}}/$feature_title/g" \
    -e "s/{{DATE}}/$today/g" \
    "$template_file"
  rm -f "$template_file.bak"
done

echo "created: $feature_folder"
echo "$feature_folder"
