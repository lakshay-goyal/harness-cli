# S18 research (read 2026-11-28)
1. `codex exec --help` run locally (codex-cli 0.172.0): `--json` (events as JSONL on stdout), `--output-schema <FILE>`,
   `-o/--output-last-message <FILE>`, `-s/--sandbox read-only|workspace-write|danger-full-access`, `-C/--cd <DIR>`,
   `--skip-git-repo-check`, `--ephemeral` (no session files), `--ignore-user-config` (auth still from CODEX_HOME),
   `-m/--model`, `--color never`, PROMPT `-` = read from stdin. → adopt all of these; reject `--dangerously-*`, `--add-dir`, `--oss`.
2. https://learn.chatgpt.com/docs/non-interactive-mode (redirect of developers.openai.com/codex/noninteractive) — JSONL types
   thread.started, turn.started, turn.completed (usage: input_tokens, cached_input_tokens, output_tokens, reasoning_output_tokens),
   turn.failed, item.*, error; `-o` writes only the final message; default sandbox is read-only; exit codes not documented.
   → adopt: verdict read from the `-o` file; usage summed from turn.completed; turn.failed/error → judge failed; never trust exit 0 alone.
3. https://pkg.go.dev/os/exec — CommandContext kills on ctx done; `Cancel` can be replaced; `WaitDelay` bounds waiting for a
   child that ignores cancel or keeps pipes open; ExitError carries the state. → adopt: process-group kill in Cancel, WaitDelay 2 s.
