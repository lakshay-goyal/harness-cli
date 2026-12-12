# Contracts · Stop the research rerun loop

Both sides of every seam this feature touches. Base: the working tree with the uncommitted 008 changes (see
`06-context.md`). The specs' section 4 may only refine these, never contradict them.

## Commands & flags

No command, flag or exit code is added or removed.

| command | args | flags | output | exit codes |
|---|---|---|---|---|
| `forge` / `forge -p` (agent) | prompt | unchanged | the `run_research` tool result text changes (below); a repeated failing tool shows the refusal text | unchanged |
| `forge research`, `forge new`, `forge resume`, `forge exec` | unchanged | unchanged | unchanged stdout; stderr gains one Warn log line when the judge could not check some claims | 0 or the gate's code when some claims stay unchecked (was 9); 9 only for the network stop; 7 when no claim is verified (unchanged code, new message when the judge failed); 10 on cancel |

### Agent tool `run_research`

| side | today | after |
|---|---|---|
| arguments | `{"from_scratch": bool}` (`agent_tools.go:65`) | same schema; description says Forge asks the person first and never to use it to recover from a failure |
| success result | the `GapAnalysis` JSON (`agent_tools.go:190`) | JSON object `{"facets_done": true, "claims_saved": N, "claims_the_judge_could_not_check": K, "gap_analysis": <GapAnalysis>, "next": "<advice>"}` |
| failure result | `error: <cause>` | `error: <ErrResearchStepFailed text>`: what is done, which step failed, the cause, what to do (never `from_scratch`) |
| from_scratch = true | wipes at once | asks confirm question `agent.research_from_scratch`; "yes" wipes and runs; anything else returns the text result "the person chose to keep the research …" and changes nothing |

### Agent loop

| side | today | after |
|---|---|---|
| a tool call whose tool already failed twice in a row in this turn | runs | not run; result `IsError: true`, text starting `not run: <tool> failed twice in a row` |
| count reset | — | every new user prompt (`RunTurn`) starts with an empty count |

## Files

| path | format | schema version | writer | readers |
|---|---|---|---|---|
| `.forge/research/claims.jsonl` | JSON lines, one `Claim` per line; new optional key `"unchecked_reason":"judge_error"` after `"stale"` | 1 (unchanged, D1719) | quote verifier (now after every claim), `ResetFacets`, facet appends | gap service, agent `run_research`, pipeline research step, `forge research` reports, claim recheck |
| `.forge/state.json` | research `blocked` reason text | unchanged | gap service via `PhaseService.BlockPhase` | `project_status`, `forge status` |

## Go interfaces

Existing, unchanged signatures:

```go
// internal/services/research/quote_verifier_service.go:50
type QuoteVerifierService interface {
	VerifyClaims(ctx context.Context, claims []researchmodels.Claim) ([]researchmodels.Claim, error)
	CheckClaim(ctx context.Context, claim researchmodels.Claim) (ClaimCheck, error)
}
// internal/adapters/judgeadapters/judge_adapter.go:11
type JudgeAdapter interface {
	Judge(ctx context.Context, request JudgeRequest) (JudgeResult, error)
}
// internal/services/agent/agent_service.go:30 — AgentService unchanged.
// internal/services/research/research_facet_service.go:76, gap_service.go:36 — unchanged.
```

New or changed:

```go
// internal/models/researchmodels/claim.go
const ClaimUncheckedReasonJudgeError = "judge_error"
type Claim struct {
	// … existing fields unchanged …
	Stale           bool   `json:"stale,omitempty"`
	UncheckedReason string `json:"unchecked_reason,omitempty"` // NEW: judge_error when the judge could not check it
	SchemaVersion   int    `json:"schema_version,omitempty"`
}

// internal/apperrors/researcherrors/gap_errors.go
type ErrNoVerifiedClaims struct {
	ClaimsJudgeCouldNotCheck int // NEW: claims left unverified because the judge failed
}
func NewErrNoVerifiedClaims() error                                            // unchanged
func NewErrNoVerifiedClaimsAfterJudgeFailures(claimsJudgeCouldNotCheck int) error // NEW

// internal/apperrors/agenterrors/agent_errors.go
type ErrResearchStepFailed struct { // NEW
	FacetsDone  bool
	ClaimsSaved int
	FailedStep  string
	Advice      string
	Err         error
}
func NewErrResearchStepFailed(facetsDone bool, claimsSaved int, failedStep string, advice string, err error) error
```

Unexported seams (named here so the specs agree):

```go
// internal/services/agent/agent_service.go
func (service *agentService) runToolCalls(ctx context.Context, session *Session, toolCalls []openrouteradapters.ToolCall,
	prompter shared.Prompter, observer Observer, failedCallsByTool map[string]int) // gains the last parameter
// internal/services/agent/agent_service_guards.go
func guardToolMayRunAgain(toolName string, failedCallsByTool map[string]int) bool // NEW
// internal/services/research/gap_service_guards.go
func guardHasVerifiedGapClaims(verifiedClaims []researchmodels.Claim, allClaims []researchmodels.Claim) error // gains allClaims
```

## Errors

| type | exit code | error code | change |
|---|---|---|---|
| `ErrQuoteVerificationAborted` | 9 | `quote_verification_aborted` | no longer returned for judge failures |
| `ErrQuoteVerificationCancelled` | 10 | `quote_verification_cancelled` | unchanged; claims checked before the cancel stay saved |
| `ErrNoVerifiedClaims` | 7 | `no_verified_claims` | message when `ClaimsJudgeCouldNotCheck > 0`: `no verified claims to build the reference workflow from: the judge could not check <K> claims; fix the judge (codex, or FORGE_JUDGE) or retry later in forge (run_research without from_scratch) instead of starting research over` |
| `ErrResearchStepFailed` (new) | `sharederrors.ExitCodeFor(Err)` | `research_step_failed` | agent tool error only |
