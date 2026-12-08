# S42 review (fresh context, stage 6)

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F01 | minor | §9 Q03 | The safe default said "no apperrors file owned"; D16 now gives every spec an implicit apperrors file. | Reworded: `ctx.Err()` stays unchanged by choice, and the callers (S54, S46) map it. |
| F02 | minor | §2 R06 | `CheckVersion` only proves that node starts. S42 does not apply S34's minimum-version rule (`guardNodeVersion`, ≥ 22.18). An older node cannot strip TypeScript types, so the test file crashes and R19 still gives `error_infra`. Fail-closed holds, but the message is less clear. | Not changed. The outcome is safe, and S34 owns the version rule (§8). |
| F03 | info | §4 | Checked S02 `RunBounded(ctx, tasks []func(context.Context) error, workerLimit int) []error`, `FileStore.FileExists`/`RootDirectory`, S34 `NodeRunner`/`NodeRunRequest`/`NodeRunResult`, S21 `LayerResult`/`NodeResult`/`CombineCheckStatuses` (fail > error_infra > unknown), and the 06-contracts §5 `L1RunnerService.RunNodeTests(ctx, nodeIDs) (models.LayerResult, error)`. All match. Workers write only their own result slot and log nothing; the logs come after fan-out (ADR 0005). §5 files are inside the Owns cell. | — |
| F04 | info | S43 seam | The `*NodeTestFileRunner` methods `CheckVersion` and `RunTestFile` are what S43's `EdgeTestFileRunner` needs. I check this from S43's side. | — |

No CROSS-SPEC.md lines and no REVIEW FLAGs are aimed at S42.

VERDICT: pass
