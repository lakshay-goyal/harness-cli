# S70 cases (full tables live in the spec; this is the working list)
EARS: R01 request shape; R02 binary resolve+preflight (exit 9); R03 task selection (filter, sorted, none -> exit 2, invalid -> 2);
R04 plan pairs + alternating order; R05 isolated dirs per arm/pair; R06 run arms in order, bounded workers; R07 runner error ->
error_infra arm (never pass); R08 any non-completed arm -> no_headline, no comparisons, exit 6; R09 score each arm (S66);
R10 compare metrics by direction, zero tolerance; R11 false_pass_rate required; R12 unknown metric / missing candidate value
-> regressed; R13 verdict ship -> exit 0; must_not_ship -> exit 6; R14 ab_result.json written last, every verdict; R15 save
failure exit 1; R16 cancel -> verdict cancelled exit 10; R17 scoring failure exit 1 with no headline saved; R18 logs; R19 command
prints table/JSON then error; R20 --json DTO.
Edges: same binary both arms (A/A allowed); odd pair count; 1 task; workers > tasks; bare name binary on PATH; binary prints
nothing; version exits non-zero; preflight timeout; filter matches nothing; task folder invalid; runner returns error;
run status unknown string -> treated as blocked; ctx cancelled mid-run; metric only in one scorecard; NaN value -> regressed;
float noise 1e-12; false_pass_rate absent both sides; save fails after runs (result lost -> exit 1, runs stay on disk).
Open questions: S66/S67 names (Q01,Q02); tolerance (Q03); wall time/cost strict (Q03); both-unavailable (Q04); Owns gap (Q05);
continue after infra block (Q06); workers default 1 (Q07); filter semantics (Q08).
