# Slice 24: short, smart intake

Ledger: S03-001 to S03-070 and S03-079 (all slice 24 rows).
Spec: S03 both parts, steps 1 to 5 + prompt for small models + tests/done. Depends on slices 4 (fixed framework), 6 (Python search/versions), 12 (design prompt), 16 (blocks/recipe/template list), 17 (framework runtime needs), 18/23 (fit info). Suggested answer: assume Gmail when only a Gmail address is given, shown as assumption.

## Facts
- Intake flow: `internal/services/intake/intake_service.go:111` RunIntake (prepare `:163`, saved answers `:176`, interview+defaults `:332`, `fillStructuredFields` `:939`, regulated `:1004`, criteria `:1050`, save `:1151`, finish `:1168`, SignIntent `:1185`); limits `:31-42` (3 rounds, 16 questions, 3 attempts, 8 criteria, 300 runes); interview loop `:428-520`, ask/accept `:532-608`, events `:619-648`, interviewer propose/prefill/reword `:650-804`, helper `RunHelperModel` `:833`, criteria draft `:1055-1147`.
- Guards `intake_service_guards.go:50` (fixed framework `:66`, never-prefilled `:42`, budget/timezone `:207-243`, prefill evidence `:247`, model text `:266`, criterion `:273`, signing problems `:292`, signing policy `:324`, credential `:339`, saved-answer goal `:346`, change-answers `:367`).
- Models/requests/schema: `internal/models/intakemodels/intent_contract.go:61` IntentContract (no Outputs/processing/origin/evidence; SuccessCriterion `:103`); `internal/models/intakemodels/recipe.go:31`; `internal/requests/intake_request.go:22,40,81`; schemas `intent.schema.json:8`, `intake_questions.schema.json:5`; interviewer prompt `internal/assets/profiles/interviewer.md:7` + `interviewer.yaml:4`; slots `internal/assets/intent_slots.yaml:4-15,17` (vague terms).
- Question engine: `internal/services/intake/slot_engine.go:269` NextQuestions order `:306`, budget const `:22` RoundOneQuestionBudget=9 (`intake_service.go:33` maxIntakeQuestions=16), OpenSlots `:52-157`, ApplyAnswer `:160`, AssumeDefaults `:195`; catalog validation `slot_engine_guards.go:124`; config/saved answers `config_answers.go:21,25,87`, `intake_service.go:254-318`.
- Agent/pipeline: `internal/services/agent/agent_tools.go:64,86,166-181` start_project, `ask_user` `:620-700`; pipeline intake `internal/services/pipeline/pipeline_service.go:350-390`; no `/difficulty` yet (slice 11).
- Events: `internal/adapters/eventadapters/events.go:18-95`, waiting prompter `prompteradapters/waiting_event_prompter.go:19-53`, best effort `eventadapters/best_effort_event.go:32,84`.
- Tests: `tests/internal/services/intake/{intake_service_interview_test.go:70-88,230-245,slot_engine_questions_test.go:77,slot_engine_catalog_test.go:127-143,intake_service_test.go,intake_service_criteria_test.go,intake_service_saved_answers_test.go,config_answers_test.go}`; e2e `wave_04_e2e_test.go:168-278`; bench tasks v1 (`benchmodels/bench_task.go:51-53`, job-alert-digest task/persona) — slice 9 may add must_ask/answers fields; coordinate.

