# S70 brief · ab-paired-runner
Task row (08-workflow.md:95): S70 | ab-paired-runner | REQ-F13 | depends S66, S67 | wave 9 | deep |
Owns: int/services/{bench_ab_service,ship_rule,counterbalance}*, int/models/ab_result.go, int/cli/bench_ab_command*.
Implicit (D16): int/apperrors/ab_paired_runner_errors.go. Wiring: S71 (wire-wave-9).
SPEC-NOTES S70: `forge bench ab --baseline --candidate`: same tasks both arms, counterbalanced alternating order (no seeded
shuffle), isolated pairs, scorecards via S66, ship rule (no regression, false-pass <= baseline, no infra-blocked pair else no
headline, exit 6).
REQ-F13 (02-requirements.md:27): "A/B with ship rule"; tests: "fail-closed headline test; counterbalance test".
PRD §11.3 (00-prd.md:684-704): ship only if no metric regresses, false-pass <= baseline, no infra-blocked pair; same tasks both
arms; "counterbalanced run order"; pi rejected seeded shuffling (biased order); fail-closed headline: any infra-blocked pair
=> no aggregate number. §11.2 metrics list (00-prd.md:673-683). §11.1 run = forge exec --json isolated per task.
Contracts: 06 §1 `forge bench ab --baseline <binary> --candidate <binary>` (S70) "ship rule; exit 6 if it must not ship";
`forge bench run [--tasks dir] [--filter] [--out dir]` (S67). §3 exit 6 includes "A/B ship rule". §8 run ids.
05-arch §6 RunBounded allowed for bench tasks; §8.1 infra error = error_infra never pass/fail.
S18 ProcessRunner{Run, LookPath}; S02 RunBounded(ctx, []func(ctx) error, limit) []error, FileStore AppendFile/ListFiles.
S59 written: models.BenchTask{ID, Request, ...}, BenchTaskRepository{ListTaskIDs, FindTask, FindPersona}.
S66, S67 NOT WRITTEN at spec time (no .work/S66; .work/S67 has brief+research only) -> assumed names go to §9.
Owns gap: no request/repository/DTO/mapper in Owns -> request an Owns extension (precedent D18 for S55).
