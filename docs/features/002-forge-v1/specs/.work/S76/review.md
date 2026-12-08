# S76 review (fresh-context spec reviewer, wave 12), 2026-12-09

Read: S76 §1–§10, 02-requirements REQ-C17/REQ-SAFE09, GAP-BRIEF §S76, 05-architecture §8, 06-contracts §3, 08-workflow S76 row,
decisions D27–D36, CROSS-SPEC "from wave 12 writers". Dependency names grepped in S04, S05, S13, S44, S51, S55, S59, S68 §4.
No REFINEMENTS section for S76.

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| RV1 | major | §2 R11, §4.3 rule 2 | The `known_term` rule ran over the whole text, markers included. A real known term that is part of a marker word (`Sonal` in `[PERSONAL]`, `red` in `[REDACTED]`, `--redact phone`) would rewrite markers (`[PER[PERSONAL]]`), break idempotency (R11, E31) and grow the text on every pass. | Rule 2 now replaces only text between markers (`markerPattern`, package-level); R11 states it; E31 and T07 cover `Sonal` and `red`. |
| RV2 | major | §2 R15, §4.5 reference_spec | Anonymizer gap: node `rules[]` (free text of check nodes, S05 R11) was copied unchanged into `reference_spec.yaml`, so a rule like `never mention Jane Doe` or a phone number in a rule reached the draft. | `rules[]` added to the anonymized field list and to R15; new E40; T15 proves it. Replacements keep entries non-blank, so S05 `CheckSpec` W32 still passes. |
| RV3 | minor | §4.9 | `ErrBenchContributionAnonymizerFailed` has no requirement or behaviour row; only T01 tests the type. `NewAnonymizer` can fail only when the regexp is too large, which the input limits make practically unreachable. | Left: T01 covers the error; builder may add a row if a reachable trigger exists. |
| RV4 | minor | §4.3 rule 3 | The URL rule keeps the host; a personal subdomain (`jane-doe.atlassian.net`) survives unless it is a known term. | Left: covered by `review_required: true` and review note 1 (Q07); `--redact` handles it. |
| RV5 | minor | §4.3 | Social handles (`@janedoe`), postal addresses and names are not matched by any rule. | Left: by design (D04, Q07, research R1); review note 1 says so; RFC risk already recorded in CROSS-SPEC. |
| RV6 | minor | §4.5 | `data_egress[]` and `trigger.tz` are copied unchanged; they hold hosts and a coarse location. | Left: structural fields checked by S05/S23 lint; low identification value; human review. |
| RV7 | minor | §4.1 | `BenchContributionDraft` is declared but no signature uses it. | Left: harmless; builder may drop it. |

Checked and fine:
- Consent first (R01, T17, T29, T31): the guard is the service's first statement, before any repository, FileStore, scanner
  or clock call; `Validate` does no I/O; e2e checks `.forge/contributions` does not exist. Consent is a flag per call, never stored (D01).
- Nothing leaves the machine (R21, D03): dependencies are repositories, S05 services, scanner, logger and clock only; no
  adapter, runner, model or network. Writes only under `contributions/bench/<task-id>/` of the FORGE_DIR store (R20, T26);
  never into `internal/assets/bench`.
- Data minimisation: no trace, run output or span `output_text` read (R20, E38); logs and messages hold ids, codes and counts only (R22, D15).
- Names match their writers: `ListRunIndexEntries`, `ErrDeployFileCorrupt` (S51); `FindRegressionFixture`, `FailedNode`,
  `ErrorCode`, `Reason`, `SpecHash`, `ErrRegressionFixtureCorrupt` (S55); `SecretScanner`, `FindLiteralSecrets`, `RedactText`,
  `url_credentials` (S13); `ParseLedgerRules(text) ([]LedgerRule, bool)` (S44); `NewBenchTaskRepository(fs.FS, root)`,
  `FindTask`, `CheckPersona`, `DefaultReferenceSpecFileName`, `BenchCategory*` (S59); `GetSpec`, `SpecHash`, `CheckSpec`,
  `SaveSpec(path, spec)`, `DefaultSpecPath` (S05); `FindIntent`, `Signature.SignedBy`, `NamedSource.Value`, `Assumption` (S04);
  `benchCommand` variable (S68 D10).
- Exit codes 1–6 only, meanings match 06-contracts §3. §5 files are inside the S76 Owns cell (+ implicit apperrors, built doc).
  No dependency on a wave-12 spec.
- REQ-C17 (draft task, persona, oracle from a failed run + fixture; passes bench checks; mapping tests T13, T16, T22) and
  REQ-SAFE09 (refusal without consent T17/T29/T31; anonymizer on seeded PII and secrets T06–T10, T22; nothing written on
  refusal) are closed.
- CROSS-SPEC wave-12 lines for S76: the 06-contracts closeout rows are listed in §8 for S85/RFC; the name-detection risk is
  already an RFC item and matches Q07. Nothing else aimed at S76.

`check_spec.sh`: ok after fixes.

VERDICT: pass
