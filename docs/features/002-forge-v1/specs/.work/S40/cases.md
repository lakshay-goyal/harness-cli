# S40 cases (full text lives in the spec; this is the working list)
EARS groups: input guards (nodeID, k, kind, eval_set path) · eval set ensure (reuse / generate / held-out split / save) ·
golden synthesis (core request shape, validation, dedupe, zero valid, core failure) · adversarial (7 cases, canary, boundary,
no string leaves) · run per sample (args, timeout, exit≠0, bad stdout, id mismatch, node_error, error_infra, retry once) ·
deterministic (schema, required, enum, length in code points, links stub, banned canary) · judge (request shape, verdict
validation, partial on binary, retry once, fell back) · metrics (schema_valid, rubric_pass, consistency_k<k>, downstream_fit,
held_out_rubric_pass, samples, infra_samples) · thresholds (defaults, overrides, unknown key → unknown, definite-fail rule) ·
results save (always, held-out outputs omitted) · scratch case files deleted · node missing → error_infra · cancel → exit 10.
Edge cases: empty spec node list, unicode node prompt, 0 golden valid, rubric file missing, intent missing, corrupt cases line 3,
schema_version 2 line, k=0/−1/21, consistency key mismatch with k, all samples infra, mixed infra + definite fail, judge returns
extra criterion, oversized stdout > 1 MiB, link with trailing period, case-insensitive canary, re-run reuses set.
Open questions: Q01 banned terms source; Q02 TS test file not owned; Q03 errors home; Q04 golden model; Q05 counts/ratio; Q06 retry count;
Q07 eval_set path meaning; Q08 main.ts delegation (S34).
