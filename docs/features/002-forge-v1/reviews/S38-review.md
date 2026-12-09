# S38 review (design-variants)

## Findings

| ID | Severity | Owner | File | Summary | Status (round 1) |
|---|---|---|---|---|---|
| F01 | blocker | fixer | internal/services/design_service_prompts_test.go:106 | T26 asserted four `</data>` tags and the raw claim text, which cannot both hold; `make verify` failed | fixed (assertion now expects the json.Marshal-escaped text; 16ac232) |
| F02 | minor | human | specs/S38-design-variants.md:61 | D12 and E26 lost their JSON escapes | fixed by recorded decision (escaped reading recorded; the spec text itself must be restored by re-running feature-spec, never by hand) |
| F03 | minor | fixer | internal/services/design_service.go:961 | No test for "anything else on load -> ErrLoadingVariant" | fixed (TestPickVariantReturnsLoadingVariantForAnUnreadableVariantFile) |
| F04 | minor | fixer | internal/services/design_service_fakes_test.go:796 | Run id in the BlockPhase reason was not asserted | fixed (exact reasons asserted, before-run form decided) |
| F05 | minor | fixer | internal/services/design_service.go:685 | Proposal edge with more than two entries was silently accepted | fixed (checkProposalEdgeLengths plus a T15 case) |
| F06 | nit | fixer | internal/cli/design_command.go:166 | No pick hint when nothing is pickable, unrecorded | fixed (decision recorded, T43 pins both endings) |
| F07 | nit | fixer | internal/services/design_service.go:981 | Magic number 12 | fixed (gateNoteHashLength) |
| F08 | nit | fixer | internal/services/design_service.go:903 | Variant line format written twice | fixed (mappers.ToVariantLineText) |

Open blockers: 0. Open majors: 0.

## Checks

From the lead's own `make verify` run (exit 0) in the worktree:

- fmt_check: passed
- vet: passed
- build: passed
- test: passed
- test_e2e: passed
- cover: passed (total 91.4%, minimum 60%)
- lint: not run (golangci-lint is not installed)
- extra: passed (typescript-sidecar, python-sidecar with 243 passed and 1 skipped, typescript-runtime)

## Verdict

ready. 0 blockers and 0 majors are open, and fmt_check, vet, build, test, test_e2e and cover all passed. F02 needs a later feature-spec re-run to restore the spec text. It is minor and does not block.
