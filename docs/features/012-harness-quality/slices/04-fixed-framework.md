# Slice 4: the framework is a real, fixed field

Ledger: S01-003, 004 (config and intent half), 021, 022, 027 to 046, 120, 121, 126 to 131, 134, 136, 143 to 145.
Spec: S01 Part A "How the check works", "What you will see"; Part B "Step 1", "Errors", "Tests". Independent of slices 1 to 3.

## Facts (`I/` = internal/)
- Names: `FrameworkOptions()` `I/models/intakemodels/intent_contract.go:56`, slot `:42`. Helpers: `I/services/intake/framework_choice.go:10-53`
  (`FrameworkOf` `:36` gives typescript for anything missing and does not validate).
- Login: `I/services/shared/login_service.go:52-147` (`frameworkOrDefault` `:141`, used `:70,:130,:137`; `SavedFramework` `:126`),
  `I/cli/sharedcommands/login_command.go:29-71`, request `I/requests/login_request.go:49`. Chat `/login`:
  `I/cli/agentcommands/session_keys.go:251-340`.
- Config: `I/services/shared/config_service.go`: `SetPreferences` `:68`, `RememberAnswer` `:92`, `ForgetAnswers` `:108`,
  `FindAnswerForSlot` `:126` (answers beat `framework`). Model `I/models/sharedmodels/project_config.go:10`; `credentials.go:18` has a copy.
- Intake: `applyConfigAnswers` `config_answers.go:15`; start_project text and schema `I/services/agent/agent_tools.go:62,84,129`; guard
  `intake_service_guards.go:292`; mirrors `saved_answer_service.go:101,127`; prompt `I/assets/agent/system_prompt.md:51-55`.
- Hash: `intent_service.go:128-140` hashes sorted JSON, so an empty `omitempty` field keeps old hashes. Signing:
  `intake_service.go:1181-1262`. Spec hash: `design/spec_service.go:158`.
- Models: IntentContract `intent_contract.go:61`, WorkflowSpec `designmodels/workflow_spec.go:54`, BuildResult
  `buildmodels/build_result.go:24`, SimulationRun `verifymodels/simulation.go:176`, SimulationResult and VerifyReport
  `verify_report.go:82,33`, Deployment `deploymodels/deployment.go:22` (has `Framework`), research
  `researchmodels/reference_workflow.go:7` and the gap list.
- Stage starts: research `pipeline_service.go:396`, `gap_service.go:772`; design `design_service.go:161`; build `build_service.go:89`; verify
  `verify_service.go:180`; simulate `simulation_service.go:92`; deploy `deploy_service.go:250`, run `:378`.

## Behaviour
1. `sharedmodels.ProductTarget{Framework, Version, Hosting}` (spec text), field `Target *ProductTarget` with `omitempty` on every model
   above; the stages copy it from the signed intent. Deployment keeps `Framework`. Version: blank until slice 6 pins it. Hosting:
   `n8n_self_hosted` for n8n, else `this_computer`; S03 asks later.
2. One source: top-level `framework` in `.forge/config.json`. Copies in `preferences`, `answers`, `credentials.json` are read only once to
   fill a blank `framework` of an old file (order: preferences, answers, credentials), then never again, and never written.
3. First login and first `/login` ask, after the line "This is fixed for this project after you press Enter." Later ones do not ask,
   keep the value and print the three-line message of Part A; key and model can change. Three piped lines with another framework:
   same, exit 0. `SetPreferences`, `RememberAnswer`, and start_project with slot `framework` in forget or change answers: typed error
   `framework_is_fixed`, exit 2, same message. Update help, tool text and system prompt.
4. Go copies the config value into `target` before signing. No model-written field may set it. Text in a request that names
   another framework changes nothing and asks nothing. "Framework: crewai (from your login)" is shown in the chat header, in
   the sign screen and at each stage start.
5. `FrameworkOf` returns `(string, error)`: target first; unknown or missing is an error; only an intent without `target` may mean the
   slot value or TypeScript, with a visible notice. `frameworkOrDefault` refuses an unknown name and lists the six.
6. Manual change of `config.json`: before every stage Go compares config with the signed target. Unknown name: stop, list names.
   Known and different: ask the exact question of the spec. Yes: write target, sign again, research answers about the old
   framework are not used, design and build start again, the old product folder stays. No, or headless: stop, change nothing,
   exit 6 (`framework_mismatch`; slice 5 adds the other evidence to the same error).

## Tests (red first)
| Row | Test |
|---|---|
| T1 | Old intent, spec and other files without `target`: same hash, still valid signature. Edited `target` in a signed intent: signature check fails first |
| T2 | Login: first asks; second with Enter keeps; three lines with another framework keep it, save key and model, print message, exit 0. Same for `/login` |
| T3 | SetPreferences, RememberAnswer, start_project forget and change: `framework_is_fixed`, exit 2, names the file. Same value again is fine |
| T4 | Old config: copies fill a blank once; `framework` wins over different copies; nothing writes copies any more |
| T5 | "Build it in n8n" with login python: no question, target python, the line says "from your login" |
| T6 | Manual change: unknown name; yes; no; headless. After yes: old signature refused, design and build not current, folder kept |
| T7 | `FrameworkOf` and login refuse unknown names; old intent without target means TypeScript with a notice |
| T8 | e2e: login twice with the real binary; help text without "or with start_project" |

Existing tests that pin the old rule may change only where the spec reverses it. List each one in the report.

## Out of scope
Validator over product files and `framework_check` events (slice 5). Versions and Python search (slice 6).
