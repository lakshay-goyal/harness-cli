# Review of slice 8 (aa5d00d..e9010eb): 0 blockers, 2 majors, 5 minors. Not fixed yet.

Worktree `../harness-cli-worktrees/012-08-one-build-check`.

| Id | Severity | Place | Problem | Fix |
|---|---|---|---|---|
| F01 | major | `definitions.go:190`, `schemas.go:88`, n8n `guards.go` | Older specs with a schema `Record` or free-text `on_fail` built before and are refused now; also `update --reinstall` (`update_service.go:1508`) | D59 |
| F02 | major | n8n `guards.go` `findN8nOnFailProblems`, `spec_service_guards.go:126,408-417,594`, `definitions.go:99` | Second copies of rules (on_fail form, id length, repeated ids, id pattern, route grammar). They differ: `" route(nobody)"` passes both | One copy in `definitions`, used by n8n and design |
| F03 | minor | `spec_problem_fixes.go:18-34` | Fix texts found by searching the message; half untested | Put the fix in each rule, or test every entry |
| F04 | minor | `script_inference.go` `correctProposalSchemas` | A text schema shared by an llm and a transform node changes both | Own schema for the llm node, test |
| F05 | minor | `fix_loop_service_guards.go:36` | Says "fix spec.yaml" | "ask Forge in the chat to fix the design" |
| F06 | minor | `spec_service_guards.go:593`, `AGENTS.md` section 3 | False comment; the new import is not documented | Correct both |
| F07 | minor | `design_mapper.go:65` | The rename line is shown twice in `forge design` with a pick | Once, on its own line |

At the merge: keep `DisplayName` in `internal/services/shared/display_name.go`; turn an error of `FrameworkOf` (slice 4) into a finding in `can_be_built_rule.go`.

State after 38895df: F02 to F06 fixed. F07 is open again (D64). F01 waits for the merge of slice 4 (D59, D60).
