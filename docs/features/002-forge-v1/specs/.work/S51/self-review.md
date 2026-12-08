# S51 self-review (spec-reviewer list + 05/06/08)
- Contradictions: none found. Refinements (not renames): `forge runs start [--scheduled]` sub-command (D01); Deployer methods take ctx (D18); new files deploy/runs.jsonl, run.lock, crontab.backup, scheduler.log, fake_scheduler.json, runs/<id>/output.log; 4 new env vars. Reuses S03 ErrGateNotApproved.
- Owns: every §5 file matches the 08-workflow.md:74 globs (guards/fakes files use the deploy_service*, approval_service*, deployer*, deploy_command* prefixes). No hot spot touched.
- Dependencies only earlier waves: S03, S04, S05, S10, S13, S18, S27, S34.
- Fixed (major): R35 had no service-level load-failure test → added to T26. Fixed (minor): NewRunID closure dependency replaced with RandomSource io.Reader (no closure in wiring).
- Invented decisions: canary length/reset, run exit codes, auto target, catch-up window, backup mode → all in §9 with safe defaults.
- Safety: fail closed (no auto-approval in canary or L0/L1; expired approvals cannot be approved; broken crontab block refused); no secrets in entries; output redacted (S13).
- Known risks: lock takeover TOCTOU between two stale-takeovers; crontab backup 0644; secrets for scheduled runs unsolved (Q05).
