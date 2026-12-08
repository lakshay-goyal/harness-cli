# S68 self-review (spec-reviewer list + 05/06/08)
- Contradictions: none with 05 §3.2 (only hot spots + D19 files); S69 wiring moved to S71 per wave rule and S69 §8 (Q01 REVIEW FLAG; caller brief said S68).
- Invented decisions: Q02 (update uses unwrapped deploy) and Q03 (fix stand-in) are open questions with safe defaults; D03 factory design sourced to S63 §8 + research.
- Testability: every R has a T row; factory proven by T03/T04 through App.CandidateServicesFactory (exported field so cli_test can reach it without an app_test.go outside Owns).
- Repo rules: helpers ≤ 40 lines, no closures (named openBenchTaskRepository/openScorecardTaskArtifacts), stdlib only (filepath.IsLocal), typed errors (ErrInvalidInput, ErrBuildingApplication).
- Risk: candidate App rebuilds every service per OpenWorkspace (twice per update) — cheap, no I/O at build; accepted for "same constructors" guarantee.
- Risk: T02 assumes S62's command calls the fix-loop service on a plain `forge verify`; if S62 skips it when no flag is set, T02 must pass `--fix-budget 1`. Noted for builder.
check_spec: ok (after rewording cross-spec R ids in §2).
