# Slice 29 implementation notes — template first, open questions, shared research cache

- Step 1 template match: `internal/services/research/template_match_service.go` scores embedded templates,
  built-in recipes (front matter now carries `trigger`/`source`/`output`/`processing`/`framework` tags) and the
  project's own earlier workflows (`spec.yaml` and `design/previous/*.yaml`, `EarlierWorkflowRepository`) in Go
  without a model. Each match carries score, matched tags, diff and, when strong, a `BaseDesign` spec and known
  node-setting and template limit/best-practice/failure-mode facts. `ResearchRepository.SaveTemplateMatch` /
  `FindTemplateMatch` persist `research/template_match.json`; `FactsFromTemplateMatch` marks facts
  `source: template`, `quote_checked`, with a checked time and a `forge://template/<id>` source. The same request in
  all six frameworks finds the same template and only the framework question differs; the questions are answered
  from the framework page in Go so a complete template makes zero model and web calls. `design` loads a strong
  template match as its skeleton (S05-001) and asks the model only to fill the variant, with the template title and
  skeleton in the prompt. Templates' tags.yaml also carries reviewed `best_practice` and `failure_modes` lines.
- Step 2 open questions: `open_questions_service.go` builds `{id, framework, text, decides, answered_by}` questions,
  Go-first for unfilled required block settings and one typical framework question per framework (n8n node setting,
  CrewAI result shape/tokens, LangGraph pause/continue, Agent SDK tool limits, Python/TypeScript connector); one
  small no-tools model call (`research_questions.schema.json`) may add at most two. Questions without `decides`,
  for another framework, duplicates, over five, and legal questions unless `regulated_domain` is set or recipients
  include non-owner people are dropped. Every preset non-web `answered_by` is checked against actual local sources
  (including a fresh framework page and the shared cache); a stale page, a block with no local answer or a `.settings.`
  question with no real default is reclassified `web` and starts the researcher, and missing required template
  settings are marked `must_have`. The question-list call uses the configured helper/small model and shares one
  120-second research budget with the focused questions. `RunResearch` and `RunQuestions` run the framework
  validator (`research start` before questions and `research end` before every durable answer, unanswered, shared
  cache, template-match and claim write); only `web` questions can start the researcher, and blocks/framework
  page/cache are tried first. `answerFromBlocks` answers `.settings.` decisions only from a real schema default stored in `Defaults`
  (the current catalogue has none, so missing required settings go to web/researcher/user), never from
  `ExampleSettings` or generic `Says` text. CrewAI and LangGraph framework questions use `framework:` decisions so
  production catalogue blocks cannot answer them, and a stale framework page with production blocks still starts the
  researcher.
- Step 3 focused researcher: existing `researcher` profile and focused prompt remain, one question at a time with
  `DefaultFocusedResearchTimeout = 120s`; found answers are saved immediately, the rest become `unknown` at a limit,
  a must-have unknown becomes a question event, and a progress pulse every ≤10s keeps event times distinct and no
  silence over 15s during model waits. Quote-only facts stay `quote_checked` and never satisfy a must/load-bearing
  claim (`DecideClaimStatus` keeps them unverified for load-bearing). Output notices name the matched template and
  framework, list open questions with status (for example `answered (official page)`), and end with research seconds
  and web actions.
- Step 6 shared cache: `SharedResearchCacheRepository` writes
  `cache/research/<target>-<version>/<question-hash>.json` under the `FORGE_HOME` / `~/.forge` store (wired from
  `config.LoadMemoryConfig().GlobalForgeDirectory`) with source, quote, date, framework and version only. Answers
  are reused up to 30 calendar days for the same framework and version only. Only public platform questions
  (`framework:` or `block:` decisions) are cached or looked up; the key is the normalized question text, and a
  question that holds any email, URL or non-empty project value from the intent is rejected rather than redacted, so
  project-specific questions can never collide across projects. Project values include goal, owner timezone,
  regulated domain, recipe id, constraints, criteria text/evidence/rubric/id, identifying input/output names and
  values, nested settings values, identifying assumption values, identifying failure-policy notify/on, irreversible
  actions and target hosting. Generic checklist slots, fixed `source`/`destination` labels, generic config words
  (`email`, `digest`, framework names) and one/two-character values are omitted so public platform questions keep
  their 30-day reuse while identifying project text, emails and URLs are still rejected. The same rejection applies
  to the answer and quote (plus any email/URL in their text) and to the source URL. A fresh cache answer is used
  before any web/model call, and a public model answer from `read_page` is cached after research. Cache write
  failures are wrapped, logged as a warning and never abort research, while an end-framework-check failure still
  blocks the cache write. The string-only cache entry points fail closed; only `*ForQuestion` with a public
  `framework:`/`block:` decision can cache or look up. Question classification consults the shared cache too.
- Fix round 1: template `MatchTemplate` returns nil below the strong threshold and logs every returned failure;
  shared cache privacy gates reject project-specific collisions, source names, rubric/notify values, emails and
  URLs in question/answer/quote; preset `answered_by` is validated against real sources and stale pages; end
  framework checks run before every durable write; the question-list model uses the helper model inside the shared
  budget. Tests were added in `tests/internal/services/research/slice29_fix_round_test.go` for all of these plus
  non-owner recipient legal gating, and `slice28` block-answer fixtures use block-level decisions because
  `.settings.` answers now require a real default.
- Fix round 2: production `LookupBlocksFromCatalogue` reads only real schema defaults (never ExampleSettings);
  CrewAI/LangGraph questions use `framework:` decisions; shared cache write failures warn and continue with a typed
  wrapping error; string cache APIs fail closed; generic slot/source/config values no longer block public reuse;
  shared-cache classification is used in question classification. Tests were added to `slice29_fix_round_test.go`
  for production-catalogue defaults, stale pages with full catalogue blocks, cache-write failure, end-guard cache
  blocking, generic-value public reuse and shared-cache model-preset classification.
- Tests: `tests/internal/services/research/slice29_template_first_cache_test.go` covers T1–T5 (matching sources/score/
  diff, six frameworks, template facts quote_checked, zero web/model calls, open-question JSON/Go build/model limit/
  drop/dedupe/legal gating/framework validator before-after, non-web question no researcher, 120s limit/unknown/
  progress events/quote-only never must, shared cache path/key/30 days/framework-version isolation/public facts/
  URL-email redaction/cache before web, output status/time/web actions) and
  `tests/internal/services/design/slice29_template_design_test.go` covers S05-001 one design from the template.
  `tests/internal/services/intake/recipe_service_test.go` expected key order updated for the new recipe tags.
- S04-068 / S04-070 (demo research ≤12 web calls, ≥80% facts, <3 min): **NOT_RUN** — this slice made no live model,
  bench or internet call and spent no budget. Offline tests prove the template path makes zero model/web calls and
  existing slice 28 tests prove the 12-action cap and stop-at-limit behaviour. Owner action: run the demo news-email
  request with a real OpenRouter key and judge, record web calls, facts used in the design and wall time, and mark
  the rows DONE/NOT_RUN with those numbers.
- Checks run: targeted Go tests for `research`, `design`, `pipeline`, `agent`, `config`, `researchrepositories`,
  `intakerepositories`, template build tests and `-vet=off` intake tests (introspection: pre-existing vet format
  mismatch in `slice27_fix_round_test.go`; unrelated to this slice). Not run (as instructed for this slice):
  `make verify`, `golangci-lint`, full e2e suite, live bench/network calls; sidecars/runtimes untouched.
