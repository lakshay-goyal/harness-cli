# Questions · Stop the research rerun loop (GATE)

Product decisions for a human. Each has a recommended option and a default used if it is left unanswered.
The answers go in `03-answers.json`, written only from the human's replies.

### Q01 · Which model does the quote check's judge use?
- Why it matters: today the judge gets the person's login model (for example `deepseek/deepseek-v4.1-flash`),
  which codex cannot run, so every judge call fails. The choice decides whether there is a new setting to
  document, and which model grades the claims.
- Options: A) Codex uses its own default model (no model is passed to it); the built-in judge, used when codex is
  missing, keeps the model it gets today (recommended) · B) Like A, plus a new optional setting
  `FORGE_JUDGE_MODEL` that, when set, names the model for both judges · C) A new required judge setting with a
  fixed default, used by both judges, and the login model is never used by the judge
- Default if unanswered: A
- Affects: R01, R02, R03

### Q02 · When the judge keeps failing, does the quote check still stop judging?
- Why it matters: fail-soft means one failure no longer stops the run. But if the judge is broken (as on
  2026-12-13), trying all 96 claims means 96 failing calls and a long wait for nothing.
- Options: A) After 3 judge failures in a row, stop asking the judge for the rest of this run: leave the remaining
  claims unchecked, keep everything already checked, and go on to the gap analysis (recommended) · B) Ask the judge
  for every claim no matter how many fail · C) Keep today's stop after 3 failures in a row, but save the claims
  checked so far and do not go on to the gap analysis
- Default if unanswered: A
- Affects: R04, R09, R11

### Q03 · How is a claim the judge could not check marked in `claims.jsonl`?
- Why it matters: this is what the person and every later step read. A new status changes what "unverified"
  means for the gap analysis and for the retry, which picks up only unchecked claims.
- Options: A) Its status stays `unverified`, and the reason `judge_error` is saved on the claim so a reader can
  tell "not checked" from "checked and not supported" (recommended) · B) A new claim status `judge_error`, which
  a retry also picks up · C) Status `unverified` only; the reason is in the log, not in the file
- Default if unanswered: A
- Affects: R04, R06, R11

### Q04 · Does fail-soft also cover a network that is down?
- Why it matters: today 5 failed page fetches with no success also stop the quote check. If the network is really
  down, the gap analysis (also a network call) would fail next anyway.
- Options: A) Keep the network stop, but the claims checked before it stay saved and `run_research` says the
  network was down and to retry later (recommended) · B) Make it fail-soft like the judge: mark the claims
  unchecked and go on to the gap analysis
- Default if unanswered: A
- Affects: R05, R08, R13

### Q05 · What happens to `from_scratch` in the agent's `run_research` tool?
- Why it matters: `from_scratch` wiped the paid research three times on 2026-12-13. Dropping it is the safest;
  but then the person cannot ask the agent in chat to start research over.
- Options: A) Keep it, but Forge itself asks the person in the terminal "Forget all research (N claims) and start
  again?" before wiping; on "no" nothing is wiped and the agent is told so (recommended) · B) Drop it from the
  agent tool; to start over, the person runs `forge research` themselves · C) Keep it, but refuse it when the last
  `run_research` failed after the facets were done
- Default if unanswered: A
- Affects: R15

### Q06 · Is the "same tool fails twice" rule only in the prompt, or does Forge enforce it?
- Why it matters: on 2026-12-13 the agent ignored the person's request to move on, so a prompt rule alone may not
  hold. An enforced stop is sure but adds behaviour to every tool.
- Options: A) The prompt says it, and Forge also enforces it: when the same tool has failed twice in a row, a
  third call is not run and the agent gets "this tool failed twice; stop and tell the person". The count starts
  over when the person sends a new message (recommended) · B) Prompt rule only: "when the same tool fails twice
  in a row, stop and tell the person" · C) Prompt rule only, counting two failures of the same tool anywhere in
  the session
- Default if unanswered: A
- Affects: R18, R19

### Q07 · What exit code do `forge research`, `forge new` and `forge exec` give when some claims stayed unchecked?
- Why it matters: scripts and `forge exec --json` read the exit code. Today such a run ends with exit 9.
- Options: A) Exit as usual (0 or the gate's code), with one warning line that says how many claims the judge could
  not check (recommended) · B) Finish the gap analysis, then still exit 9 so scripts notice · C) A new exit code
  for "research finished with unchecked claims"
- Default if unanswered: A
- Affects: R11, R12

### Q08 · What happens when no claim could be verified because the judge failed for all of them?
- Why it matters: the gap analysis needs at least one verified claim, and blocks research without one. The person
  must be told the judge failed, not that research found nothing.
- Options: A) Research is blocked as today, but the reason and the `run_research` result say the judge could not
  check the claims, and to fix the judge or retry later without `from_scratch` (recommended) · B) Skip the gap
  analysis, leave research `running`, and report the judge failure
- Default if unanswered: A
- Affects: R09, R10, R13

### Q09 · Is a spend cap in scope?
- Why it matters: the loop spent $13.75 against a $2 a month budget. The three fixes stop the loop, but nothing
  would stop another costly run.
- Options: A) Out of scope: note the budget overrun as a separate feature (recommended) · B) In scope: stop a
  research run when the project's budget is spent
- Default if unanswered: A
- Affects: R20
