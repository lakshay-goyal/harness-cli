# S49 cases (summary; full text lives in the spec)

Groups: run id choice + shape (R01-R03); preconditions: project, phase order, summary present/completed, labels not yet recorded (R04-R08);
reading ledger/transcript/summary + bad lines (R09-R10); representative selection: strata, quotas, spread, seed offset (R11-R13);
edge selection priority (R14-R15); no samples (R16); "would happen" text + redaction + preview cap (R17-R18);
questions: verdict, reason, final decision (R19-R21); labels append once, all-or-nothing (R22-R23);
gate approve → CompletePhase / reject → BlockPhase + exit 7 (R24-R25); audit + logging (R26); command (R27-R29).

Edge cases: --run bad shape/traversal; report missing; report without L3 run id; summary missing; summary aborted; ledger missing (= empty);
ledger bad line; transcript missing (= no fault info); 0 entries + 0 failures; 3 entries (fewer than 5); 40 entries 12 strata;
one stratum of 30; seed 0 and seed huge; duplicate keys; entry without key; payload with ANSI/bidi + secret; payload 1 MB;
prompter EOF mid-way (nothing written); disk full on append; labels for run already present; labels file corrupt line;
user accepts with thumbs-down; user rejects all-up; phase simulate already running (no restart); verify not passed (exit 5).

Open questions with defaults:
Q01 label → S40 EvalCase mapping needs the node's input; ledger has payload only, trace only inputs_hash → S49 writes labels only; mapping proposed in §8 for S40/S48 follow-up.
Q02 gate when some samples are thumbs-down → final confirm question decides; recommended "no" when any fail; default "no" (fail closed).
Q03 which run when --run absent → L3 Simulation.RunID of latest verify report (S21); no S44 pointer (same wave).
Q04 re-accepting the same run → refuse exit 4 (a new simulate gives a new run id).
Q05 rejection exit code → 7 (needs a human), mirrors ErrMustGapRejected.
Q06 no samples at all → exit 7 ErrNoAcceptanceSamples.
