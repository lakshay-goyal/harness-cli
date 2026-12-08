# S59 cases (summary; full tables in the spec §2, §6, §7)
EARS R01–R17. Sources: PRD §11.1/§11.2/§12, S19 §4 answer rules, S07 events, S05 test data, S44 grammar, research R1–R3.
Checklist applied: blank/unicode/long text (answer ≤ 64 KiB, unicode keywords), missing/corrupt/old-version files,
two YAML documents, unknown keys, path traversal in ids and file names, size cap, repeated questions (idempotent
transcript), sink failure mid-ask (nothing recorded), determinism, case-insensitive slots, whole-word keyword match.
Open questions: Q01 LLM matcher (deferred; no persona profile in S08), Q02 recall application (S66), Q03 untouched
confirm → no, Q04 enums not checked by repository, Q05 zero-count oracle without node.
