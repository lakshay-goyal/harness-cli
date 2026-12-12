# Requirements · Stop the research rerun loop

Each card is one requirement. "Open" items become questions in `03-questions.md`.

## Fix 1 · Judge model

### R01 · Codex is never given a model it cannot serve
- **Priority:** must
- **Source:** 00-prd.md "Do not pass a non-codex model id to codex: give the judge its own model setting, or let codex use its default."
- **What it means:** when the quote check asks codex to judge, codex is not started with the person's login model
  (an OpenRouter id such as `deepseek/deepseek-v4.1-flash`) or any other model codex cannot run.
- **What we build:** with codex installed and a `forge login` model set, the quote check's judge calls succeed;
  the codex command line carries either no model or a model meant for codex.
- **How we keep it working:** unit test of the quote check's judge request with a login model set; adapter test of
  the codex command line; e2e test with a scripted judge that fails on a foreign model id.
- **Open:** use codex's own default, or add a new judge-model setting? What name, and what default (Q01).

### R02 · The built-in (core) judge also gets a model it can serve
- **Priority:** should
- **Source:** implied by R01. When codex is missing, the core judge is used; today the requested model (the helper
  model) overrides its own fallback model (`internal/adapters/judgeadapters/core_judge_adapter.go:62-66`), so the
  fix for codex must say what the core judge gets.
- **What it means:** whichever judge runs, the model it is asked for is one it can run.
- **What we build:** without codex, the quote check's judge runs on a model the core can serve (the login model,
  the judge's fallback model, or the new judge setting, as decided).
- **How we keep it working:** unit test of the fallback path with codex missing.
- **Open:** which model the core judge uses for the quote check (Q01).

### R03 · Other helper-model calls are unchanged
- **Priority:** must
- **Source:** implied by R01. The helper model also drives the use-policy check (`internal/app/app.go:694-698`);
  changing the judge's model must not change those calls.
- **What it means:** only the quote check's judge model changes.
- **What we build:** the use policy still runs on `FORGE_HELPER_MODEL`, else the login model, else the default.
- **How we keep it working:** existing use-policy tests stay green; one unit test pins the helper model choice.
- **Open:** none.

## Fix 2 · Fail-soft quote check

### R04 · A judge failure marks one claim, not the whole run
- **Priority:** must
- **Source:** 00-prd.md "Mark the claim `judge_error` / unverified and carry on"
- **What it means:** when the judge fails for a claim, that claim is left not checked, and the quote check moves on
  to the next claim. Three failures in a row no longer stop the run.
- **What we build:** after a run where the judge fails for some claims, the other claims have their real status
  and the failed ones say the judge failed.
- **How we keep it working:** unit tests: judge fails on claim 2 of 5; judge fails 3 times in a row then works.
- **Open:** is "judge failed" a new claim status, or `unverified` with the reason kept on the source (Q03)?
  Does the check ever still stop early when the judge fails for every claim (Q02)?

### R05 · Each checked claim is saved at once
- **Priority:** must
- **Source:** 00-prd.md "save progress per claim"
- **What it means:** a claim's new status reaches `research/claims.jsonl` as soon as that claim is checked, not
  only at the end of the run.
- **What we build:** if the run stops halfway (crash, Ctrl-C, a stop that still exists), the claims checked before
  the stop keep their status in `claims.jsonl`.
- **How we keep it working:** unit test with a run stopped after claim 3: claims 1–3 are saved, the rest unchanged;
  a failing-store test for a save error.
- **Open:** none.

### R06 · A retry checks only what is still unchecked
- **Priority:** must
- **Source:** implied by R04 and R05. Fail-soft leaves some claims unchecked; the next `run_research` must pick
  up just those (today it sends only unchecked claims, `internal/services/agent/agent_tools.go:193-210`).
- **What it means:** claims already verified or rejected are not judged again; claims the judge failed on are.
- **What we build:** a second `run_research` after a partial check makes judge calls only for the claims left
  unchecked.
- **How we keep it working:** unit test of the agent tool with a fake verifier counting the claims it receives.
- **Open:** none.

### R07 · Cancelling still stops the check
- **Priority:** must
- **Source:** implied by R04. Fail-soft must not swallow a cancel (Ctrl-C); today a cancel stops the run
  (`internal/services/research/quote_verifier_service.go:229-231,386-388`).
