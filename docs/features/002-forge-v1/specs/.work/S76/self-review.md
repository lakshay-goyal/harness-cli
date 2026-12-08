# S76 self-review (spec-reviewer list + 05/06/08), 2026-12-09

| id | severity | section | finding | fix |
|---|---|---|---|---|
| SR1 | major | §3 D11/D15 | cited S51 lines were wrong (:463, :470) | corrected to :43, :458 and :469 |
| SR2 | major | §4.3 rule 5 | phone regex allowed one separator, so `(020) 7946 0958` kept its area code (E33 was wrong) | regex now `\+?\(?[0-9](?:[ ().-]{0,2}[0-9]){6,14}`; D05 and research R3 updated |
| SR3 | minor | §3 D10 | persona gates lacked the gates decision | added decisions.md D25 |
| SR4 | minor | §4.5 | `AnonymizeReferenceSpec` could exceed 40 lines | named three helpers |
| SR5 | minor | §7 T03, T26 | T03 compared indented JSON bytes with a compact example; T26 claimed a compile-time proof it cannot give | T03 compares values; T26 reworded |

Checked and fine:
- EARS: R01–R24 all WHEN/IF/THE SYSTEM SHALL; every R in §7 (check_spec ok); every error path has a row (T17–T25, T29–T30).
- Invented decisions: label inference, feasibility default, gap from failure, failed spec as reference, consent channel, empty oracle, NER, settings terms, constraints-as-oracle, exit code for non-failed run, expiry → §9 Q01–Q11 with safe defaults.
- 05-architecture §3.2: no hot-spot file touched; command is a constructor taking the service; wiring listed for S85 (§8). §7: FORGE_DIR only, yaml only in repositories (reference spec via S05 SpecRepository), atomic writes, schema_version 1. §8: fail closed (consent, empty oracle, spec hash, draft checks twice), untrusted text is data (D07), secrets redacted first (S13).
- 06-contracts: exit codes 1–6 only; names from S13/S51/S55/S59/S05/S04/S44 used unchanged; new §1/§2 rows listed for S85/RFC.
- 08-workflow: every file in §5 matches the S76 Owns cell (+ implicit apperrors file and built/ doc); depends only on S13, S51, S55, S59 and earlier waves (S04, S05, S44); nothing from wave 12.
- Scope: PRD :706, :815 covered; nothing sent anywhere; nothing written to internal/assets/bench.
VERDICT: pass (after fixes)
