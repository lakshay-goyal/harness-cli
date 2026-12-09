# S65 built: Research staleness re-check

## What was built
- `forge claims recheck [--all]`: finds research claims that are due (marked stale, or in scope and never checked
  or last checked over 12 months ago; `--all` takes every claim that is not rejected), re-researches each one with
  the researcher agent, re-verifies it with S31 `CheckClaim`, saves the result and tells the update flow what changed.
- A deploy guard: `NewClaimCheckedDeployService(inner, recheck)` wraps S51's `DeployService`. `Deploy` first runs
  `RecheckBeforeDeploy`; `Undeploy`, `StartRun` and `DecideRun` pass straight through.

## Files by layer
| layer | file |
|---|---|
| errors | `internal/apperrors/claim_recheck_errors.go` (`ErrClaimsUnconfirmed`, `ErrClaimsBlockDeploy`, `ErrClaimRecheckCancelled`, `ErrClaimRecheckInternal`) |
| service | `internal/services/claim_recheck_service.go`: types, constructor, the feature function `RecheckClaims`, per-claim run, request and prompt, audit, save, impact, logs, `RecheckBeforeDeploy`, the deploy decorator |
| guards | `internal/services/claim_recheck_service_guards.go`: `SelectDueClaims`, `RateLimitBoundNodes`, output rules, `newClaimRecheckCandidate`, `ClaimValueChanged`, unconfirmed reason, pending changed claims |
| command | `internal/cli/claims_command.go` |

Per the beginner-first rule (D39) the spec's selection, output, prompt and deploy files are merged into the service and guards files. Every name and signature of spec section 4 is kept.

## Rules
- A claim is confirmed only when S31 says `verified` and not `Stale`. Anything else is `unconfirmed`: the old claim is kept, marked `Stale`, and exit code 7 follows.
- A changed claim keeps its id, so `research://claims/<id>` bindings stay valid. Audit entries (`claim_changed`, `claim_unconfirmed`) are written before the claims file (fail closed).
- Any error from a dependency, or a cancel, stops the run and saves nothing.
- A deploy is blocked (`ErrClaimsBlockDeploy`, exit 7) by any unconfirmed claim, or by a `claim_changed` audit entry bound to a node of the live spec that is not older than the newest approved `verify_thresholds` gate.
- Logs carry ids, reasons, outcomes and counts only.

## Data on disk
`research/claims.jsonl` (rewritten once, file order kept) and `.forge/audit.jsonl` (new kinds `claim_changed`, `claim_unconfirmed`). Nothing else.

## Wiring still needed (S68, wire-wave-8)
Build `services.NewClaimRecheckService(...)` with the dependencies of spec section 8, register `newClaimsCommand(claimRecheckService)` in `root_command.go`, wrap the deploy service with `services.NewClaimCheckedDeployService`, and add e2e rows T22 and T23. This spec does not touch `app.go` or `root_command.go`.

## How to try it
`go test ./internal/services/ -run 'ClaimRecheck|SelectDueClaims|RateLimitBoundNodes|ClaimValueChanged|RecheckClaims|RecheckBeforeDeploy|ClaimCheckedDeploy|DecodeClaimRecheck|BuildClaimRecheck'` and `go test ./internal/cli/ -run ClaimsRecheck`. After wiring: `forge claims recheck`, `forge claims recheck --all`.
