# S04 · Look for a working example first, then research only what is missing

> Status: draft · Depends on: S01 (target) · Works best with: S02 (template library), S03 (clear source)
> Covers: TypeScript, Python, n8n, CrewAI, LangGraph and Agent SDK
> Part A is the product description. Part B is how to build it.

## Part A: In simple words

### The problem

Forge started six researchers at once, for every request. They collected 86 facts, but only 34 were used. Many had
nothing to do with your request, such as average email open rates.

One researcher found an almost perfect ready example of your workflow. Forge threw it away because of a wrong quote.

Then Forge was silent for 12 minutes while it checked facts one by one.

### The fix

**Start from a working example. Research only what is still unknown.**

### How it works

1. Forge looks in its own templates for something similar.
2. It compares the template with your request and lists what is missing.
3. Each missing point becomes one question. At most 5.
4. A question that does not help a decision is removed.
5. One researcher answers the questions. S10 explains how it searches with few steps.
6. Forge checks the answers quickly and shows progress.

Templates are made of building blocks (S02). **The same template works in all six frameworks.**

### Example

```
Found a matching template: "news digest by email". I will adapt it for LangGraph.
Still open: 2 questions
  1. Does the chosen feed have dates?                    answered
  2. How does LangGraph continue after an approval?      answered (official page)
Research finished in 50 seconds. 3 web actions.
```

The numbers in this example are a goal, not a measurement.

### Before and after

| | Your run | Goal |
|---|---|---|
| Researchers | 6, always | 0 or 1 |
| Web actions | 85 | at most 12 |
| Facts used | 34 of 86 | at least 80% |
| Checking facts | 12 minutes, silent | under 1 minute, with progress |
| Start | Empty page | Nearest working template |

### What does not change

- Say "do deep research" and Forge uses the six topics again.
- Forge does not copy templates from other websites. It brings its own.

---

## Part B: How to implement it

### What the code does now

| Fact | Where |
|---|---|
| Six topics always run, all at once | `internal/services/research/research_facet_service.go`, `researchFacetWorkerLimit = 6` at line 28 |
| Up to 20 facts per topic | `maxClaimsPerFacet = 20`, line 29 |
| Events are held back until every topic ends | `forwardFacetEvents`, line 737 |
| The framework is not used anywhere in research | no match for "framework" in `internal/services/research/` |
| Facts are checked one by one, one judge call per source | `VerifyClaims` → `checkClaim` → `checkSource` → `askJudge` in `quote_verifier_service.go` |
| The judge throws its events away | `discardEventSink` in `internal/adapters/judgeadapters/core_judge_adapter.go:96` |
| Quote parts joined by "..." must appear in page order | `FindQuote` in `quote_verifier_service_matching.go` |

**The 12-minute gap, explained.** We replayed the saved facts of the demo run through Forge's own quote matcher. 107
sources reached the judge step. They ran in sequence, and the gap was 719 seconds: about 6.7 seconds per call. Each call
starts a separate Codex process, because Codex is the default judge and is installed on this machine. This fits the gap
very well, but the calls themselves were never logged, so it stays a strong inference rather than a recorded fact. The
report's guess of a hidden timeout is unlikely.

**Two more corrections.** The report says to split quotes at "...". Forge already does; the fault is the page-order
rule and strict handling of short parts. With order ignored, our replay recovers 7 of the 16 rejected facts (the report
estimates 9). The template fact was not among them: both of its quotes really do not match the saved page, so better
matching alone would not have saved it. A template search step is needed.

Also, 36 facts had a correct quote and were still refused by the judge. Typical cause: the fact mixes what the page says
with advice for this project ("…so for an AI roundup, experts would not send hourly"). The page supports only the first
half.

### Step 1: Match a template before any web call

Add `template_match_service.go` in `internal/services/research`. Input: the signed intent and the target. Output:
matches with a score and the parts that differ.

- Sources, in order: the templates of S02 and the built-in recipes (`internal/assets/recipes/`), then the project's own
  earlier workflows. A template is made of blocks, so it fits every framework whose blocks are ready.
- Score in Go, without a model: same trigger type, same source type, same output connector, same processing, shared
  keywords. Store these tags in each recipe file.
