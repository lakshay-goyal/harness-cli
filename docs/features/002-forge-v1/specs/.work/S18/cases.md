# S18 cases (full lists in the spec §2, §6, §7)
Design choices:
- ProcessRunner: generic, no logging, raw errors (not found → errors.Is exec.ErrNotFound; request timeout → errors.Is
  context.DeadlineExceeded while ctx is alive; ctx done → ctx.Err()). Non-zero exit is a result, not an error. Output capped.
  Process group kill (unix) in its own files, WaitDelay 2 s. No goroutine of ours (os/exec copies pipes itself).
- Codex judge: temp dir (0700) with materials.json, rubric.md, verdict.schema.json; prompt on stdin with the rubric and
  the materials HTML-escaped inside <data> (so "</data>" cannot appear); verdict from -o file; usage from turn.completed.
- Core judge: fresh context (no resume), no tools, empty absolute temp working directory, model = request.Model or profile
  model, discard sink (judge cost travels in JudgeResult.Usage).
- Factory: codex → fallback wrapper: LookPath each call; missing → core judge with FellBack=true; core unavailable too →
  ErrNoJudgeAvailable (9). codex present but failing → ErrJudgeFailed (9), no fallback (Q03 says "not installed").
Edge cases walked: blank run id/rubric, materials not JSON/object, schema missing/not object, codex not found, start failure,
timeout, cancel, exit 1 with stderr, exit 0 + turn.failed, verdict file missing/empty/not object, huge stdout, bad JSONL lines,
temp dir create/write failure, cleanup always, core stop reason max_turns, core no structured output, core nil, both missing.
Open questions: model per adapter, --ignore-user-config, fallback on codex auth failure, FellBack for explicit core,
judge system prompt source, judge events not logged, read isolation limit of codex read-only sandbox, cost 0 for codex.
