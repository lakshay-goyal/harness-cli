#!/usr/bin/env bash
# PreToolUse hook: block shell commands that can destroy work.
# Exit code 2 blocks the command and shows the message to Claude.
set -euo pipefail

command_text="$(jq -r '.tool_input.command // empty')"

blocked_patterns=(
  'rm -rf /'
  'rm -rf ~'
  'rm -rf \.$'
  'rm -rf \.git'
  'git push (.* )?(--force|-f)( |$)'
  'git reset --hard'
  'git clean -[a-z]*f'
  'git checkout -- \.'
  'git branch -D'
)

for pattern in "${blocked_patterns[@]}"; do
  if echo "$command_text" | grep -Eq "$pattern"; then
    echo "Blocked by .claude/hooks/block_dangerous_commands.sh: matches '$pattern'. Ask the human to run it if it is really needed." >&2
    exit 2
  fi
done
exit 0