- A strong match makes the template the base design for S05. Its known facts (node settings, limits) are added as facts
  with `source: template`, already checked when the template was released.

### Step 2: List the open questions

Run the framework validator (S01) before this step and again before saving. Every question carries the framework, and
a question about another framework is dropped.

```json
{"questions": [{
  "id": "Q1",
  "framework": "langgraph",
  "text": "How does a LangGraph graph continue after a person approves?",
  "decides": "block:approval.ask.resume",
  "answered_by": "block | framework_page | cache | web"
}]}
```

- Go builds most of them: each required setting the template or catalogue does not fill is one question.
- One small model call may add up to 2. At most 5 in total.
- **A question without a `decides` value is dropped.** This is what removes click rates and fines.
- Answer from the blocks, the framework page (S01) and the cache first. Only `web` questions start a researcher.
- Typical open questions: n8n, a node setting; CrewAI, how a result shape is requested; LangGraph, how to pause and
  continue; Agent SDK, how to limit an agent's tools; Python and TypeScript, how the service's connector works.
- Legal research runs only when `regulated_domain` is set or recipients include people other than the owner.

### Step 3: One researcher

Add a `researcher_focused` path that uses the existing researcher profile and a new prompt. It gets one question at a
time, with the framework and the decision it helps. **Which tools it may use, in which order and how often, is defined
in S10.** The total time limit is 120 seconds.

When a limit is hit, keep what was found and mark the rest `unknown`. Design receives that list. It must not guess: an
unknown must-have becomes a question to the user.

### Step 4: Check quotes fast

With `read_page` of S10, Go copies the quote itself, so most of this checking is not needed. The points below are for
deep research and for pages read in the old way.

1. Change the output: `fact` (close to the page's words) and `meaning` (advice for this project) become two fields.
   Only `fact` is checked. This removes most judge refusals.
2. In `FindQuote`, allow quote parts in any order. Every part must still be on the same page, and parts under 4 words
   must match exactly. Keep the score so weak matches are visible.
3. Use the judge only for `must` facts and for numbers. A found quote is enough for the rest; mark them
   `quote_checked` so the weaker proof stays visible.
4. Send up to 10 facts in one judge call, and run at most 3 calls at a time with the existing `shared.RunBounded`.
   A batch answer with missing or extra ids is refused and retried one by one.
5. Save after each batch, as today, so a stop loses nothing.
6. Set a 3-minute limit for the whole step. Unchecked facts stay `unverified` and the user is told how many.

Update `DecideClaimStatus` and its tests. Facts from unverified sources must never pass as verified.

### Step 5: Show progress as it happens

Emit events directly from each worker through a small serialising sink (one goroutine writes), instead of the buffer.
Add `research_progress` and `judge_call` events. The event format is defined in S08.

### Step 6: Cache what stays true

Save answers in `~/.forge/cache/research/<target>-<version>/<question-hash>.json` with source, quote and date. Reuse
them for 30 days and for the same framework and version only. Store only public platform facts. Never store the goal, the
recipient or other project data in the shared cache: the cache key is the question text after project values are
removed, and a question that still contains an address or URL from the intent is not cached.

### Tests

- A matching template with no open question makes zero web calls.
- A question with no `decides` is dropped.
- The same request in all six frameworks finds the same template. Only the framework questions differ.
- A saved answer for CrewAI is never used for LangGraph, or for another version.
- Quote parts out of order match; a missing part still fails.
- A hanging judge ends at the step limit, and checked facts are saved.
- Events carry different times while research runs.
- An email address in the intent never reaches the shared cache.

### Done when

- [ ] The demo request uses at most 12 web calls and at least 80% of its facts.
- [ ] No silent period is longer than 15 seconds.
- [ ] Research plus checking takes under 3 minutes.

### Order, risk and decisions

Ship steps 4 and 5 first. They are small and fix the 12-minute wait for everyone. Then 1, 2, 3 and 6.

- **Risk:** narrow research misses a danger. The best-practice and failure topics move into the templates, where they
  are written once and reviewed.
- **Open question for you:** should facts found by quote only be allowed to support a "must" rule? Suggested answer: no.
