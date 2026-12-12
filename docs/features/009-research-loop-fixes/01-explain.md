# Explain · Stop the research rerun loop

## In one sentence

When the quote check of research fails, Forge must keep what it already found, say honestly what failed, and
never throw the research away and pay for it again.

## Who it is for and why they care

- **The person using `forge`** (the agent chat). On 2026-12-13 one project ran its research three full times
  (6 researchers each, 118 web searches and 201 page fetches). It cost $13.75 against a $2 a month budget, and
  in the end not one of the 96 claims (cited facts) was checked. The person asked the agent to move on to the
  build; the agent kept calling research again. They lose money, time and trust.
- **The forge agent** (the model that calls the pipeline tools). Today a tool tells it "error" without saying
  what part already worked, and the system prompt invites it to "call an earlier phase again". So it repeats
  the most expensive step.
- **People who run `forge research` or `forge new` without the agent.** They hit the same quote-check abort,
  because the quote check is shared.

## What changes for the user

| Before | After |
|---|---|
| The quote check asks the judge (the grading model) using the person's login model, for example `deepseek/deepseek-v4.1-flash`. When the judge is codex, codex cannot use that model, so every judge call fails. | The judge is never handed a model it cannot use, so the quote check works with codex installed. |
| Three judge failures in a row stop the whole quote check. Nothing is saved, so every claim stays `unverified`. | A judge failure only marks that one claim as not checked. The check goes on with the next claim, and each checked claim is saved at once. |
| A failed quote check stops research before the gap analysis (the comparison with a good-practice workflow). | Research still goes on to the gap analysis after a partly failed quote check. |
| `run_research` returns a bare error. The agent cannot tell that the facets (the research topics) are already done. | The result says which steps are done and which failed, and tells the agent to retry without `from_scratch`. |
| The agent may pass `from_scratch` (forget all research and start again) to recover from any failure. Each time the claims restart at `C1` and the paid research is lost. | The agent cannot wipe the research on its own to recover from a failure. |
| The system prompt says to fix a failure "for example by calling an earlier phase again". | The system prompt says: never re-run a step that already produced results; when the same tool fails twice, stop and tell the person. |

## What already exists

- The quote check saves all claims once, at the end of the run — `internal/services/research/quote_verifier_service.go:150-191`
  (the save is at `:187`).
- Three judge failures in a row stop the run with "the judge failed 3 times in a row" (exit 9) —
  `internal/services/research/quote_verifier_service.go:36,44,389-395`; the error type —
  `internal/apperrors/researcherrors/quote_verifier_errors.go:81-89`.
- Five network failures with no successful fetch also stop the run — `internal/services/research/quote_verifier_service.go:37,45,371-374`.
- A per-source outcome `judge_error` already exists — `internal/services/research/quote_verifier_service.go:32`.
  A claim with no supported source already gets status `unverified` — `internal/services/research/claim_corroboration.go:76-83`.
  The claim statuses are `unverified`, `verified`, `single_source`, `rejected` — `internal/models/researchmodels/claim.go:36-39`.
- The judge is asked with the helper model — `internal/services/research/quote_verifier_service.go:414`. The quote
  check is built with `HelperModel: helperModelName(...)` — `internal/app/app.go:763-765`.
- The helper model is `FORGE_HELPER_MODEL`, else the model `forge login` saved, else `claude-haiku-5-5` —
  `internal/app/app.go:705-716`, `internal/config/core_config.go:21-24`.
- The judge is codex when codex is installed, else the built-in (core) judge on `FORGE_JUDGE_FALLBACK_MODEL`
  (default `claude-sonnet-5-5`) — `internal/adapters/judge_adapter_factory.go:39-71`, `internal/config/judge_config.go:20-23`.
  A codex that is installed but fails is not replaced by the core judge — `internal/adapters/judge_adapter_factory.go:74-88`.
- Codex is started with `--model <the requested model>` when one is given, and with its own default otherwise —
  `internal/adapters/judgeadapters/codex_judge_adapter.go:175-184`.
- The core judge uses the requested model, or its profile model when none is given —
  `internal/adapters/judgeadapters/core_judge_adapter.go:62-66`.
- The agent tool `run_research`: start the phase, wipe the research when `from_scratch`, run the facets, check the
  unchecked claims, run the gap analysis — `internal/services/agent/agent_tools.go:161-191`. Its argument
  `from_scratch` is described as "forget earlier research and start again" — `internal/services/agent/agent_tools.go:65`.
- Only claims with no status or `unverified` are sent to the quote check, so a retry re-checks just those —
  `internal/services/agent/agent_tools.go:193-210`.
- Running the facets again when all are done costs nothing: it returns the saved claims without calling the
  researcher — `internal/services/research/research_facet_service.go:193-196`.
- Wiping research deletes the facet progress and empties `claims.jsonl` — `internal/services/research/research_facet_service.go:274-287`.
- A failed tool reaches the agent only as `"error: " + the error text` — `internal/services/agent/agent_toolbox.go:152-155`.
- The system prompt's failure advice ("decide whether you can fix it (for example by calling an earlier phase
  again)") — `internal/assets/agent/system_prompt.md:32-33`.
- The gap analysis uses only verified, fresh claims, and blocks research when there are none —
  `internal/services/research/gap_service.go:173-185,330`, `internal/services/research/gap_service_guards.go:15`.
- The pipeline (`forge research`, `forge new`, `forge resume`, `forge exec`) runs the same research steps; only
  `forge research` wipes on purpose — `internal/services/pipeline/pipeline_service.go:443-472`.

## What is left to build

- A judge model choice that never hands codex a model it cannot serve.
- A quote check that survives judge failures: a failed claim stays not checked, the run goes on, and each checked
  claim is saved as soon as it is checked.
- Research that goes on to the gap analysis after a partly failed quote check.
- A `run_research` result that says which steps finished and which failed, and what to do next (retry without
  `from_scratch`).
- A rule that the agent cannot use `from_scratch` to recover from a failure.
- System prompt text: never re-run a step that already produced results; stop and tell the person when the same
  tool fails twice.
- Tests for each of these, including a replay of the 2026-12-13 loop.

## Words that need a precise meaning

- **Judge model**: the model id the judge is asked to use. Today it is the helper model. Which setting owns it, and
  what "codex default" means.
- **Judge error**: a judge call that failed or gave a malformed verdict. Is it a claim status, or only a source
  outcome with the claim left `unverified`?
- **Fail-soft**: the quote check carries on after a failure instead of stopping. Does it ever still stop (for
  example when the judge fails for every claim, or the network is down)?
- **Saved progress per claim**: when exactly a checked claim reaches `claims.jsonl`.
- **Honest result**: what `run_research` reports when part of it failed: which steps, in what words.
- **From scratch**: wipe all facet progress and claims, then research again. Who may ask for it.
- **Same tool fails twice**: twice in a row, or twice in one session; and with the same arguments or any.
- **Re-run a step that already produced results**: which steps count (facets done, claims saved, gaps saved).
