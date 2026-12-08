# S13 cases
EARS → spec §2 R01–R14. Edge cases → spec §6 E01–E14. Test plan → spec §7.
Key edges: blank/whitespace/`$`/`$1X`/`${X}`/`!`/`!   `/`!a\nb` refs; unicode around secrets (byte offsets);
overlapping rules (sk-ant matched by anthropic + openai) merged; PEM without END; already-redacted text (idempotent);
reference under sensitive key kept; error values; LogValuer; nested groups; WithAttrs pre-bound attrs; WithGroup("");
nil scanner → default (fail closed); sha256/uuid/run ids/paths not flagged; test fixtures synthetic + built by concatenation.
Open: Q01 `${NAME}` braces; Q02 command line rules; Q03 CLI error line redaction (execute.go:48) belongs to wiring.
