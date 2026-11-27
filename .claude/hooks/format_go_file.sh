#!/usr/bin/env bash
# PostToolUse hook: run gofmt on any .go file Claude just edited or wrote.
# Claude Code sends the tool call as JSON on stdin.
set -euo pipefail

edited_file="$(jq -r '.tool_input.file_path // empty')"

if [[ "$edited_file" == *.go && -f "$edited_file" ]]; then
  gofmt -w "$edited_file"
fi
exit 0
