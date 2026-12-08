# S08 review (fresh context, stage 6)

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F01 | minor | §9 Q08 | The strict YAML helper name was left open. | Fixed: names S02 §4.5 `decodeYAMLStrict(data []byte, target any) error`. |
| F02 | minor | §4.8, D18 | `repositories.ProfileDecodeError` is a typed error outside `internal/apperrors`. | Kept: it is a repository-internal marker with no exit code, the same pattern as S04 D05 `IntentDecodeError`; the service maps it to `apperrors.ErrInvalidProfile`. (S06 put its equivalent in apperrors; the feature has two patterns. Branch review may want to pick one.) |
| F03 | minor | D17, §4.10 | `services.ResolveExistingPath` does file-system reads (`Lstat`/`EvalSymlinks`) in the services layer. | Kept: it is injected (tests use a fake), only reads link metadata, and S08 owns no storage file. Listed in REFINEMENTS risks. |
| F04 | minor | §4.5 | "A later spec adds MCP tools by adding rows", but S15 D06 / S16 D04 hard-reject any tool outside the eight. | Kept: MCP tools are out of scope in v1 (§8). A later spec adding a row must also widen S15/S16's list. |
| F05 | minor | R21, §4.2 | S09 wire adds `run_id` to `gate.decide_tool_call` params; `models.ToolCallRequest` has no `RunID`. | Kept: S17 owns the wire struct and checks run/phase/profile (S09 D10, S17); unknown wire fields are ignored by `encoding/json`. |
| F06 | minor | §4.4 | Architect and researcher may read `.forge/acceptance/**` (only builder denies it). | Kept: PRD §10.5 forbids held-out cases to builders; architect is not a builder. Revisit if S49 says otherwise. |

Checks done: names vs 06-contracts §5 S08 (refined, nothing renamed); tool list Read, Write, Edit, NotebookEdit, Glob, Grep, WebSearch, WebFetch matches S15 D06 and S16 D04 exactly, and `Bash`/`Agent` excluded in all three; models match decisions D08 (verifier/spec_reviewer sonnet recorded as Q03); `models.PhaseDeploy` exists (`internal/models/project_state.go:23`); exit codes 1/2/3 only; §5 files inside S08 Owns (+ built doc); gate is stateless (safe on S09 reader goroutine, no own goroutine); logging only in services, never `input_json`; fail closed (every failure is a deny, T21/T22); no live external write outside deploy (T20); judges/builders isolation via read denylists (T23). Every requirement has a test row.

VERDICT: pass