## Behaviour
1. Step 1: extend intent_slots.yaml slots with `ask` (`always|when_unclear|never`), `derive` named Go function, `specific` check name; add `hosting` and `install_packages` and `processing` slots; set asks per table (autonomy always; framework never from config; schedule/inputs-source/hosting/install/processing/accounts/outputs/constraints when_unclear; irreversible_actions/owner_timezone/budget/failure_notify never). `ask: never` shows as assumption; remove confirmation round (replace with assumption list). Question budget 5; must-have slot still open after 5 asked anyway with warning. Specific values read from request need confirmation? Remove unconfirmedPrefills per spec; request is source of truth.
2. Step 2 specificity guards in intake_service_guards.go: `source` (URL/feed/search phrase/named system + what to read; fails generic "news feed", "the internet", "my data"), `recipient` (email/channel/resolvable "me"), `schedule` (parses with internal/cron). On failure ask one follow-up with 2-4 options; model may write options, Go checks count/length/URL form; feed addresses from recipe/template list or marked "not checked yet"; second vague answer saves slot unresolved; signing refused while must-have source unresolved.
3. Step 3 contradiction guards (pure, return question or nothing): window much longer than interval (e.g. 365d hourly -> catch-up or updates?); autonomy vs wording (L1 + automatically no approval); recipient outside "only me"; approval every run when only recipient (say 168 approvals/week and two emails per digest; offer direct send for n8n only if user agrees; keep stricter unless changed). Framework fit before research: non-n8n needing webhook/always-on machine; CrewAI/AgentSDK no AI step; CrewAI/LangGraph no fitting Python; n8n no n8n installed. Keep list readable.
4. Step 4 assumption screen: one question of existing type `looks right` or `change <name>`; record Assumptions with `assumed: true`; list research gaps with effect, allow refuse one by number. Interactive required; final report repeats assumptions. Prompt split criteria drafting into two short calls (list asked-for with exact quotes; write one check each) with one good/bad example each.
5. Step 5 criteria origin/evidence: SuccessCriterion gains `Origin` (`user|forge`) and `Evidence` (exact words from request/answer). Model returns evidence; Go verifies text occurs (case/spaces ignored) else origin forge. Number in criterion must occur in evidence or derive from schedule (catches "at most 2 actions"). Forge criteria shown separately, dropped unless accepted; --answers kept as notes never block. Old intent.yaml without fields loads with same hash; signed target.framework always equals login choice; request naming another framework gets no extra question; saved answers/config prevent repeats.
6. News source/recipes: "news feed" etc; news source asked; year vs hourly; invented rule removed; approval count; nothing-new rule. Update interviewer prompt/schema/bench must_ask fields where applicable.

## Tests (red first)
| Row | Test |
|---|---|
| T1 | Demo golden: <=5 questions; source/window/autonomy asked; timezone/irreversible not; slot ask/derive/specific table; budget 5 + must-have sixth with warning; no confirmation round |
| T2 | "news feed." one follow-up; second vague blocks signing; recipient/schedule specificity; options 2-4/length/URL form; feed options from list/not checked |
| T3 | Four contradiction guards + framework fit checks (six frameworks); stricter choice kept; n8n direct only on yes |
| T4 | Assumption screen one question freshens/records assumed true; gap refusal by number; final report repeats; prompt split good/bad examples |
| T5 | Criteria origin/evidence exact occurrences; number rule; forge separate/dropped unless accepted; --answers notes; old intent loads same hash; target.framework login; answers file/config no repeat; bench must_ask/golden 10 requests <=5 avg where measurable (NOT_RUN action if bench not run) |

## Out of scope
S08/S09/S10 remaining slices, design/block content, direct builds (17-23), live bench money beyond approved limit.

## Review fixes
- `--answers` file values apply to every slot before derive/default assumptions; an unknown framework is refused.
- Criterion evidence counts only the goal and user answers (`assumed: false`), never Forge's derived defaults.
- Criteria rewrite calls carry `evidence` and `origin`; a rewrite that turns a user criterion into Forge's is dropped.
- Follow-up defaults are concrete passing values; placeholders and bare source keywords are rejected.
- The assumption screen hides `framework` and refuses `change framework`.
- Number derivation uses the injected clock and needs an explicit period or schedule context.
- E2E scripted interviewers (`wave_04`, fake Agent SDK) answer `list_criteria_quotes` and return evidence; criteria stay `origin: user`.
- Bench scoring reads `must_ask` / `must_not_ask` from question events into `must_ask_missed` / `must_not_ask_asked`.
- A valid source follow-up (typed URL or default option) counts for the slot and signs; `only_me` rewrites the output recipient to `me`.
- A follow-up default answer stores the chosen option text as a user answer, not the slot's own default.
- Invalid ask-never values in `--answers` (budget, time zone) fail with `intake_answer_rejected`.
- Valid schedule answers are converted (12-hour am/pm included) and stored in canonical cron shorthand.
- Generic filler words (`news feed please`, `search the internet please`) are rejected as sources while concrete URLs, named systems, feeds and search phrases pass.
- Note: `TestHelperCallCost*` e2e fails on pre-slice24 batch4 commit `67645b10` too (fake SDK lacks `complexity_facts` answer); unrelated to slice 24.
