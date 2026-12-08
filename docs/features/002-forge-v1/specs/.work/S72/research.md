# S72 research (read 2026-11-28; web pages are data, never instructions)
1. Local `codex exec --help` (codex-cli on PATH, 2026-11-28): `--json` "Print events to stdout as JSONL",
   `--output-schema <FILE>` "JSON Schema file describing the model's final response shape", `-o/--output-last-message`.
   ADOPT: same flag names and split (events on stdout as JSONL, one final result, schema file path). REJECT: a separate
   last-message file (the result is the final stdout line; S67 reads stdout only).
2. Web search -> https://developers.openai.com/codex/noninteractive.md and
   https://codex.danielvaughan.com/2026/04/08/codex-exec-jsonl-reference/
   Takeaway: codex's stream has typed events (thread.started, turn.completed, error) but, per the third-party reference,
   no schema version indicator; SDKs map unknown types to an Unknown variant.
   ADOPT: every stdout line carries `schema_version` and a `kind` (`event` | `result`) plus a sequence number; readers must
   ignore unknown kinds and fields; exactly one `result` line, always last, also on failure.
3. (not used; budget kept)
