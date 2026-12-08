# S56 review (fresh context, stage 6)

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F01 | major | §4.7, Q01 | `VersionSpecDiffer` had to match S52's real signature. It did match in shape, but its parameter was named `new` (shadows the builtin), and Q01 still treated the signature as unknown. | Port is now `Diff(oldSpec *models.WorkflowSpec, newSpec *models.WorkflowSpec) models.SpecDiff // exactly S52 §4.1`. Q01 resolved. S52 §4.1 now states this form (S52 review F02). |
| F02 | major | §8 | §8 said "S51's runner reads `versions/live.json`; S63 connects it". S51 never reads it, cannot (it is wave 6), and S63:580 disagrees. | §8 now says runs use the project folder, pinned by `deployment.json` `spec_hash` (S51 D19), and that S63's install keeps that folder equal to the deployed version. |
| F03 | major | R29, D22 | Because of F02, `forge rollback` moves only the pointer, yet it printed "<to> is live again", which suggests production changed. A user rolling back after a bad promotion would believe the old version is running. | D22 and R29: a second output line says the scheduler still runs the installed project and that `forge update` installs the target. T33 checks both lines. **cross-spec: S63 must** own installing a rolled-back version into production after a post-promotion `Rollback` (user or `monitor_trip`): restore the target's stored `spec.yaml`/prompts/`forge.lock` into the live folders, rebuild, then `Undeploy` + `Deploy`, the same path as R36. Or S63 must state that `forge update` started from the live version does this. |
| F04 | major | R03, D21, T03 | `NextWorkflowVersion` re-implemented S52's `NextVersion` bump rules: two ways to do one thing. | R03 and D21: `NextWorkflowVersion` calls S52 `NextVersion(FormatWorkflowVersion(highest), bump)` and parses the result. `initial`/`none`/unknown → field `bump`. T03 extended. The signature is unchanged, so R05 and callers are untouched. |
| F05 | minor | D18 | Commands print model fields with no DTO (no dtos file in Owns). This follows the S34 precedent, but AGENTS.md §9 asks commands to print DTOs. | Left as is. Q03 already records it, and a later spec that owns `dtos/version_dto.go` can add one. Closeout may revisit. |

Checks: S21 `FindReport`, `ErrUnsupportedReportVersion`; S05 `GetSpec`, `SpecHash` (bare hex, D20); S52 `Diff` and `NextVersion`. All match. Owns cell (`version_service`, `promotion_rule`, model, repository, errors, `history`/`rollback` commands) covers §5. No goroutines and no context (D19). Rollback writes only `live.json`. No CROSS-SPEC.md line targets S56. `check_spec.sh` → ok.

## Late cross-spec fixes
| item | section | change |
|---|---|---|
| §8 `live.json` wording (R10 cross-spec) | §8, D22 | Checked only: already applied. §8 says S51's runner does not read `versions/live.json`, runs use the project folder pinned by `deployment.json`'s `spec_hash` (S51 D19), and cites D22. No stale "S51's runner reads `versions/live.json`" line remains. No change. |

VERDICT: pass
