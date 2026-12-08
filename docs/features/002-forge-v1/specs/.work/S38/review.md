# S38 review (fresh context, 2026-11-28)

Checked against S03 (StartPhase R07/R10, RecordGate, CompletePhase, BlockPhase), S05 (`SaveSpec`, `CheckSpec`,
`SpecHash`), S07 (`Run`, `Fork(ctx, sessionID) (string, error)`), S12 (`LintSpec`, `lintrules.Rule`, `ErrLintFailed`),
S19 (`Prompter`, question fields), S22 (`ProjectMonthlyCost`, `ErrCostNotProjectable`, `ErrUnknownModelPrice`), S32
(`ReviewSpec(ctx, path)`, `SpecReviewSchemaVersion`), S33 (`ScoreVariant`, `CostKnown`, `MonthlyCostUSD`,
`ApprovalsKnown`, `OneTimeApprovals`, `CurrentDesignScoreSchemaVersion`). All match.
D17 contract (06-contracts §5 row): `RunDesign(ctx, count, prompter) (models.DesignOutcome, error)`,
`DiffVariants(a, b) (models.VariantDiff, error)`, `variant.json` = `VariantRecord` written last (06 §2 row) — match.

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| J1 | major | R23, §4.4, §4.8, T02 | `repositories.VariantFileError` was a typed error outside `internal/apperrors` (D16). | Removed; the repository returns `*apperrors.ErrVariantFileCorrupt` (gains `Err`, Unwrap) and the service passes it through. |
| J2 | major | R18 (REVIEW FLAG S69) | S69 assumes `RunDesign` returns nil when the user picks no variant. Under S38 a user cannot pick "none": the options are only pickable variants and there is no default. A nil error with no pick happens only with a nil prompter. | R18 now says: with a prompter, nil error only when `PickVariant` succeeded; every no-pick case is an error (6, 10, 2, pick errors). cross-spec S69 below. |
| J3 | minor | R02 (REVIEW FLAG re-run) | Re-running design relies on S03: `StartPhase` from `running` resumes (R10); from `blocked`/`passed` starts a new run (R07). Confirmed on S03's side (coordinator note). | R02 states it. |
| J4 | minor | R17 vs R19 | R17 ("any step after StartPhase blocks the phase") read as covering RunDesign's no-pick and prompter errors, which R19 keeps `running`. | R17 scoped to `ProposeVariants`. |

Cross-spec:
- cross-spec: S69 must treat its E17 ("RunDesign returns no error and no pick") as defensive only: S69 always passes a prompter, so S38 returns either a pick with nil error or an error (`ErrNoPickableVariant` 6, prompter errors such as `ErrPromptInputClosed` 10 / `ErrAnswerMissing` 2, pick errors). Return those errors unchanged.
- cross-spec: S59 must not copy S38's old `VariantFileError` pattern: `BenchTaskFileError` belongs in `internal/apperrors` (D16).

check_spec: ok
VERDICT: pass
