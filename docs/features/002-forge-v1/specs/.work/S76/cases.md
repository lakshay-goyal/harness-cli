# S76 cases

## EARS (expanded in the spec §2 as R01–R24)
- consent gate first (IF no --consent THEN exit 5, zero FileStore calls) — REQ-SAFE09, research R2.
- request shape (one run id in run-id format, enums, redact terms) — exit 2.
- run must exist in deploy/runs.jsonl (last entry per id, S55 R03) and be failed — exit 3 / exit 2.
- fixture must exist (S55) — exit 3; corrupt passes through (exit 1).
- intent must exist — exit 3; spec must exist and hash must equal the fixture's spec hash — exit 4.
- task id prod-<12 hex sha256(run id)>; contribution.json exists → exit 4, nothing changed.
- anonymizer: secret → known_term → url → email → phone; markers; idempotent; counts only.
- mappings: request ← goal; MG1 ← failed node/error code/reason; oracle ← `ledger:` asserts + simulated-clock criteria on mcp write nodes, failed node first; persona ← constraints + stated assumptions, gates as S59 D17; reference spec ← spec with id = task id and listed text fields anonymized.
- draft checks in memory before any write (exit 6), round-trip through S59 FindTask after write (delete on failure), contribution.json last.
- nothing leaves the machine; only listed reads; spans never read; logs hold no text.

## Edge cases (edge-case-finder checklist)
blank/whitespace run id; two run ids; run id with upper-case hex; unicode in goal and constraints; very long reason (16 KiB);
missing runs.jsonl (empty → not found); corrupt runs.jsonl line (S51 ErrDeployFileCorrupt passes through);
run index has running then failed (failed wins), failed then succeeded (resume; last wins → not failed);
fixture missing / corrupt / schema 2; intent missing / malformed; spec missing / changed since run;
same run contributed twice (exit 4); crash after task.yaml (no contribution.json → next run rewrites);
disk full on persona.yaml (task.yaml deleted, exit 1); delete also fails (logged, original error returned);
redact term "[x]" / 2-char / 300-byte / 51 terms; home dir "/" (ignored, < 3 runes); home dir with spaces;
anonymize twice = same text; marker text in input stays; email inside URL; URL with credentials (S13 first);
phone vs run id / compact timestamp / ISO date; 20-digit id not a phone; no derivable oracle check (exit 6);
intent with no constraints and no stated assumptions (CheckPersona rule 4 → exit 6); both failed node and error code blank (exit 6);
anonymized constraint becomes >65536 bytes (CheckPersona rule 6 → exit 6); fixed clock for consent time.

## Test plan → spec §7 (T01–T27, unit/command, then e2e rows handed to wire-wave-12)

## Open questions → spec §9 Q01–Q11 with safe defaults