- **What it means:** a cancel stops the quote check at once, and what was checked so far stays saved (R05).
- **What we build:** Ctrl-C during the quote check ends it; checked claims are kept.
- **How we keep it working:** unit test with a cancelled context mid-run.
- **Open:** none.

### R08 · Network failures follow a decided rule
- **Priority:** should
- **Source:** implied by R04. Today five network failures with no successful fetch also stop the run and lose
  everything (`internal/services/research/quote_verifier_service.go:371-374`); the PRD speaks only of the judge.
- **What it means:** the network stop is either kept (now with progress saved, R05) or made fail-soft too.
- **What we build:** the decided behaviour when the network is down during the quote check.
- **How we keep it working:** unit test with a fetcher that always fails.
- **Open:** keep the network stop or make it fail-soft (Q04).

### R09 · Research goes on to the gap analysis after a partial quote check
- **Priority:** must
- **Source:** 00-prd.md "still let the research phase go on to the gap analysis"
- **What it means:** some claims left unchecked do not stop research; the gap analysis runs on the claims that
  were verified.
- **What we build:** `run_research` (and the pipeline's research step) reach the gap analysis and return gaps
  even when the judge failed for some claims.
- **How we keep it working:** unit tests of the agent tool and the pipeline research step with a partly failing
  verifier; e2e test of the agent session.
- **Open:** none.

### R10 · What happens when no claim could be verified
- **Priority:** should
- **Source:** implied by R09. The gap analysis blocks research when no claim is verified
  (`internal/services/research/gap_service.go:178-185`); with a judge that fails for every claim, R09 leads there.
- **What it means:** the person learns that research is blocked because the judge failed, not because the
  research found nothing.
- **What we build:** the decided outcome and message when every claim is unchecked because of judge failures.
- **How we keep it working:** unit test with a judge that always fails.
- **Open:** block with a clear reason, or skip the gap analysis and report (Q08).

### R11 · The quote check reports how many claims the judge could not check
- **Priority:** should
- **Source:** implied by R04 and R12. Once failures no longer stop the run, they must still be visible, or a broken
  judge goes unnoticed.
- **What it means:** the outcome of the quote check counts the claims left unchecked because the judge failed.
- **What we build:** a count in the `run_research` result and one warning line in the log.
- **How we keep it working:** unit test of the count.
- **Open:** none.

### R12 · `forge research` and `forge new` get the same fail-soft check
- **Priority:** should
- **Source:** implied by R04. The pipeline runs the same quote check (`internal/services/pipeline/pipeline_service.go:463-466`);
  `forge research` still starts from scratch on purpose (002 R11).
- **What it means:** the commands without the agent no longer lose all checks on a judge failure.
- **What we build:** the pipeline continues to the gap analysis; the command's exit code follows the decided rule.
- **How we keep it working:** command test of `forge research` with a partly failing scripted judge.
- **Open:** what exit code a pipeline run gets when some claims stayed unchecked (Q07).

## Fix 3 · Honest `run_research` result and no wipe loop

### R13 · `run_research` says which steps finished and which failed
- **Priority:** must
- **Source:** 00-prd.md "when the facets are done and only verification or the gap analysis failed, the result must say so"
- **What it means:** the agent reads, in plain words, that the facets are done and the claims are saved, and which
  later step (quote check or gap analysis) failed and why.
- **What we build:** a `run_research` result (also when it fails) that names each step and its outcome.
- **How we keep it working:** unit tests of the agent tool for: quote check failed, gap analysis failed, facets failed.
- **Open:** none.

### R14 · `run_research` tells the agent to retry without `from_scratch`
- **Priority:** must
- **Source:** 00-prd.md "tell the agent to retry without `from_scratch`"
- **What it means:** when the facets are done and a later step failed, the result says to call `run_research`
  again without `from_scratch`.
- **What we build:** that advice in the result text.
- **How we keep it working:** unit test on the result text.
- **Open:** none.

### R15 · The agent cannot wipe research to recover from a failure
- **Priority:** must
- **Source:** 00-prd.md "The agent must not use `from_scratch` to recover from a failure (require the user's confirmation, or drop it from the agent tool)."
- **What it means:** the paid research (facets and claims) is never wiped by the agent's own choice.
- **What we build:** either `from_scratch` is gone from `run_research`, or using it needs the person's yes in the
  terminal first.
- **How we keep it working:** unit test of the tool schema or of the confirmation (yes wipes, no keeps).
- **Open:** drop it or ask the person (Q05); how the person can still start research over (Q05).

### R16 · Running research again after the facets are done costs no new research
- **Priority:** must
- **Source:** implied by the evidence in 00-prd.md "Research ran three full times (6 researchers each)". Today a
  call with all facets done returns early (`internal/services/research/research_facet_service.go:193-196`); this
  must stay true for every retry R14 asks for.
- **What it means:** a retry calls no researcher and runs no web search.
- **What we build:** a second `run_research` with all facets done makes no researcher call.
- **How we keep it working:** unit test with a counting fake researcher.
- **Open:** none.

### R17 · The system prompt forbids re-running a step that already produced results
- **Priority:** must
- **Source:** 00-prd.md "never re-run a step that already produced results"
- **What it means:** the agent is told not to call a phase again that already saved its output, unless the person
  asks. The old advice "for example by calling an earlier phase again" goes.
- **What we build:** the new rule in `system_prompt.md`.
- **How we keep it working:** unit test that the embedded prompt holds the rule and not the old advice.
- **Open:** none.

### R18 · The system prompt says to stop after the same tool fails twice
- **Priority:** must
- **Source:** 00-prd.md "stop and tell the person when the same tool fails twice"
- **What it means:** after a second failure of the same tool, the agent stops calling tools and explains the
  failure to the person.
- **What we build:** the rule in `system_prompt.md`, and Forge's own stop if decided.
- **How we keep it working:** unit test on the prompt text; agent-session test with a scripted model if Forge
  enforces it.
- **Open:** what "twice" counts, and whether Forge enforces it or only the prompt says it (Q06).

### R19 · The research rerun loop cannot come back
- **Priority:** should
- **Source:** implied by the evidence in 00-prd.md (three full research runs, 96 unverified claims, claim ids
  restarting at C1).
- **What it means:** the 2026-12-13 situation, replayed, ends with saved claims, one research run and a clear
  message, not a loop.
- **What we build:** a regression test of an agent session where the judge fails.
- **How we keep it working:** e2e test with the scripted model and scripted judge.
- **Open:** none.

### R20 · Spend limits stay out of this feature
- **Priority:** could
- **Source:** implied by the evidence in 00-prd.md "$13.75 spent against a $2/month budget". The three fixes stop
  the loop that caused the spend; a budget stop is not among them.
- **What it means:** this feature does not add a spend cap, unless the human says so.
- **What we build:** nothing, or a note in the README that the budget overrun is a separate feature.
- **How we keep it working:** none.
- **Open:** in or out of scope (Q09).

## Summary

| id | name | priority | test kind |
|---|---|---|---|
| R01 | Codex is never given a model it cannot serve | must | unit, e2e |
| R02 | The core judge also gets a model it can serve | should | unit |
| R03 | Other helper-model calls are unchanged | must | unit |
| R04 | A judge failure marks one claim, not the whole run | must | unit |
| R05 | Each checked claim is saved at once | must | unit |
| R06 | A retry checks only what is still unchecked | must | unit |
| R07 | Cancelling still stops the check | must | unit |
| R08 | Network failures follow a decided rule | should | unit |
| R09 | Research goes on to the gap analysis after a partial quote check | must | unit, e2e |
| R10 | What happens when no claim could be verified | should | unit |
| R11 | The quote check reports how many claims the judge could not check | should | unit |
| R12 | `forge research` and `forge new` get the same fail-soft check | should | command |
| R13 | `run_research` says which steps finished and which failed | must | unit |
| R14 | `run_research` tells the agent to retry without `from_scratch` | must | unit |
| R15 | The agent cannot wipe research to recover from a failure | must | unit |
| R16 | Running research again after the facets are done costs no new research | must | unit |
| R17 | The system prompt forbids re-running a step that already produced results | must | unit |
| R18 | The system prompt says to stop after the same tool fails twice | must | unit, e2e |
| R19 | The research rerun loop cannot come back | should | e2e |
| R20 | Spend limits stay out of this feature | could | none |
