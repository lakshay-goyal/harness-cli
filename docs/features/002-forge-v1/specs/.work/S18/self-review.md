# S18 self-review (spec-reviewer list + 05/06/08)
| id | severity | section | problem | fix |
|---|---|---|---|---|
| F01 | major | R22/E35 | "core missing" was any exit-9 error, which would hide a broken core verdict as "no judge" | R22 narrowed to nil core or ErrSidecarUnavailable; D19 added; E34/E35 rewritten |
| F02 | minor | §3 | D19 out of order | moved after D18 |
| F03 | minor | §4.4 | core judge system prompt is a constant, not S08 judge.md | kept (06 signature takes only the profile); Q05 |
| F04 | minor | §4.8 | factory signature is new (not in 06) | additive refinement; reported |
Codex flags all verified against local `codex exec --help` (0.172.0). Owns respected: adapters {codex_judge_adapter,core_judge_adapter,judge_adapter_factory,process_runner}*, config/judge_config*, apperrors/judge_errors.go. No hot spot edited. Relies only on S07/S08 §4 (wave 1) and S09 ErrSidecarUnavailable (wave 1).
check_spec re-run: ok.
