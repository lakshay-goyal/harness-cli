#!/bin/bash
# usage: run_rows.sh <rows.tsv> <log prefix>: runs every Go test named in the rows file on the integration branch
cd /Users/lakshay.goyal/Desktop/forge/harness-cli || exit 1
export PATH=/Users/lakshay.goyal/Desktop/forge/harness-cli-worktrees/.venv-012/bin:$PATH
all=$(grep -oE "\bTest[A-Z][A-Za-z0-9_]+" "$1" | sort -u)
unit=""; e2e=""
for name in $all; do
  if grep -rq "^func $name(" tests/e2e; then e2e="$e2e|$name"; fi
  if grep -rq "^func $name(" tests/internal; then unit="$unit|$name"; fi
done
go test -count=1 -v -run "^(${unit#|})\$" $(for n in $(echo "$unit" | tr '|' ' '); do grep -rl "^func $n(" tests/internal; done | xargs -n1 dirname | sort -u | sed 's|^|./|') > "$2-unit.txt" 2>&1; echo "unit exit $?"
if [ -n "$e2e" ]; then go test -tags e2e -count=1 -v -timeout 20m -run "^(${e2e#|})\$" ./tests/e2e/ > "$2-e2e.txt" 2>&1; echo "e2e exit $?"; fi
missing=0
for name in $all; do grep -hqE "^--- PASS: $name " "$2"-*.txt || { echo "no pass line for $name"; missing=1; }; done
echo "tests named: $(echo "$all" | wc -l | tr -d ' '), missing pass lines: $missing"
