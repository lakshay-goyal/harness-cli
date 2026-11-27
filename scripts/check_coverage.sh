#!/usr/bin/env bash
# Fails when total test coverage is below the minimum.
# Usage: ./scripts/check_coverage.sh coverage.out 60
set -euo pipefail

coverage_file="$1"
minimum_percent="$2"

total_percent="$(go tool cover -func="$coverage_file" | awk '/^total:/ { gsub("%", "", $3); print $3 }')"

echo "coverage: total ${total_percent}% (minimum ${minimum_percent}%)"

if awk -v total="$total_percent" -v minimum="$minimum_percent" 'BEGIN { exit !(total < minimum) }'; then
  echo "coverage: FAILED — below ${minimum_percent}%"
  exit 1
fi
