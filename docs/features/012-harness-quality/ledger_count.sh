#!/usr/bin/env bash
# Counts the ledger rows per status. With a slice number as argument, counts only that slice.
set -euo pipefail
ledger_file="$(dirname "$0")/ledger.md"
awk -F'|' -v slice="${1:-}" '
  $2 ~ /^ *S[0-9][0-9]-[0-9]+[a-z]? *$/ {
    gsub(/ /, "", $5); gsub(/ /, "", $6)
    if (slice != "" && $5 != slice) next
    count[$6]++; total++
  }
  END { printf "DONE %d · BLOCKED %d · NOT_RUN %d · TODO %d · total %d\n", count["DONE"], count["BLOCKED"], count["NOT_RUN"], count["TODO"], total }
' "$ledger_file"
