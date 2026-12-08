# S29 cases (outline; the spec §2/§6/§7/§9 hold the final text)

## Flow decided (sources in spec §3)
RunIntake: Validate → CurrentState (ErrProjectNotFound 3) → signed intent exists? ErrIntentAlreadySigned 4 →
StartPhase(intake) → ClassifyRequest (refuse → BlockPhase + ErrRequestRefused 8; classifier fail 9; cancel 10) →
MatchRecipe/GetRecipe/PinRecipe → draft intent (goal, recipe_id) → --use-defaults: AssumeDefaults first →
rounds (≤3, ≤16 questions total, ≤8 per round via engine): stop at ambiguity 0; LLM proposal (intake_questions schema:
prefills with verbatim evidence, rewording) validated in Go, fallback to engine questions on any LLM failure →
Ask (≤3 tries per question; S29 value checks budget/timezone) → ApplyAnswer → events question/answer →
L2 without canary_runs adds a required canary_runs slot (default 3) → AssumeDefaults for the rest →
structured fields from assumptions (budget, inputs, outputs, failure_policy, irreversible_actions) →
ApplyVerdictToIntent (regulated → L1) → criteria draft (criterion_rewrite schema) → ≤3 rewrite rounds while
FindUntestableCriteria non-empty → SaveIntent → signing problems? ErrIntakeDraftIncomplete 5 (draft saved) : intent.
SignIntent(ctx, req): Validate → GetIntent (3) → signature matches hash: repair gate if phase not passed, else no-op →
problems (CheckIntent, untestable, open required slots) → ErrIntentNotSignable 5 → ClassifyRequest(goal) (8/9/10) →
regulated mismatch → 5; CheckIntentAutonomy (8) → hash → SaveIntent → StartPhase if not running → RecordGate → CompletePhase.

## Edge cases (checklist)
blank/long/unicode goal; blank --answers; missing/corrupt answers file (S19 errors 3/2); answer file missing key (S19 2);
stdin closed (S19 10); ctx cancelled mid-interview (10, nothing saved); run twice (draft replaced; signed → 4);
save fails (1, phase stays running); malformed LLM JSON / unknown slot / evidence not in goal / safety slot prefill;
LLM upstream error (fallback, warn log); token budget spent (fallback); prompt injection in goal (data tags, json escaped);
model output with control chars (sanitized); untestable after 3 rewrites (draft incomplete 5); sign before intake (3);
sign twice (no-op); sign after edit (re-sign, later phases stale via StartPhase); sign with L3 + regulated (8);
recipe lock conflict (4); no project (3); timezone "Local" re-asked; budget "twenty" re-asked then 2.

## Open questions → safe default
signer identity → --signed-by flag, default "user"; sign re-runs policy → yes (fail closed);
failure_notify default → "forge status", on [run_failed], assumed; financial words list; draft vs error exit → 5;
mid-interview "use defaults" keyword → not supported (flag only); unused answer-file keys → not reported.
