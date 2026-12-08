# S27 findings
- No runtime folder yet; S26 (same wave) creates internal/assets/typescript_runtime_assets.go with `//go:embed typescript/runtime` (folder embed) → S27 files are embedded with no Go change (S26 spec §4.6). S27 may not rely on S26 at build time: its tests run alone in the folder.
- S02 spec D17/D19 §4.9: `make test-runtime` = `run_or_not_run.sh typescript-runtime internal/assets/typescript/runtime node 22.18 node --test` (no file list; *.test.ts found automatically).
- S02 spec: Go `ListFiles` hides `*.tmp` (REFINEMENTS S02) → TS temp files end in `.tmp`.
- 06-contracts.md:416-421 (S27 exports), §2 rows sim/approvals/runs, §8 id formats.
- S05 spec :84-85, :119-120, :131-135, :182-186 (effects, replay, idempotency_key, HumanGate, PRD example).
- REFINEMENTS: S07 event data cap 64 KiB (adopted as trace output cap); S05 hash = sha256 canonical JSON, 64 lowercase hex, no prefix (adopted for inputs_hash).
- Node local v24.22.0 (06-context.md:52); target ≥ 22.18.
