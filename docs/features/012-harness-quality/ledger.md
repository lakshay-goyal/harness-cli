# Ledger: feature 012

The only list of what is left. Only the coordinator changes it. Never delete a row. Status meanings: runbook section 4.
A row that names several behaviours or values is `DONE` only when its evidence covers each of them.
Count: `docs/features/012-harness-quality/ledger_count.sh`

| id | spec and section | requirement in one line | slice | status | evidence |
|---|---|---|---|---|---|
| S01-001 | S01 Part A / fix | Build directly in the picked framework; no TypeScript project built first and converted at the end | 17 | TODO | |
| S01-002 | S01 Part A / fix | Framework is checked at every stage by fixed non-AI code that gives the same answer every time | 5 | TODO | |
| S01-003 | S01 Part A / how the check works | Login choice is chosen once in forge login and always wins, also when the request names another framework | 4 | DONE | tests/e2e/framework_fixed_e2e_test.go TestLoginTwiceKeepsTheFirstFrameworkWithTheRealBinary; tests/internal/services/intake TestRequestNamingAnotherFrameworkIsIgnoredAndTheTargetIsTheLoginFramework |
| S01-004 | S01 Part A / how the check works | Forge copies the framework into intent.yaml, user signs it, and each stage start and end compares it with what is really built | 4 | TODO | |
| S01-005 | S01 Part A / how the check works | Start stage compares the login choice in .forge/config.json with intent.yaml | 5 | TODO | |
| S01-006 | S01 Part A / how the check works | Research stage compares the framework the questions are about with intent.yaml | 5 | TODO | |
| S01-007 | S01 Part A / how the check works | Design stage compares the framework the design is for with intent.yaml | 5 | TODO | |
| S01-008 | S01 Part A / how the check works | Build stage compares the real files in the folder with intent.yaml | 5 | TODO | |
| S01-009 | S01 Part A / how the check works | Test stage compares the program that was really started with intent.yaml | 5 | TODO | |
| S01-010 | S01 Part A / how the check works | Delivery stage compares the files the user receives with intent.yaml | 5 | TODO | |
| S01-011 | S01 Part A / how the check works | Same framework: Forge continues; different: Forge stops and tells the user and never switches by itself | 5 | TODO | |
| S01-012 | S01 Part A / example | Framework check report lists login, intent.yaml, research, design and build folder lines with ok or STOPPED, and says nothing was marked done | 5 | TODO | |
| S01-013 | S01 Part A / each framework | TypeScript is built and tested, unchanged | 17 | TODO | |
| S01-014 | S01 Part A / each framework | Python is built directly and tested | 17 | TODO | |
| S01-015 | S01 Part A / each framework | CrewAI has named agents with clear roles, tested | 20 | TODO | |
| S01-016 | S01 Part A / each framework | LangGraph has a real graph with branches, tested | 21 | TODO | |
| S01-017 | S01 Part A / each framework | n8n gives a complete workflow, imported and tested | 19 | TODO | |
| S01-018 | S01 Part A / each framework | Agent SDK runs agents inside a full workflow, with approval | 22 | TODO | |
| S01-019 | S01 Part A / what you will see | Line "Framework: CrewAI (from your login)" is shown at every stage | 5 | TODO | |
| S01-020 | S01 Part A / what you will see | If the framework cannot do something, the user hears it during design, not at the end | 5 | TODO | |
| S01-021 | S01 Part A / what you will see | forge login prints that the framework choice is fixed, names the file .forge/config.json to edit, and lists the six names | 4 | DONE | tests/internal/cli/sharedcommands TestFirstLoginTellsThatTheFrameworkIsFixedBeforeAskingIt; tests/e2e TestLoginTwiceKeepsTheFirstFrameworkWithTheRealBinary |
| S01-022 | S01 Part A / what you will see | After a manual edit of config.json Forge notices, asks to sign again, then makes a new design and a new build | 4 | TODO | |
| S01-023 | S01 Part A / right Python | Forge no longer takes the normal python3; it finds a version that fits the framework and uses it only inside the project folder | 6 | DONE | tests/internal/services/build/pythonenv/python_finder_test.go TestFindPythonForTakesTheFirstFittingPlaceInOrder; TestPrepareProductEnvironmentAfterAYesCreatesTheEnvironmentAndInstallsPins |
| S01-024 | S01 Part A / right Python | Forge asks before setting up the fitting Python in the project folder, then reports Python and package versions ready | 6 | DONE | tests/internal/services/build/pythonenv/product_environment_test.go TestPrepareProductEnvironmentAfterAYesCreatesTheEnvironmentAndInstallsPins, TestPrepareProductEnvironmentTwiceAsksOnceAndReusesTheEnvironment |
| S01-025 | S01 Part A / right Python | If no fitting Python exists, Forge can download one after the user says yes | 6 | DONE | tests/internal/services/build/pythonenv/product_environment_test.go TestPrepareProductEnvironmentDownloadsPythonWithUvAfterAYes, TestPrepareProductEnvironmentDoesNotDownloadPythonAfterANo |
| S01-026 | S01 Part A / right Python | The Python check runs before research so no money is spent on work that cannot run | 6 | DONE | tests/internal/services/build/product_environment_in_build_test.go TestBuildWithoutAFittingPythonPaysForNothing; validation RunFacets missing Python exits 9 before model call |
| S01-027 | S01 Part A / what does not change | One project has one framework; Agent SDK means the Claude Agent SDK for TypeScript | 4 | DONE | tests/internal TestTopLevelFrameworkWinsOverDifferentCopies, TestAgentSDKTargetIsNamedAgentSDK |
| S01-028 | S01 step 1 / ProductTarget | Add internal/models/sharedmodels/product_target.go with ProductTarget struct fields Framework, Version, Hosting and their yaml/json tags | 4 | DONE | tests/internal/models/sharedmodels/product_target_test.go TestEveryModelThatCarriesTheTargetOmitsItWhenEmpty, TestIntentFileWritesTheTargetOnlyWhenItIsSet |
| S01-029 | S01 step 1 / ProductTarget | Add target to IntentContract, WorkflowSpec, saved research, BuildResult, simulation result, verify report and deployment.json with omitempty so old files keep hash and signature | 4 | DONE | TestEveryModelThatCarriesTheTargetOmitsItWhenEmpty, TestSpecHashKeepsOldHashWithoutTargetAndChangesWithIt, TestAnalyzeGapsCopiesTheSignedTarget, TestBuildCopiesTheSignedTargetIntoItsResult, TestSimulateCopiesTheSignedTarget, TestVerifyCopiesTheSignedTargetIntoTheReport in tests/internal (deployment.json keeps its framework field, D37) |
| S01-030 | S01 step 1 / source of truth | Login choice saved once as framework in .forge/config.json is the source of truth; Go copies it to target in intent.yaml which the user signs; later stages compare with signed value | 4 | DONE | tests/internal/services/shared TestFirstLoginSavesTheFrameworkOnlyInTheConfig; tests/internal/services/intake TestRequestNamingAnotherFrameworkIsIgnoredAndTheTargetIsTheLoginFramework, TestFrameworkToSignIsTheLoginFramework, TestSigningAfterTheConfigChangedAsksOnce; tests/e2e TestAChangedFrameworkStopsTheNextStageWithTheRealBinary, TestResumeWithAnAnswersFileDoesNotSignAnotherFrameworkWithTheRealBinary |
| S01-031 | S01 step 1 / source of truth | A model never writes either the config framework or the intent target | 4 | DONE | tests/internal/services/design TestProposeVariantsSavesTheSignedTargetOverTheArchitectsOne; tests/internal/services/shared TestSetPreferencesRefusesToReplaceTheSavedFramework, TestRememberAndForgetAnswersCannotChangeTheSavedFramework |
| S01-032 | S01 step 1 / FrameworkOf | FrameworkOf returns an error for a missing or unknown value in new projects; only an old intent without target may mean TypeScript and Forge says so | 4 | DONE | tests/internal/services/intake/framework_of_test.go TestFrameworkOfReadsTheTargetFirstAndRefusesUnknownNames, TestFrameworkOfMeansTypeScriptOnlyForAnOldIntentWithoutTarget; TestAnOldContractIsAnnouncedAsTypeScriptAtTheStageStart |
| S01-033 | S01 step 1 / frameworkOrDefault | frameworkOrDefault refuses an unknown name instead of replacing it and lists the allowed names | 4 | DONE | tests/internal/services/shared TestFirstLoginRefusesAnUnknownFramework; tests/internal/services/intake TestFrameworkOfListsTheSixNamesWhenTheTargetIsUnknown |
| S01-034 | S01 step 1 / fixed after first login | First forge login and first /login ask for the framework and say it is fixed for this project after Enter | 4 | DONE | tests/internal/cli/sharedcommands TestFirstLoginTellsThatTheFrameworkIsFixedBeforeAskingIt; tests/internal/cli/agentcommands TestFirstLoginBoxSaysTheFrameworkIsFixedBeforeAskingIt |
| S01-035 | S01 step 1 / fixed after first login | Later forge login and /login do not ask; keep saved framework and print the fixed message; key and model can still change | 4 | DONE | tests/internal/services/shared TestLaterLoginKeepsTheFrameworkAndStillSavesKeyAndModel; tests/internal/cli/agentcommands TestLaterLoginBoxDoesNotAskTheFrameworkAndPrintsTheMessage |
| S01-036 | S01 step 1 / fixed after first login | Three lines piped in with another framework save key and model, keep framework, print the same message, exit 0 | 4 | DONE | tests/internal/cli/sharedcommands TestSecondLoginWithAnotherFrameworkKeepsItSavesModelAndExitsZero; tests/e2e TestLoginTwiceKeepsTheFirstFrameworkWithTheRealBinary |
| S01-037 | S01 step 1 / fixed after first login | SetPreferences and RememberAnswer refuse to replace a saved framework with another one | 4 | DONE | tests/internal/services/shared TestSetPreferencesRefusesToReplaceTheSavedFramework, TestRememberAndForgetAnswersCannotChangeTheSavedFramework |
| S01-038 | S01 step 1 / fixed after first login | start_project with slot framework in forget_answers or change_answers is refused with the same message; update tool text and internal/assets/agent/system_prompt.md | 4 | DONE | tests/internal/services/intake TestStartProjectRefusesToForgetOrChangeTheFixedFramework; tests/internal/services/agent TestStartProjectTextAndSystemPromptSayTheFrameworkIsFixed |
| S01-039 | S01 step 1 / fixed after first login | forge login --help drops the words "or with start_project" | 4 | DONE | tests/e2e TestLoginHelpDoesNotMentionChangingTheFrameworkWithStartProject; tests/internal/cli/sharedcommands TestLoginHelpDoesNotOfferChangingTheFrameworkWithStartProject |
| S01-040 | S01 step 1 / fixed after first login | Request text naming another framework is ignored for the choice, nothing is asked, and the line "Framework: crewai (from your login)" is always visible | 4 | DONE | tests/internal/services/intake TestRequestNamingAnotherFrameworkIsIgnoredAndTheTargetIsTheLoginFramework, TestAStartedStageAnnouncesTheFramework; tests/internal/cli/agentcommands TestANoticeStaysOnScreen |
| S01-041 | S01 step 1 / one place only | For the framework read only the top-level framework key; ignore copies in preferences, answers and credentials.json and stop writing them | 4 | DONE | tests/internal/services/shared TestNothingWritesCopiesOfTheFramework, TestTopLevelFrameworkWinsOverDifferentCopies, TestFirstLoginSavesTheFrameworkOnlyInTheConfig |
| S01-042 | S01 step 1 / one place only | Old files: if framework is blank take the first existing copy and save it once; if both exist and differ, framework wins | 4 | DONE | tests/internal/services/intake TestTheFrameworkFinderAppliesOneRule, TestTheFrameworkMatrixOfConfigContractAndOldCopies, TestRunIntakeFromAnAnswersFileSavesItsFrameworkWhenNoneIsSavedYet; tests/internal/app TestTheLiveLoginFindsAnOldCredentialsCopyWithoutAContract |
| S01-043 | S01 step 1 / after manual change | Unknown name in config.json stops Forge and lists the six names | 4 | DONE | tests/internal/services/intake TestFrameworkChangeServiceStopsOnAnUnknownNameAndListsTheSix; tests/internal/services/shared TestLoginRefusesAnUnknownFrameworkEditedIntoTheConfig |
| S01-044 | S01 step 1 / after manual change | Known but different name asks "You changed the framework from X to Y... Sign again for Y?" | 4 | DONE | tests/internal/services/intake TestFrameworkChangeServiceYesWritesTheNewTargetAndSignsAgain (exact question), TestSigningQuestionNamesTheRealSourceOfTheChosenFramework; tests/internal/app TestTheLiveChatToolsAskThePersonAboutAChangedFramework; tests/e2e TestSigningAfterTheConfigChangedAsksInTheTerminalWithTheRealBinary |
| S01-045 | S01 step 1 / after manual change | After yes Go writes the new target, user signs, design and build restart; old research answers unused; old product folder kept | 4 | DONE | tests/internal/services/intake TestFrameworkChangeServiceYesWritesTheNewTargetAndSignsAgain (new target, signature, design and build stale, old product folder kept); tests/e2e TestResumeStartsResearchAgainAfterAYesWithTheRealBinary (old research not used) |
| S01-046 | S01 step 1 / after manual change | After no, or headless, Forge stops and changes nothing | 4 | DONE | tests/internal/services/intake TestFrameworkChangeServiceNoOrHeadlessStopsAndChangesNothing; tests/e2e TestAChangedFrameworkStopsTheNextStageWithTheRealBinary |
| S01-047 | S01 step 2 / CheckFrameworkMatch | Add pure function CheckFrameworkMatch and FrameworkEvidence in internal/services/intake/framework_match.go using no model, network, clock or file | 5 | TODO | |
| S01-048 | S01 step 2 / rules | Rule 1: the intent framework must be one of the known names | 5 | TODO | |
| S01-049 | S01 step 2 / rules | Rule 2: compare exact lower-case names; python and crewai are different | 5 | TODO | |
| S01-050 | S01 step 2 / rules | Rule 3: empty evidence Framework is a failure, never probably fine | 5 | TODO | |
| S01-051 | S01 step 2 / rules | Rule 4: an empty evidence list is a failure too | 5 | TODO | |
| S01-052 | S01 step 2 / rules | Rule 5: report every mismatch in one error, not only the first | 5 | TODO | |
| S01-053 | S01 step 2 / DetectFramework | Add DetectFramework(store, folder) to compile-target/ with one detector per target, reading evidence from the product itself | 5 | TODO | |
| S01-054 | S01 step 2 / detector typescript | typescript: package.json forge.target typescript; src/main.ts exists; no Agent SDK dependency | 5 | TODO | |
| S01-055 | S01 step 2 / detector python | python: forge_workflow.json says python; orchestrator.py has FRAMEWORK = "python"; requirements name neither CrewAI nor LangGraph | 5 | TODO | |
| S01-056 | S01 step 2 / detector crewai | crewai: both labels say crewai; requirements contain crewai; at least one AI step exists | 5 | TODO | |
| S01-057 | S01 step 2 / detector langgraph | langgraph: both labels say langgraph; requirements contain langgraph; graph is built from the design edges | 5 | TODO | |
| S01-058 | S01 step 2 / detector n8n | n8n: workflow.json has nodes and connections; each node type is in the catalogue; no src/ folder | 5 | TODO | |
| S01-059 | S01 step 2 / detector agent-sdk | agent-sdk: package.json forge.target agent-sdk and the SDK dependency; at least one step uses the SDK | 5 | TODO | |
| S01-060 | S01 step 2 / detector | Every product must carry the current spec hash so an old folder from an earlier build is caught | 5 | TODO | |
| S01-061 | S01 step 2 / where it runs | One helper guardFrameworkMatches(stage) runs at the start and end of each stage | 5 | TODO | |
| S01-062 | S01 step 2 / where it runs | Every stage first: framework in config.json is compared, catching manual change after signing | 5 | TODO | |
| S01-063 | S01 step 2 / where it runs | Signing: target and the assumption slot are compared, catching two different values in one file | 5 | TODO | |
| S01-064 | S01 step 2 / where it runs | Research: target of the plan and of the saved result are compared | 5 | TODO | |
| S01-065 | S01 step 2 / where it runs | Design: spec.target and the blocks used are compared; a step with no version for this framework is caught | 5 | TODO | |
| S01-066 | S01 step 2 / where it runs | Build before: build strategy name is compared; wrong or missing strategy is caught | 5 | TODO | |
| S01-067 | S01 step 2 / where it runs | Build after: DetectFramework and spec hash are compared; wrong or old product is caught | 5 | TODO | |
| S01-068 | S01 step 2 / where it runs | Verify and simulate: the tested folder and the name printed by the running product are compared | 5 | TODO | |
| S01-069 | S01 step 2 / where it runs | Deploy each run: deployment.json and DetectFramework are compared; changed folder after tests is caught | 5 | TODO | |
| S01-070 | S01 step 2 / where it runs | Report: all evidence is compared; done without a full chain is caught | 5 | TODO | |
| S01-071 | S01 step 2 / framework_steps | Each runner reports framework_steps counted where the framework is called | 5 | TODO | |
| S01-072 | S01 step 2 / framework_steps | For CrewAI, LangGraph and Agent SDK framework_steps must be above zero in the full test run | 5 | TODO | |
| S01-073 | S01 step 2 / framework_steps | If a design has no AI step, say so during design and offer plain Python or TypeScript | 5 | TODO | |
| S01-074 | S01 step 2 / when it fails | On failure stop the phase and save a framework_check event with stage, expected, found and source | 5 | TODO | |
| S01-075 | S01 step 2 / when it fails | No automatic repair, and no setting or model can skip the check | 5 | TODO | |
| S01-076 | S01 step 3 / ProductLine | One function shared.ProductLine puts the line "Framework: name version (Python x). Build only for this framework..." at the top of every research, design, review and build prompt | 16 | TODO | |
| S01-077 | S01 step 3 / framework pages | Add internal/assets/frameworks/<name>.md per framework, at most 40 lines, with strengths, limits, step mapping and one correct example | 16 | TODO | |
| S01-078 | S01 step 3 / framework pages | The framework page goes into the design and build prompts | 16 | TODO | |
| S01-079 | S01 step 3 / validator independence | The validator does not trust the prompt line | 16 | TODO | |
| S01-080 | S01 step 4 / BuildStrategy | Add BuildStrategy interface with Framework() and Build(ctx, run *BuildRun) returning buildmodels.BuildResult | 17 | TODO | |
| S01-081 | S01 step 4 / runtimes | Three runtime families: Node for typescript and agent-sdk (shared run engine, approvals, retries, stores, tests; differs in who runs AI); Python for python, crewai and langgraph (shared parts in Python; differs CrewAI step runner vs LangGraph graph walk); n8n own engine alone | 17 | TODO | |
| S01-082 | S01 step 4 / order | Every strategy follows the same order: check framework, compile blocks, run whole workflow with sample data, builder writes remaining parts, test each part, run whole workflow again, check framework | 17 | TODO | |
| S01-083 | S01 step 4 / builder language | Builder writes Python for the Python family and TypeScript for the Node family | 17 | TODO | |
| S01-084 | S01 step 4 / remove translation | Remove the translation step portEveryBody (one model call per step, untested) | 17 | TODO | |
| S01-085 | S01 step 4 / shared cases | Shared cases: one JSON file per step with input and expected output, read by a small test runner per family | 17 | TODO | |
| S01-086 | S01 step 4 / registration | Register the six strategies in internal/app/app.go; a missing one is an error, never a fallback to TypeScript | 17 | TODO | |
| S01-087 | S01 step 4 / until finished | Until a strategy is finished its framework keeps today's path labelled "converted, not tested" | 17 | TODO | |
| S01-088 | S01 step 5 / TypeScript | TypeScript: move today's build into the Node strategy with unchanged output | 17 | TODO | |
| S01-089 | S01 step 5 / Python | Python: write code directly; add a test runner and a test mode to main.py (today only --check and --run-once) | 17 | TODO | |
| S01-090 | S01 step 5 / CrewAI | CrewAI: named agents and tasks from the design; right Python version; record used tokens (always 0 today) | 20 | TODO | |
| S01-091 | S01 step 5 / LangGraph | LangGraph: build real branches from the design edges instead of one straight line | 21 | TODO | |
| S01-092 | S01 step 5 / n8n | n8n: fill the settings, real connections, import check (S02) | 19 | TODO | |
| S01-093 | S01 step 5 / Agent SDK | Agent SDK: put agents inside the Node run engine so approvals, checks and failure routes come from the engine; keep single-agent form as simple case | 22 | TODO | |
| S01-094 | S01 step 5 / The right Python | Version file internal/assets/frameworks/versions.json with schema_version 1 and entries for python, crewai, langgraph (package, version, python_min, python_below) | 6 | DONE | tests/internal/services/build/framework_versions_test.go TestFrameworkVersionsFileHasAnEntryForEveryPythonFramework; internal/assets/frameworks/versions.json |
| S01-095 | S01 step 5 / The right Python | Pins: crewai 1.15.52 python 3.11 to below 3.14; langgraph 1.3.4 same range; generated requirements.txt uses == not >= | 6 | DONE | tests/internal/services/build/framework_versions_test.go TestGeneratedRequirementsPinEveryPackageWithDoubleEquals; TestPrepareProductEnvironmentAfterAYesCreatesTheEnvironmentAndInstallsPins |
| S01-096 | S01 step 5 / The right Python | Add FindPythonFor(framework) in internal/services/build, starting each program with --version and taking the first in the allowed range | 6 | DONE | tests/internal/services/build/pythonenv/python_finder_test.go TestFindPythonForTakesTheFirstFittingPlaceInOrder, TestFindPythonForRefusesPythonBelowTheMinimum |
| S01-097 | S01 step 5 / The right Python | Lookup order 1: FORGE_PYTHON_COMMAND if set; if it does not fit stop and say why, never replace silently | 6 | DONE | tests/internal/services/build/pythonenv/python_finder_test.go TestFindPythonForForcedCommandThatDoesNotFit; product_environment_ready_test.go TestPrepareProductEnvironmentStopsForAForcedPythonThatDoesNotFit |
| S01-098 | S01 step 5 / The right Python | Lookup order 2: the project's own environment if it exists | 6 | DONE | tests/internal/services/build/pythonenv/python_finder_test.go TestFindPythonForTakesTheFirstFittingPlaceInOrder; TestPrepareProductEnvironmentTwiceAsksOnceAndReusesTheEnvironment |
| S01-099 | S01 step 5 / The right Python | Lookup order 3: python3.12, python3.13, python3.11, then python3 | 6 | DONE | tests/internal/services/build/pythonenv/python_finder_test.go TestFindPythonForTakesTheFirstFittingPlaceInOrder |
| S01-100 | S01 step 5 / The right Python | Lookup order 4: uv python find '>=3.11,<3.14' if uv is installed (finds 3.12 on this computer) | 6 | DONE | tests/internal/services/build/pythonenv/python_finder_test.go TestFindPythonForWithPython315AndUvPython312UsesUvsPython, TestFindPythonForAsksUvForTheRangeOfTheFramework |
| S01-101 | S01 step 5 / The right Python | Lookup order 5: with uv and the user's yes run uv python install 3.12; without uv say exactly what to install | 6 | DONE | tests/internal/services/build/pythonenv/python_finder_test.go TestFindPythonForWithOnlyPython315AndNoUvIsRuntimeMissing, TestFindPythonForWithUvButNoFittingPythonNamesTheInstallCommand; product_environment_test.go TestPrepareProductEnvironmentDownloadsPythonWithUvAfterAYes |
| S01-102 | S01 step 5 / The right Python | One environment per product at exports/<framework>/.venv created with the found Python; pinned packages installed there after one yes; system Python unchanged | 6 | DONE | tests/internal/services/build/pythonenv/product_environment_test.go TestPrepareProductEnvironmentAfterAYesCreatesTheEnvironmentAndInstallsPins, TestPrepareProductEnvironmentHeadlessUsesTheRecordedYes; product_environment_lock_test.go TestASecondInstallStopsAtOnce |
| S01-103 | S01 step 5 / The right Python | .venv kept out of git and out of the export file check; PYTHONPATH and VIRTUAL_ENV from the user's shell are not passed | 6 | DONE | tests/internal/services/build/pythonenv/product_environment_test.go TestPrepareProductEnvironmentAfterAYesCreatesTheEnvironmentAndInstallsPins; python_export_environment_test.go TestPythonExportWritesAGitignoreForTheEnvironment; deploy_service_python_environment_test.go TestPythonRunGetsNeitherPythonPathNorVirtualEnv |
| S01-104 | S01 step 5 / The right Python | Load check, proof, simulation and scheduled run all start .venv/bin/python (.venv\Scripts\python.exe on Windows) | 6 | TODO | |
| S01-105 | S01 step 5 / The right Python | The environment python path is saved in deployment.json so a new system Python cannot break a running schedule | 6 | DONE | tests/internal/services/deploy/deploy_service_python_environment_test.go TestDeployOfAPythonExportUsesAndSavesTheEnvironmentPython, TestLiveRunStartsTheSavedPythonNotTheDefault, TestScheduledRunStartsTheSavedPython |
| S01-106 | S01 step 5 / The right Python | Find Python in the setup check of S11 right after login, and again before research | 6 | TODO | |
| S01-107 | S01 step 5 / The right Python | Load check passes only with framework_available true and the pinned version; without installation result is "built, not run", never "done" | 6 | DONE | tests/internal/services/build/compile_service_python_environment_test.go TestCompilePythonResultIsReadyOnlyWithTheFrameworkAtThePinnedVersion, TestCompilePythonResultIsNotRunWhenTheEnvironmentIsNotReady; build D71 built-not-run |
| S01-108 | S01 step 5 / The right Python | Installing packages needs an ADR; Agent SDK uses the same idea with npm ci and a fixed Node range | 22 | TODO | |
| S01-109 | S01 step 6 / productProgram | verify, simulate and deploy get their program from one function productProgram(target) instead of fixed src/main.ts | 17 | TODO | |
| S01-110 | S01 step 6 / productProgram | typescript and agent-sdk test run is node src/main.ts --proof <case>; regular run is this computer's scheduler | 17 | TODO | |
| S01-111 | S01 step 6 / productProgram | python, crewai, langgraph test run is <environment>/python main.py --proof <case>; regular run is this computer's scheduler | 17 | TODO | |
| S01-112 | S01 step 6 / productProgram | n8n test run uses a test copy in a temporary n8n (S02); regular run is n8n after the user activates it | 19 | TODO | |
| S01-113 | S01 step 6 / productProgram | Deploying n8n must no longer start the TypeScript project | 19 | TODO | |
| S01-114 | S01 adding a framework | A new framework needs a name in FrameworkOptions, a strategy, a detector, block writers, a framework page, a pinned version, a product program and one bench request | 17 | TODO | |
| S01-115 | S01 adding a framework | One test loops over FrameworkOptions() and fails if any part is missing | 23 | TODO | |
| S01-116 | S01 errors | framework_mismatch exit 6: evidence and intent differ; lists stage, expected, found and file | 5 | TODO | |
| S01-117 | S01 errors | framework_not_proven exit 6: no evidence, or framework_steps is 0 | 5 | TODO | |
| S01-118 | S01 errors | framework_has_no_strategy internal: a part is not registered | 17 | TODO | |
| S01-119 | S01 errors | framework_runtime_missing exit 9: no fitting Python, Node, package or n8n; says what to install | 6 | TODO | |
| S01-120 | S01 errors | framework_is_fixed exit 2: chat or a command tries to change the saved framework; says which file to edit | 4 | DONE | tests/internal/services/intake TestStartProjectRefusesToForgetOrChangeTheFixedFramework; tests/internal/services/agent TestStartProjectRefusesAnotherFrameworkBeforeItCreatesTheProject |
| S01-121 | S01 errors | unknown_framework exit 2 exists already and keeps working | 4 | DONE | tests/internal/services/shared TestFirstLoginRefusesAnUnknownFramework; tests/internal/services/intake TestFrameworkOfReadsTheTargetFirstAndRefusesUnknownNames |
| S01-122 | S01 tests | All pairs: 6 frameworks times 6 products through the validator; exactly 6 of 36 pairs pass | 5 | TODO | |
| S01-123 | S01 tests | Same input 100 calls gives same answer; a model stub that fails when called proves no model is used | 5 | TODO | |
| S01-124 | S01 tests | A CrewAI folder with all crewai lines removed from requirements fails | 5 | TODO | |
| S01-125 | S01 tests | An old export with another spec hash fails | 5 | TODO | |
| S01-126 | S01 tests | "Build it in n8n" with login choice python asks nothing and builds Python; shown line says "from your login" | 4 | DONE | tests/internal/services/intake TestRequestNamingAnotherFrameworkIsIgnoredAndTheTargetIsTheLoginFramework, TestAStartedStageAnnouncesTheFramework |
| S01-127 | S01 tests | Second forge login with Enter keeps the saved framework | 4 | DONE | tests/internal/cli/sharedcommands TestSecondLoginWithEnterDoesNotAskAndKeepsTheFramework |
| S01-128 | S01 tests | Three piped lines with another framework keep it and print the message | 4 | DONE | tests/internal/cli/sharedcommands TestSecondLoginWithAnotherFrameworkKeepsItSavesModelAndExitsZero |
| S01-129 | S01 tests | Repeat the Enter and piped-line keep tests for /login | 4 | DONE | tests/internal/cli/agentcommands TestLaterLoginBoxDoesNotAskTheFrameworkAndPrintsTheMessage |
| S01-130 | S01 tests | A manual change in config.json works even when answers holds an older framework | 4 | DONE | tests/internal/services/shared TestTopLevelFrameworkWinsOverDifferentCopies; tests/internal/services/intake TestTheFrameworkMatrixOfConfigContractAndOldCopies |
| S01-131 | S01 tests | After a manual change the old signature is not accepted, and design and build run again | 4 | DONE | tests/internal/services/intake TestEveryStageRefusesToStartWhenTheFrameworkWasChanged, TestFrameworkChangeServiceYesWritesTheNewTargetAndSignsAgain; tests/e2e TestResumeStartsResearchAgainAfterAYesWithTheRealBinary |
| S01-132 | S01 tests | With only Python 3.15 and no uv, CrewAI stops before research; with uv and 3.12 it is found and used | 6 | DONE | tests/internal/services/build/pythonenv/python_finder_test.go TestFindPythonForWithOnlyPython315AndNoUvIsRuntimeMissing, TestFindPythonForWithPython315AndUvPython312UsesUvsPython; compile_service_python_environment_test.go |
| S01-133 | S01 tests | FORGE_PYTHON_COMMAND pointing to 3.15 gives an error for CrewAI and works for plain Python | 6 | DONE | tests/internal/services/build/pythonenv/python_finder_test.go TestFindPythonForForcedCommandThatDoesNotFit, TestFindPythonForPythonHasNoUpperLimit; product_environment_ready_test.go TestPrepareProductEnvironmentStopsForAForcedPythonThatDoesNotFit |
| S01-134 | S01 tests | Editing framework in a signed intent.yaml fails the existing signature check first | 4 | DONE | tests/internal/services/intake TestEditingTheTargetOfASignedIntentFailsTheSignatureCheckFirst, TestAnEditedTargetFailsTheSignatureCheckFirst |
| S01-135 | S01 tests | Each strategy builds the demo design without calling another strategy | 17 | TODO | |
| S01-136 | S01 tests | An old intent without target still loads with the same hash | 4 | DONE | tests/internal/services/intake TestIntentWithoutTargetKeepsItsHashAndItsSignature |
| S01-137 | S01 done when | The news email request gives a working product in all six frameworks | 23 | TODO | |
| S01-138 | S01 done when | No stage can finish without a saved framework_check result | 5 | TODO | |
| S01-139 | S01 done when | A forced mismatch at each stage in the table stops the run | 5 | TODO | |
| S01-140 | S01 done when | make verify passes | 23 | TODO | |
| S01-141 | S01 decisions | Write ADRs: direct build per framework (replaces D1671 and D1673), and installing packages | 17 | TODO | |
| S01-142 | S01 decisions | Open question: may Forge install packages in the project folder after asking once (suggested yes); record the decision | 6 | DONE | docs/decisions/0010-install-packages-in-the-project.md recorded decision; reviews/slice-06-validation-3.md and reviews/slice-06-review.md |
| S02-001 | S02 Part A / how it works | Forge has a box of ready-made tested building blocks; each block does one job; the AI only picks blocks and fills a small form | 16 | TODO | |
| S02-002 | S02 Part A / how it works | Normal code checks the form; Forge turns each block into the right form for the user's framework so one design works in all six | 16 | TODO | |
| S02-003 | S02 Part A / example | News email design: hourly trigger, read news, remove old and repeated, write summary, ask approval, send email, failure goes to the log | 16 | TODO | |
| S02-004 | S02 Part A / example | Read news and send email are ready code (RSS node and Gmail node in n8n); AI is used only for steps that need thinking | 16 | TODO | |
| S02-005 | S02 Part A / example | Write summary: TypeScript and Python one AI call; CrewAI agent News editor; LangGraph one graph step; n8n AI node; Agent SDK agent run | 20 | TODO | |
| S02-006 | S02 Part A / example | Approval: in Forge for TypeScript, Python, CrewAI and Agent SDK; LangGraph graph waits; n8n sends an approval email | 16 | TODO | |
| S02-007 | S02 Part A / what you will see | A finished workflow in the framework with no empty steps | 23 | TODO | |
| S02-008 | S02 Part A / what you will see | A short list of what only the user can do, such as Connect Gmail | 23 | TODO | |
| S02-009 | S02 Part A / what you will see | A clear message when a block does not exist yet for the framework, suggesting n8n or a schedule | 16 | TODO | |
| S02-010 | S02 Part A / good to know | With n8n, approving every email means two emails each time; Forge tells the user and can send directly only if the user agrees | 19 | TODO | |
| S02-011 | S02 Part A / good to know | Everything except n8n runs on the user's computer and works only while it is on; Forge says so | 23 | TODO | |
| S02-012 | S02 Part A / what does not change | First version has about 15 blocks; user creates own Gmail, OpenRouter and n8n accounts | 23 | TODO | |
| S02-013 | S02 step 1 / SpecNode | Add Block and Settings fields (yaml and json tags, omitempty) to SpecNode in designmodels/workflow_spec.go | 16 | TODO | |
| S02-014 | S02 step 1 / SpecNode | The spec names blocks and never framework parts, so a framework change keeps the design | 16 | TODO | |
| S02-015 | S02 step 1 / settings check | Go checks Settings against the block schema before saving | 16 | TODO | |
| S02-016 | S02 step 1 / settings check | Values may contain a binding like {{ compose.out.subject }}, which each writer turns into its own form | 16 | TODO | |
| S02-017 | S02 step 1 / settings check | Refuse any other {{ and any value starting with = so feed content or model text cannot add code | 16 | TODO | |
| S02-018 | S02 step 2 / block.json | Add internal/assets/blocks/<block>/block.json with block, kind, effects, says, settings schema, out schema, example_settings, example_out, writers | 16 | TODO | |
| S02-019 | S02 step 2 / block files | Next to block.json: node.ts, python.py, the n8n mapping in Go, and cases.json with shared test cases | 16 | TODO | |
| S02-020 | S02 step 2 / block table | trigger.schedule: Node scheduler with existing cron code, same in Python, n8n scheduleTrigger | 16 | TODO | |
| S02-021 | S02 step 2 / block table | trigger.webhook: not yet for Node and Python; n8n webhook | 23 | TODO | |
| S02-022 | S02 step 2 / block table | feed.read and http.read: Node fetch with limits, Python standard library with limits, n8n rssFeedRead and httpRequest | 16 | TODO | |
| S02-023 | S02 step 2 / block table | list.filter, list.limit, list.combine, fields.set: ready code in Node and Python; n8n filter, limit, aggregate, set | 23 | TODO | |
| S02-024 | S02 step 2 / block table | list.new_only: saved list of seen items in Node and Python; n8n removeDuplicates | 16 | TODO | |
| S02-025 | S02 step 2 / block table | flow.condition: engine branch in Node and Python (real edge in LangGraph); n8n if | 23 | TODO | |
| S02-026 | S02 step 2 / block table | email.send: Gmail connector (MCP) in Node and Python; n8n gmail operation send | 16 | TODO | |
| S02-027 | S02 step 2 / block table | approval.ask: existing approval file in Node and Python; n8n gmail operation sendAndWait | 16 | TODO | |
| S02-028 | S02 step 2 / block table | log.write: failure log file in Node and Python; n8n dataTable | 16 | TODO | |
| S02-029 | S02 step 2 / framework blocks | text.write: model call in TypeScript and Python; CrewAI agent and task; LangGraph graph node with model call; n8n chainLlm with lmChatOpenRouter; Agent SDK agent run without tools | 16 | TODO | |
| S02-030 | S02 step 2 / framework blocks | agent.task: not yet for TypeScript, Python, n8n; CrewAI agent with listed tools; LangGraph node with limited tool loop; Agent SDK agent run with listed tools | 23 | TODO | |
| S02-031 | S02 step 2 / framework blocks | code.custom: model writes TypeScript or Python (same for CrewAI and LangGraph; Agent SDK TypeScript); n8n code node | 23 | TODO | |
| S02-032 | S02 step 2 / not yet | "Not yet" is a checked answer that S05 rule L0-11 reads, stopping design with block name and the frameworks that support it | 23 | TODO | |
| S02-033 | S02 step 3 / BlockWriter | Add BlockWriter interface with Runtime() node, python or n8n and Write(step BlockStep, output *ProductOutput) error | 16 | TODO | |
| S02-034 | S02 step 3 / writer rules | All writers: no empty settings, no placeholder, no secret values, same input gives same bytes | 16 | TODO | |
| S02-035 | S02 step 3 / writer rules | A missing writer is a typed error; keep today's stubs only for old specs without block | 16 | TODO | |
| S02-036 | S02 step 3 / same behaviour | Each cases.json runs against the Node and Python writers in make test-runtime | 16 | TODO | |
| S02-037 | S02 step 3 / same behaviour | The n8n writer runs the same cases in the optional n8n check | 19 | TODO | |
| S02-038 | S02 step 3 / same behaviour | Cases cover links with capital letters, empty lists, missing dates, time zones and non-Latin text | 16 | TODO | |
| S02-039 | S02 step 3 / safe reading | Feeds and pages: only http and https, time limit, size limit, no local addresses | 16 | TODO | |
| S02-040 | S02 step 3 / safe reading | Refuse XML with a DOCTYPE | 16 | TODO | |
| S02-041 | S02 step 3 / skipping repeats | Node and Python mark items seen after the email was sent so a failed send loses nothing | 16 | TODO | |
| S02-042 | S02 step 3 / skipping repeats | n8n marks seen when the node runs before sending; retry the send and write titles and links to the failure log; show this difference in the result | 19 | TODO | |
| S02-043 | S02 step 4 / CrewAI | Each AI step becomes a named agent; role, goal, backstory from new optional step fields with a block default such as News editor; one task with expected output and output schema | 20 | TODO | |
| S02-044 | S02 step 4 / CrewAI | Neighbouring AI steps passing only their result form one crew with several tasks; approval, check or send ends the crew | 20 | TODO | |
| S02-045 | S02 step 4 / CrewAI | No delegation between agents by default | 20 | TODO | |
| S02-046 | S02 step 4 / CrewAI | Read used tokens from the CrewAI result instead of writing 0; confirm the field with the pinned version | 20 | TODO | |
| S02-047 | S02 step 4 / LangGraph | Build edges from spec.edges; flow.condition, checks and failure routes become conditional edges so the graph drawing equals the design | 21 | TODO | |
| S02-048 | S02 step 4 / LangGraph | Each graph node still calls the shared engine step so approval, retry and send-only-once keep one implementation | 21 | TODO | |
| S02-049 | S02 step 4 / LangGraph | Approval: save state, end the graph, continue later from saved state (S06), using Forge's approval file | 21 | TODO | |
| S02-050 | S02 step 4 / Agent SDK | Use the Node engine for the whole flow; move run_agent.ts into a step runner the engine calls for text.write and agent.task | 22 | TODO | |
| S02-051 | S02 step 4 / Agent SDK | Keep the tool guard, step limit and time limit of today's target for each agent step | 22 | TODO | |
| S02-052 | S02 step 4 / Agent SDK | An agent never gets a send or write tool; it returns data and the engine sends after checks and approval | 22 | TODO | |
| S02-053 | S02 step 4 / Agent SDK | Test once per model with the bench (S08) that a cheap model supports tools for agent.task, and say so during design if not | 22 | TODO | |
| S02-054 | S02 step 5 / n8n versions | Use verified node versions: scheduleTrigger 1-1.4 with cron rule, rssFeedRead 1-1.2, httpRequest up to 4.5, filter and if 2-2.4, removeDuplicates 2, limit and aggregate 1 | 19 | TODO | |
| S02-055 | S02 step 5 / n8n versions | Use chainLlm up to 1.9 with prompt; model, lmChatOpenRouter 1 with credential openRouterApi, gmail 2-2.2, dataTable 1-1.1 (confirm settings when building) | 19 | TODO | |
| S02-056 | S02 step 5 / n8n settings | Set required settings: rssFeedRead url; httpRequest method and url; filter and if conditions with if having two outputs | 19 | TODO | |
| S02-057 | S02 step 5 / n8n settings | removeDuplicates operation removeItemsSeenInPreviousExecutions, logic removeItemsWithAlreadySeenKeyValues, dedupeValue; limit maxItems and keep; aggregate aggregateAllItemData | 19 | TODO | |
| S02-058 | S02 step 5 / n8n settings | gmail send: sendTo, subject, emailType, message; sendAndWait: responseType approval, options.limitWaitTime | 19 | TODO | |
| S02-059 | S02 step 5 / n8n catalogue | Older catalogue versions such as gmail 2.1 still exist and are not wrong | 19 | TODO | |
| S02-060 | S02 step 5 / n8n failure route | Failure route uses the node's error output; confirm onError and retryOnFail names with one import test | 19 | TODO | |
| S02-061 | S02 step 5 / n8n licence | Do not copy nodes.json or a file generated from it into Forge; write own block files | 19 | TODO | |
| S02-062 | S02 step 5 / n8n licence | Add developer script scripts/check_n8n_catalogue that checks names, versions and required settings against n8n's file | 19 | TODO | |
| S02-063 | S02 step 5 / n8n licence | Have someone with legal responsibility confirm the licence handling before release | 19 | TODO | |
| S02-064 | S02 step 6 / templates | Add internal/assets/templates/<name>/ with spec.yaml (blocks only), tags.yaml, sample data and expected result | 23 | TODO | |
| S02-065 | S02 step 6 / templates | Start with feed-digest-email, sheet-report-email and webhook-to-message (the last n8n only until webhook has other writers) | 23 | TODO | |
| S02-066 | S02 step 6 / templates | One template serves all frameworks; expected files stored per framework for tests; templates written by us | 23 | TODO | |
| S02-067 | S02 step 7 / level 1 Rules | Level 1 Node and Python: settings, bindings, no secrets, framework detector | 23 | TODO | |
| S02-068 | S02 step 7 / level 1 Rules | Level 1 n8n: same checks and no needs_setup step | 19 | TODO | |
| S02-069 | S02 step 7 / level 2 Loads | Level 2 Node and Python: pinned packages installed and --check passes with framework_available true | 23 | TODO | |
| S02-070 | S02 step 7 / level 2 Loads | Level 2 n8n: a temporary n8n imports the file | 19 | TODO | |
| S02-071 | S02 step 7 / level 2 Loads | Level 2 for CrewAI and LangGraph with the package not installed must become "not checked" | 23 | TODO | |
| S02-072 | S02 step 7 / level 3 Runs | Level 3 Node and Python: --proof with sample data (S06) | 23 | TODO | |
| S02-073 | S02 step 7 / level 3 Runs | Level 3 n8n: a test copy runs with sample data | 19 | TODO | |
| S02-074 | S02 step 7 / test stand-ins | Node and Python tests use a small local server for feed and model requests and a fake connector that records each send | 23 | TODO | |
| S02-075 | S02 step 7 / test stand-ins | The real CrewAI, LangGraph or Agent SDK package must run against the stand-ins; the framework is never replaced by a fake | 23 | TODO | |
| S02-076 | S02 step 7 / n8n container | Start a container with pinned n8n version, temporary folder and no internet; import the file | 19 | TODO | |
| S02-077 | S02 step 7 / n8n container | Make a test copy that replaces only feed address, AI answer, approval and send; run it twice; start from workflow.mock.json | 19 | TODO | |
| S02-078 | S02 step 7 / n8n container | Find out early whether Remove Duplicates keeps its memory in this kind of run | 19 | TODO | |
| S02-079 | S02 step 7 / n8n container | The n8n container needs an ADR | 19 | TODO | |
| S02-080 | S02 step 7 / not checked | When a level cannot run the result says "not checked" with the reason, never "passed" | 23 | TODO | |
| S02-081 | S02 step 8 / delivery | TypeScript delivery in project root with SETUP.md and npm start | 23 | TODO | |
| S02-082 | S02 step 8 / delivery | Python, CrewAI, LangGraph delivery in exports/<framework>/ with SETUP.md and main.py --run-once in the local environment | 23 | TODO | |
| S02-083 | S02 step 8 / delivery | n8n delivery in exports/n8n/ (not exports/n8n/n8n/) with SETUP.md and import workflow.json | 19 | TODO | |
| S02-084 | S02 step 8 / delivery | Agent SDK delivery in exports/agent-sdk/ with SETUP.md and npm start | 23 | TODO | |
| S02-085 | S02 step 8 / SETUP.md | SETUP.md is written from block data, not by a model: accounts to connect in order and how to switch the workflow on | 23 | TODO | |
| S02-086 | S02 step 8 / folder names | Keep folder names because deploy and existing projects use them | 23 | TODO | |
| S02-087 | S02 errors | Add ErrBlockUnknown to internal/apperrors/builderrors | 16 | TODO | |
| S02-088 | S02 errors | Add ErrBlockNotForFramework listing the frameworks that support the block | 16 | TODO | |
| S02-089 | S02 errors | Add ErrBlockSettingsInvalid with the setting and the reason | 16 | TODO | |
| S02-090 | S02 errors | Add ErrN8nImportFailed | 19 | TODO | |
| S02-091 | S02 errors | Add ErrProductCheckUnavailable, result "not checked" and not a failure | 23 | TODO | |
| S02-092 | S02 tests | Every block has a writer or explicit not-yet for each framework; a loop over blocks times frameworks proves it | 23 | TODO | |
| S02-093 | S02 tests | Shared cases give the same result in Node and Python | 16 | TODO | |
| S02-094 | S02 tests | One expected product per template and framework | 23 | TODO | |
| S02-095 | S02 tests | No product contains an empty setting, a placeholder or code that only throws | 23 | TODO | |
| S02-096 | S02 tests | CrewAI: two AI steps give two named agents | 20 | TODO | |
| S02-097 | S02 tests | LangGraph: a design with a branch gives a graph with that branch | 21 | TODO | |
| S02-098 | S02 tests | Agent SDK: the news email with checks and approval builds and no agent has a send tool | 22 | TODO | |
| S02-099 | S02 tests | A setting with {{ $env.SECRET }} or starting with = is refused | 16 | TODO | |
| S02-100 | S02 tests | n8n: reading the file back with the existing ImportN8nWorkflow gives the same steps | 19 | TODO | |
| S02-101 | S02 done when | The news email works in all six frameworks from one design | 23 | TODO | |
| S02-102 | S02 done when | The only manual work is connecting accounts and switching it on | 23 | TODO | |
| S02-103 | S02 done when | The second run with the same news sends nothing, in each framework (one proof per framework) | 23 | TODO | |
| S02-104 | S02 done when | qwen/qwen4-35b-a3b succeeds in at least 8 of 10 tries per framework (measured with S08) | 23 | TODO | |
| S02-105 | S02 decisions | Record decision on which framework comes first after the shared part (suggested n8n, then CrewAI) | 16 | TODO | |
| S02-106 | S02 decisions | Pin framework versions; update only when all shared cases pass | 23 | TODO | |
| S02-107 | S02 decisions | Try CrewAI, LangGraph and n8n import and run commands with the first block since they were not verified | 19 | TODO | |
| S03-001 | S03 Part A / how it works | Forge reads the request and notes what is clear | 24 | TODO | |
| S03-002 | S03 Part A / how it works | It asks only what it cannot know and what changes the result | 24 | TODO | |
| S03-003 | S03 Part A / how it works | If an answer is too vague it asks once more and gives choices | 24 | TODO | |
| S03-004 | S03 Part A / how it works | If two wishes do not fit together it asks which one the user means | 24 | TODO | |
| S03-005 | S03 Part A / how it works | It shows its assumptions in one list | 24 | TODO | |
| S03-006 | S03 Part A / how it works | Each rule is marked You said or Forge suggests; suggestions count only if accepted | 24 | TODO | |
| S03-007 | S03 Part A / before and after | Simple request asks 3 to 5 questions instead of 10 | 24 | TODO | |
| S03-008 | S03 Part A / before and after | "news feed." is no longer accepted and gets one more question | 24 | TODO | |
| S03-009 | S03 Part A / before and after | Time zone and accounts are shown in the assumption list instead of asked | 24 | TODO | |
| S03-010 | S03 Part A / before and after | Rules invented by Forge are marked and not used without the user's yes | 24 | TODO | |
| S03-011 | S03 Part A / before and after | Framework is taken from login and never asked in intake | 24 | TODO | |
| S03-012 | S03 Part A / framework extras | For n8n ask only if needed: own server or n8n Cloud | 24 | TODO | |
| S03-013 | S03 Part A / framework extras | For other framework asks only if needed: may I install the needed packages in this project folder | 24 | TODO | |
| S03-014 | S03 Part A / what does not change | User still signs the final version | 24 | TODO | |
| S03-015 | S03 Part A / what does not change | Saved answers still work | 24 | TODO | |
| S03-016 | S03 step 1 / slot fields | Extend each slot in internal/assets/intent_slots.yaml with ask (always, when_unclear, never), derive (named Go function) and specific (named check) | 24 | TODO | |
| S03-017 | S03 step 1 / slot table | autonomy is ask always from the user | 24 | TODO | |
| S03-018 | S03 step 1 / slot table | framework is ask never, from framework in config.json chosen at login | 24 | TODO | |
| S03-019 | S03 step 1 / slot table | schedule is when_unclear from the request | 24 | TODO | |
| S03-020 | S03 step 1 / slot table | inputs (source) is when_unclear from the request if specific | 24 | TODO | |
| S03-021 | S03 step 1 / slot table | New slot hosting when_unclear: n8n own server or Cloud from config.json; others this computer shown as assumption | 24 | TODO | |
| S03-022 | S03 step 1 / slot table | New slot install packages when_unclear, asked once per project when the framework needs packages | 24 | TODO | |
| S03-023 | S03 step 1 / slot table | New slot processing (list or AI summary) when_unclear from the request | 24 | TODO | |
| S03-024 | S03 step 1 / slot table | accounts, outputs, constraints are when_unclear from the request | 24 | TODO | |
| S03-025 | S03 step 1 / slot table | irreversible_actions is ask never with default treating every send, payment and deletion as undoable only by a person | 24 | TODO | |
| S03-026 | S03 step 1 / slot table | owner_timezone is ask never, taken from this computer | 24 | TODO | |
| S03-027 | S03 step 1 / slot table | budget and failure_notify are ask never, defaults shown for editing | 24 | TODO | |
| S03-028 | S03 step 1 / ask never | ask never means shown as an assumption; autonomy stays always as a safety choice | 24 | TODO | |
| S03-029 | S03 step 1 / confirmation round | Remove the confirmation round (unconfirmedPrefills) and replace it with the assumption list of step 4 | 24 | TODO | |
| S03-030 | S03 step 1 / question budget | Question budget is 5; if a must-have slot is still open after 5 ask it anyway and log a warning | 24 | TODO | |
| S03-031 | S03 step 2 / source check | Guard source passes for a URL, feed, search phrase or named system plus what to read; fails for generic words like news feed, the internet, my data | 24 | TODO | |
| S03-032 | S03 step 2 / recipient check | Guard recipient passes for an email address, a channel or a resolvable "me" | 24 | TODO | |
| S03-033 | S03 step 2 / schedule check | Guard schedule passes when it parses with internal/cron | 24 | TODO | |
| S03-034 | S03 step 2 / follow-up | On failure ask one follow-up with 2 to 4 options; Go checks option count and length and every URL's form | 24 | TODO | |
| S03-035 | S03 step 2 / follow-up | Offered feed addresses must come from the recipe or template list or be marked "not checked yet" | 24 | TODO | |
| S03-036 | S03 step 2 / follow-up | If the follow-up is also vague save the slot as unresolved; signing is refused while a must-have source is unresolved | 24 | TODO | |
| S03-037 | S03 step 3 / contradiction guards | Add one pure guard per conflict in intake_service_guards.go, each returning a plain question or nothing | 24 | TODO | |
| S03-038 | S03 step 3 / contradiction 1 | Window much longer than interval (365 days with hourly run) asks catch-up or updates | 24 | TODO | |
| S03-039 | S03 step 3 / contradiction 2 | Autonomy against wording, such as L1 with "automatically, no approval" | 24 | TODO | |
| S03-040 | S03 step 3 / contradiction 3 | Recipient outside an "only me" constraint | 24 | TODO | |
| S03-041 | S03 step 3 / contradiction 4 | Approval of every run when the user is the only recipient: state cost (168 approvals per week, two emails per digest on n8n), offer to send directly, keep the stricter choice unless changed | 24 | TODO | |
| S03-042 | S03 step 3 / framework fit | All frameworks except n8n: say during intake when the request needs a web address waiting for events or must run while the computer is off | 24 | TODO | |
| S03-043 | S03 step 3 / framework fit | CrewAI and Agent SDK: say when no step needs AI | 24 | TODO | |
| S03-044 | S03 step 3 / framework fit | CrewAI and LangGraph: say when no fitting Python version is installed | 24 | TODO | |
| S03-045 | S03 step 3 / framework fit | n8n: say when the user has no n8n | 24 | TODO | |
| S03-046 | S03 step 3 / framework fit | Add a new rule only when a real run shows the need; keep the list readable | 24 | TODO | |
| S03-047 | S03 step 4 / assumptions screen | Show all assumed values in one question of the existing type looks right or change <name> | 24 | TODO | |
| S03-048 | S03 step 4 / assumptions screen | Record assumptions in Assumptions with assumed true | 24 | TODO | |
| S03-049 | S03 step 4 / research gaps | Show research gaps the same way: list the 12 gaps with their effect and let the user refuse one by number | 24 | TODO | |
| S03-050 | S03 step 5 / criterion fields | Add Origin (user or forge) and Evidence fields with omitempty to SuccessCriterion | 24 | TODO | |
| S03-051 | S03 step 5 / evidence check | Model must return evidence per criterion; Go checks the text occurs in the request or an answer (case and spaces ignored), else origin becomes forge | 24 | TODO | |
| S03-052 | S03 step 5 / forge criteria | forge criteria are shown separately and dropped unless the user accepts them; in --answers runs they are kept as notes and never block | 24 | TODO | |
| S03-053 | S03 step 5 / number rule | A number in a criterion must also occur in the evidence or be derivable from the schedule, otherwise origin is forge | 24 | TODO | |
| S03-054 | S03 prompt | Split the criteria drafting call in two short calls: list what the user asked with exact quotes, then write one check each | 24 | TODO | |
| S03-055 | S03 prompt | Give one good and one bad example in each call | 24 | TODO | |
| S03-056 | S03 tests | Golden test with the demo request: at most 5 questions | 24 | TODO | |
| S03-057 | S03 tests | In the golden test source, window and autonomy are asked; time zone and irreversible actions are not | 24 | TODO | |
| S03-058 | S03 tests | "news feed." triggers exactly one follow-up | 24 | TODO | |
| S03-059 | S03 tests | A second vague answer blocks signing | 24 | TODO | |
| S03-060 | S03 tests | "at most 2 outbound actions" with no matching words is marked forge and does not enter the signed contract | 24 | TODO | |
| S03-061 | S03 tests | A request naming another framework than the login choice gets no extra question | 24 | TODO | |
| S03-062 | S03 tests | The signed target.framework always equals the login choice | 24 | TODO | |
| S03-063 | S03 tests | Old intent.yaml files without the new fields load with the same hash | 24 | TODO | |
| S03-064 | S03 tests | Saved answers and config.json still prevent repeat questions | 24 | TODO | |
| S03-065 | S03 done when | The 10 bench requests of S08 average at most 5 questions | 24 | TODO | |
| S03-066 | S03 done when | No signed contract has an unresolved source | 24 | TODO | |
| S03-067 | S03 done when | Every criterion is marked as the user's or Forge's | 24 | TODO | |
| S03-068 | S03 decisions | Build order: steps 1 and 4 together, then 2, 5 and 3 | 24 | TODO | |
| S03-069 | S03 decisions | Open question: may Forge assume Gmail when only a Gmail address is written (suggested yes, shown as assumption); record decision | 24 | TODO | |
| S03-070 | S03 decisions | The assumption screen is required in interactive mode and the final report repeats it | 24 | TODO | |
| S04-001 | S04 part A how it works 1 | Forge looks in its own templates for something similar to the request before any research | 29 | TODO | |
| S04-002 | S04 part A how it works 2 | Forge compares the template with the request and lists what is missing | 29 | TODO | |
| S04-003 | S04 part A how it works 3 | Each missing point becomes one question, at most 5 | 29 | TODO | |
| S04-004 | S04 part A how it works 4 | A question that does not help a decision is removed | 29 | TODO | |
| S04-005 | S04 part A how it works 5 | One researcher answers the questions | 29 | TODO | |
| S04-006 | S04 part A how it works 6 | Forge checks the answers quickly and shows progress | 13 | TODO | |
| S04-007 | S04 part A how it works | The same template works in all six frameworks | 29 | TODO | |
| S04-008 | S04 part A example | Output tells the user which template matched and which framework it is adapted for | 29 | TODO | |
| S04-009 | S04 part A example | Output lists open questions with status such as answered or answered (official page) | 29 | TODO | |
| S04-010 | S04 part A example | Output ends with research time and number of web actions | 29 | TODO | |
| S04-011 | S04 part A goal table | Researchers per run: 0 or 1 instead of 6 always | 29 | TODO | |
| S04-012 | S04 part A goal table | Web actions per run: at most 12 | 29 | TODO | |
| S04-013 | S04 part A goal table | Facts used: at least 80 percent | 29 | TODO | |
| S04-014 | S04 part A goal table | Checking facts takes under 1 minute with progress shown | 13 | TODO | |
| S04-015 | S04 part A goal table | Start from the nearest working template instead of an empty page | 29 | TODO | |
| S04-016 | S04 part A unchanged | Saying "do deep research" makes Forge use the six topics again | 29 | TODO | |
| S04-017 | S04 part A unchanged | Forge does not copy templates from other websites; it brings its own | 29 | TODO | |
| S04-018 | S04 part B step 1 | Add template_match_service.go in internal/services/research; input is signed intent and target, output is matches with score and differing parts | 29 | TODO | |
| S04-019 | S04 part B step 1 | Match sources in order: S02 templates and built-in recipes, then the project's own earlier workflows | 29 | TODO | |
| S04-020 | S04 part B step 1 | A template fits every framework whose blocks are ready | 29 | TODO | |
| S04-021 | S04 part B step 1 | Score in Go without a model: trigger type, source type, output connector, processing, shared keywords | 29 | TODO | |
| S04-022 | S04 part B step 1 | Store the matching tags in each recipe file | 29 | TODO | |
| S04-023 | S04 part B step 1 | A strong match makes the template the base design for S05 | 29 | TODO | |
| S04-024 | S04 part B step 1 | Template known facts (node settings, limits) are added as facts with source template, already checked | 29 | TODO | |
| S04-025 | S04 part B step 2 | Run the framework validator (S01) before listing questions and again before saving | 29 | TODO | |
| S04-026 | S04 part B step 2 | Every question carries the framework; a question about another framework is dropped | 29 | TODO | |
| S04-027 | S04 part B step 2 | Question JSON has id, framework, text, decides and answered_by (block, framework_page, cache or web) | 29 | TODO | |
| S04-028 | S04 part B step 2 | Go builds most questions: each required setting the template or catalogue does not fill is one question | 29 | TODO | |
| S04-029 | S04 part B step 2 | One small model call may add up to 2 questions; at most 5 in total | 29 | TODO | |
| S04-030 | S04 part B step 2 | A question without a decides value is dropped | 29 | TODO | |
| S04-031 | S04 part B step 2 | Answer from blocks, framework page (S01) and cache first; only web questions start a researcher | 29 | TODO | |
| S04-032 | S04 part B step 2 | Typical open questions per framework: n8n node setting, CrewAI result shape, LangGraph pause and continue, Agent SDK tool limits, Python and TypeScript connector | 29 | TODO | |
| S04-033 | S04 part B step 2 | Legal research runs only when regulated_domain is set or recipients include people other than the owner | 29 | TODO | |
| S04-034 | S04 part B step 3 | Add a researcher_focused path using the existing researcher profile and a new prompt | 29 | TODO | |
| S04-035 | S04 part B step 3 | The researcher gets one question at a time with the framework and the decision it helps | 29 | TODO | |
| S04-036 | S04 part B step 3 | Tool use rules are defined in S10; total time limit is 120 seconds | 29 | TODO | |
| S04-037 | S04 part B step 3 | When a limit is hit, keep what was found and mark the rest unknown | 29 | TODO | |
| S04-038 | S04 part B step 3 | Design receives the unknown list and must not guess; an unknown must-have becomes a question to the user | 29 | TODO | |
| S04-039 | S04 part B step 4 | Fact and meaning (advice for this project) become two output fields; only fact is checked | 13 | TODO | |
| S04-040 | S04 part B step 4 | FindQuote allows quote parts in any order; every part must be on the same page and parts under 4 words match exactly | 13 | TODO | |
| S04-041 | S04 part B step 4 | FindQuote keeps the match score so weak matches stay visible | 13 | TODO | |
| S04-042 | S04 part B step 4 | Judge is used only for must facts and numbers; other found quotes are marked quote_checked | 13 | TODO | |
| S04-043 | S04 part B step 4 | Send up to 10 facts in one judge call, at most 3 calls at a time with shared.RunBounded | 13 | TODO | |
| S04-044 | S04 part B step 4 | A batch answer with missing or extra ids is refused and retried one by one | 13 | TODO | |
| S04-045 | S04 part B step 4 | Save after each batch so a stop loses nothing | 13 | TODO | |
| S04-046 | S04 part B step 4 | Set a 3-minute limit for the whole check step; unchecked facts stay unverified and the user is told how many | 13 | TODO | |
| S04-047 | S04 part B step 4 | Update DecideClaimStatus and its tests | 13 | TODO | |
| S04-048 | S04 part B step 4 | Facts from unverified sources must never pass as verified | 13 | TODO | |
| S04-049 | S04 part B step 4 | With S10 read_page, Go copies the quote itself so old-style checking applies only to deep research and old pages | 28 | TODO | |
| S04-050 | S04 part B step 5 | Emit events directly from each worker through a small serialising sink (one goroutine writes) instead of the buffer | 13 | TODO | |
| S04-051 | S04 part B step 5 | Add research_progress and judge_call events in the S08 format | 13 | TODO | |
| S04-052 | S04 part B step 6 | Save answers in ~/.forge/cache/research/<target>-<version>/<question-hash>.json with source, quote and date | 29 | TODO | |
| S04-053 | S04 part B step 6 | Reuse cached answers for 30 days and only for the same framework and version | 29 | TODO | |
| S04-054 | S04 part B step 6 | Store only public platform facts; never goal, recipient or other project data in the shared cache | 29 | TODO | |
| S04-055 | S04 part B step 6 | Cache key is the question text after project values are removed | 29 | TODO | |
| S04-056 | S04 part B step 6 | A question that still contains an address or URL from the intent is not cached | 29 | TODO | |
| S04-057 | S04 part B order | Ship steps 4 and 5 first, then 1, 2, 3 and 6 | 13 | TODO | |
| S04-058 | S04 part B risk | Best-practice and failure topics move into the templates where they are written once and reviewed | 29 | TODO | |
| S04-059 | S04 part B open question | Decide whether facts found by quote only may support a must rule; suggested answer no | 13 | TODO | |
| S04-060 | S04 tests | A matching template with no open question makes zero web calls | 29 | TODO | |
| S04-061 | S04 tests | A question with no decides is dropped | 29 | TODO | |
| S04-062 | S04 tests | The same request in all six frameworks finds the same template; only framework questions differ | 29 | TODO | |
| S04-063 | S04 tests | A saved answer for CrewAI is never used for LangGraph or for another version | 29 | TODO | |
| S04-064 | S04 tests | Quote parts out of order match; a missing part still fails | 13 | TODO | |
| S04-065 | S04 tests | A hanging judge ends at the step limit and checked facts are saved | 13 | TODO | |
| S04-066 | S04 tests | Events carry different times while research runs | 13 | TODO | |
| S04-067 | S04 tests | An email address in the intent never reaches the shared cache | 29 | TODO | |
| S04-068 | S04 done when | Demo request uses at most 12 web calls and at least 80 percent of its facts | 29 | TODO | |
| S04-069 | S04 done when | No silent period is longer than 15 seconds | 13 | TODO | |
| S04-070 | S04 done when | Research plus checking takes under 3 minutes | 29 | TODO | |
| S05-001 | S05 part A how it works 1 | Forge makes one design for the user's framework, starting from the template (S04) | 12 | TODO | |
| S05-002 | S05 part A how it works 2 | Normal code checks the design against a rule list that includes everything the builder will refuse later | 8 | DONE | tests/internal/services/build TestLintAndBuildAgreeOnChangedDesigns (in tests/internal/app, about 1,100 changed designs), TestCheckSpecAcceptsExactlyTheSpecsEveryTargetCompiles; tests/internal/services/lintrules TestNewLintRulesEndsWithTheCanBeBuiltRule |
| S05-003 | S05 part A how it works 3 | A reviewer looks for other serious problems | 26 | TODO | |
| S05-004 | S05 part A how it works 4 | Forge repairs only the wrong part and does not write the whole design again | 25 | TODO | |
| S05-005 | S05 part A how it works 5 | User sees a short story of the workflow and accepts it or changes it | 12 | TODO | |
| S05-006 | S05 part A example | Output shows the flow story, the framework note and a line like checks 17 of 17 passed with the approval rule kept | 12 | TODO | |
| S05-007 | S05 part A problems table | Approve every email becoming first 3 is refused | 25 | TODO | |
| S05-008 | S05 part A problems table | A news step without an address is refused | 25 | TODO | |
| S05-009 | S05 part A problems table | An approval screen with nothing to read is refused | 25 | TODO | |
| S05-010 | S05 part A problems table | Two serious review problems are repaired or shown to the user instead of ignored | 26 | TODO | |
| S05-011 | S05 part A problems table | A step the framework cannot do is found at design time instead of at the end | 25 | TODO | |
| S05-012 | S05 part A problems table | A summary one character too long is shortened instead of rewriting the whole design | 25 | TODO | |
| S05-013 | S05 part A problems table | A name the builder refuses such as digest instead of Digest is corrected automatically | 8 | DONE | tests/internal/services/design TestNormalizeSchemaNamesRenamesTheKeyAndEveryUse, TestRunDesignCorrectsSchemaNamesWithoutAnotherModelCall; tests/internal/services/monitor TestUpdateCorrectsSchemaNamesWithoutAnotherModelCall |
| S05-014 | S05 part A later change | The chat suggests a small design change, shows it, and saves only after the user says yes | 26 | TODO | |
| S05-015 | S05 part A later change | The suggestion output shows minus and plus lines, says all checks pass and rules stay the same, and asks yes or no | 26 | TODO | |
| S05-016 | S05 part A later change | The chat can change only the design this way, never any file; it can never remove the approval or change the recipient | 26 | TODO | |
| S05-017 | S05 part A unchanged | Saying show me alternatives still gives more designs | 12 | TODO | |
| S05-018 | S05 part A unchanged | The final decision is the user's | 12 | TODO | |
| S05-019 | S05 part B step 1 | Give the designer only blocks ready for the chosen framework plus the S01 framework page; it cannot choose a block it does not see | 16 | TODO | |
| S05-020 | S05 part B step 1 | Run the framework validator before and after the design phase | 12 | TODO | |
| S05-021 | S05 part B step 1 | Allow 1 to 3 variants with 1 as default in the pipeline, the agent tool and the internal forge design command | 12 | TODO | |
| S05-022 | S05 part B step 1 | Replace fixed per-letter approval styles; every variant gets the approval line of the signed level | 12 | TODO | |
| S05-023 | S05 part B step 1 | Level L0 prompt line: no external write, save drafts only | 12 | TODO | |
| S05-024 | S05 part B step 1 | Level L1 prompt line: a person approves every external write every run, never auto-approve | 12 | TODO | |
| S05-025 | S05 part B step 1 | Level L2 prompt line: a person approves the first canary_runs runs, later runs automatic and watched | 12 | TODO | |
| S05-026 | S05 part B step 1 | Level L3 prompt line: external writes automatic with checks and an off switch | 12 | TODO | |
| S05-027 | S05 part B step 1 | With several variants vary something else: simplest, cheapest to run, most careful with errors | 12 | TODO | |
| S05-028 | S05 part B step 1 | With one variant there is no pick question; user gets accept, change something or show alternatives | 12 | TODO | |
| S05-029 | S05 part B step 2 | Add HumanGate fields Policy (every_run or first_runs) and Shows (what the person sees); When, Channel, Timeout stay | 25 | TODO | |
| S05-030 | S05 part B step 2 | Go sets policy from the signed level when it is missing | 25 | TODO | |
| S05-031 | S05 part B step 2 | Split the lint check: L1 needs every_run on every path to an external write | 25 | TODO | |
| S05-032 | S05 part B step 2 | Split the lint check: L2 accepts either policy | 25 | TODO | |
| S05-033 | S05 part B step 2 | Old specs with only when and no policy: warning at L2, error at L1, with the fix in the text | 25 | TODO | |
| S05-034 | S05 part B step 3 | One file per rule in internal/services/lintrules, no I/O, a fix in every message | 25 | TODO | |
| S05-035 | S05 part B step 3 | Rule L0-10 concrete_source refuses a read step with no address, query or resource in its settings | 25 | TODO | |
| S05-036 | S05 part B step 3 | Rule L0-11 target_supported refuses a block with no version for the framework or a target that differs from the intent | 25 | TODO | |
| S05-037 | S05 part B step 3 | Rule L0-12 approval_payload refuses an approval that shows nothing or a write that sends something not shown | 25 | TODO | |
| S05-038 | S05 part B step 3 | Rule L0-13 failure_route refuses a failure route that can never run or a failure step also on the success path | 25 | TODO | |
| S05-039 | S05 part B step 3 | Rule L0-14 test_data refuses a check without good and bad examples or with a path nobody creates | 25 | TODO | |
| S05-040 | S05 part B step 3 | Rule L0-15 trigger_output refuses a trigger promising fields the runtime does not give | 25 | TODO | |
| S05-041 | S05 part B step 3 | Rule L0-16 truthful_effects refuses a step with effects none whose block writes or logs, using the block catalogue not text matching | 25 | TODO | |
| S05-042 | S05 part B step 3 | Rule L0-17 can_be_built refuses everything the builder of the chosen framework would refuse | 8 | DONE | TestCanBeBuiltRuleReportsEveryProblemOfTheChosenFramework, TestCanBeBuiltRuleReportsAnUnknownFrameworkAsAFinding, TestCanBeBuiltRuleWithoutACheckerFailsClosed; tests/internal/app TestTheWiredAppLintsWithTheRealBuildCheckOfTheChosenFramework |
| S05-043 | S05 part B step 3 | One CheckSpec function per framework returns all problems, writes nothing and starts no program; used by both lint and builder | 8 | DONE | tests/internal/services/build TestCheckSpecForFrameworkWritesNothingAndStartsNothing, TestCheckSpecAcceptsExactlyTheSpecsEveryTargetCompiles (six targets), TestCheckSpecForFrameworkAddsTheTypeScriptProblemsOnce |
| S05-044 | S05 part B step 3 | Add CheckSpec to the CompileTarget interface | 8 | DONE | CompileTarget.CheckSpec in internal/types/compile_target.go; tests/internal/services/build TestCheckSpecAcceptsExactlyTheSpecsEveryTargetCompiles calls it on all six targets |
| S05-045 | S05 part B step 3 | Move existing checks of compile-target/definitions and agent-sdk/guards.go into CheckSpec; Compile calls it first | 8 | DONE | tests/internal/services/build TestCheckSpecAcceptsExactlyTheSpecsEveryTargetCompiles (Compile refuses with the text of CheckSpec), TestCheckSpecRefusesTwoAgentsAndAnApprovalForTheAgentSDKTarget, TestCheckSpecReportsEveryProblemOfTheAgentSDKTargetInAFixedOrder |
| S05-046 | S05 part B step 3 | CheckSpec returns all problems, not only the first | 8 | DONE | tests/internal/services/build TestCheckSpecReportsEveryProblemOfTheTypeScriptTargetInAFixedOrder, TestCheckSpecReportsEveryProblemOfTheAgentSDKTargetInAFixedOrder, TestCheckSpecReportsEveryProblemOfTheN8nTargetInAFixedOrder |
| S05-047 | S05 part B step 3 | Lint reaches CheckSpec through an interface in internal/types wired in app.go so design imports no later phase | 8 | DONE | tests/internal/app TestTheWiredAppLintsWithTheRealBuildCheckOfTheChosenFramework, TestLintThroughTheAppRunsAllTenRules; the import order rule of make lint passes (0 issues at dea7c576) |
| S05-048 | S05 part B step 3 | CheckSpec runs for each design before the user sees it and again in lint_spec | 8 | DONE | tests/internal/app TestTheWiredAppLintsWithTheRealBuildCheckOfTheChosenFramework (both lint services of the app); tests/internal/services/design TestProposalWithClashingSchemaNamesGoesToTheRepair, TestLintRepairAnswerGetsItsSchemaNamesCorrected |
| S05-049 | S05 part B step 3 | If the build refuses a design that passed, say it is a Forge bug and do not ask the user to edit the design | 8 | DONE | tests/internal/services/build TestBuildRefusalAfterAPassedCheckSaysItIsAForgeBug, TestBuildRefusalOfADesignThatFailedTheCheckIsNotAForgeBug, TestCompileCallsOnlyAMissedRefusalAForgeBug |
| S05-050 | S05 part B step 3 | Strengthen L0-02: reading an optional field is an error when the reader has no default | 25 | TODO | |
| S05-051 | S05 part B step 3 | A binding may mark optional with a trailing question mark such as send.out.error? and the runtime passes null | 25 | TODO | |
| S05-052 | S05 part B step 4 | Move everything code can check (model names, edges, bindings, rate-limit links) out of the reviewer rubric into lint | 26 | TODO | |
| S05-053 | S05 part B step 4 | Give the reviewer the model list, block catalogue, framework and its page | 26 | TODO | |
| S05-054 | S05 part B step 4 | Each finding has evidence (exact spec line); Go drops a finding whose evidence is not in the spec | 26 | TODO | |
| S05-055 | S05 part B step 4 | On a block finding run one repair with that finding, then lint and review again | 26 | TODO | |
| S05-056 | S05 part B step 4 | If a block remains, show it; user may continue with a typed reason saved as a gate record; headless runs stop | 26 | TODO | |
| S05-057 | S05 part B step 4 | recommendedLetter skips blocked variants and prefers fewer major findings when scores are within 0.02 | 26 | TODO | |
| S05-058 | S05 part B step 4 | Record the reversal of decision D08 in this feature's decisions.md with the reason | 26 | TODO | |
| S05-059 | S05 part B step 5 | Too-long summary is cut at a sentence end in Go, full text kept in the variant file, never resent to the model | 25 | TODO | |
| S05-060 | S05 part B step 5 | Other text limits use the same cut rule; structural errors still go back to the model | 25 | TODO | |
| S05-061 | S05 part B step 5 | Go normalises schema names (digest to Digest, news_item to NewsItem) and updates every reference in the same step | 8 | DONE | tests/internal/services/design TestNormalizeSchemaNamesRenamesTheKeyAndEveryUse, TestNormalizeSchemaNamesDoesNotChangeItsInput, TestNormalizeSchemaNamesLeavesCorrectNamesUntouched |
| S05-062 | S05 part B step 5 | The name form is used by all six frameworks | 8 | DONE | tests/internal/services/build TestCheckSpecRefusesASchemaNameTheGeneratedCodeUses, TestLintAndBuildAgreeOnChangedDesigns (in tests/internal/app); tests/internal/services/design TestNormalizeSchemaNamesAvoidsNamesOfTheGeneratedCode |
| S05-063 | S05 part B step 5 | If two names would become equal, report it and change nothing | 8 | DONE | tests/internal/services/design TestNormalizeSchemaNamesReportsTwoNamesThatWouldBecomeEqual, TestProposalWithClashingSchemaNamesGoesToTheRepair |
| S05-064 | S05 part B step 5 | Name correction needs no model call and no question and is shown as one line | 8 | DONE | tests/internal/services/design TestRunDesignCorrectsSchemaNamesWithoutAnotherModelCall, TestDescribeSchemaRenamesGivesOneLine; tests/internal/cli/designcommands TestDesignCommandPrintsTheSchemaRenameLineOnlyWhenNoQuestionWasAsked |
| S05-065 | S05 part B step 5 | Repairs return a patch (changes list) not the whole design | 25 | TODO | |
| S05-066 | S05 part B step 5 | Supported patch operations: set, remove, add_node, remove_node, add_edge, remove_edge | 25 | TODO | |
| S05-067 | S05 part B step 5 | Go applies a patch all or none, then runs every check again | 25 | TODO | |
| S05-068 | S05 part B step 5 | Allow two patch rounds | 25 | TODO | |
| S05-069 | S05 part B step 6 | Add chat tool repair_spec accepting only step 5 operations and a reason, with no path in its input | 26 | TODO | |
| S05-070 | S05 part B step 6 | repair_spec refuses while a live version uses the design, via GuardNoActiveDeployment | 26 | TODO | |
| S05-071 | S05 part B step 6 | repair_spec applies changes to a copy and runs all checks with L0-17; on failure saves nothing and returns problems; two tries per turn | 26 | TODO | |
| S05-072 | S05 part B step 6 | repair_spec compares with the signed intent and refuses a change of framework, recipient, schedule, approval or spending limit | 26 | TODO | |
| S05-073 | S05 part B step 6 | repair_spec shows the difference via the spec diff service and asks yes; without a person it stops and prints the suggestion | 26 | TODO | |
| S05-074 | S05 part B step 6 | On yes keep the old design in .forge/design/previous/<hash>.yaml | 26 | TODO | |
| S05-075 | S05 part B step 6 | Then rerun the design phase without a model: StartPhase, save, record gate spec_repaired with reason and both hashes, CompletePhase | 26 | TODO | |
| S05-076 | S05 part B step 6 | Build again keeping the code of steps whose design part and tests did not change | 26 | TODO | |
| S05-077 | S05 part B step 6 | repair_spec also carries the spec repairs of S07; the model suggests and the user decides | 26 | TODO | |
| S05-078 | S05 part B one instruction | FORGE.md template says ask for changes in chat and edit by hand only framework in .forge/config.json and keys in .env; remove forge update | 26 | TODO | |
| S05-079 | S05 part B one instruction | Agent system prompt: use repair_spec for design build problems; never tell the user to edit spec.yaml; never start a new design for a small error | 26 | TODO | |
| S05-080 | S05 part B one instruction | Tool texts of run_design, lint_spec and run_build name repair_spec as the way to fix a small problem | 26 | TODO | |
| S05-081 | S05 part B one instruction | Error compile_spec_unsupported says what is wrong, the suggested value, and say fix it in the chat | 26 | TODO | |
| S05-082 | S05 part B one instruction | If spec.yaml is edited by hand the next stage detects a different hash, shows the difference, runs the same checks and asks once | 26 | TODO | |
| S05-083 | S05 part B step 7 | First designer call chooses blocks and order from a short list with no schemas | 26 | TODO | |
| S05-084 | S05 part B step 7 | Go expands the choice into a spec skeleton with correct schemas and bindings from the block catalogue | 26 | TODO | |
| S05-085 | S05 part B step 7 | Second call fills only the open settings and rules | 26 | TODO | |
| S05-086 | S05 part B step 7 | Design has the same form for all frameworks; only hints differ | 26 | TODO | |
| S05-087 | S05 part B step 7 hint typescript python | No extra hint for typescript and python | 26 | TODO | |
| S05-088 | S05 part B step 7 hint crewai | Hint: each AI step needs a role and a goal; join AI steps only when no check or approval lies between them | 26 | TODO | |
| S05-089 | S05 part B step 7 hint langgraph | Hint: show each branch and each failure route as an edge | 26 | TODO | |
| S05-090 | S05 part B step 7 hint n8n | Hint: use a native block before custom code | 26 | TODO | |
| S05-091 | S05 part B step 7 hint agent-sdk | Hint: agents read and write text; the fixed flow sends and asks for approval | 26 | TODO | |
| S05-092 | S05 part B step 7 | The S09 task card, short plan and requirement check apply to both calls | 26 | TODO | |
| S05-093 | S05 part B step 7 | Send only facts whose decides value names a chosen node | 26 | TODO | |
| S05-094 | S05 part B step 7 | When a template matched (S04) skip the first call and ask only for the differences | 26 | TODO | |
| S05-095 | S05 part B risk | New rules are errors only for specs with a target field and warnings for older specs | 25 | TODO | |
| S05-096 | S05 part B open question | Decide override of a remaining block: yes when interactive, never headless, never for the approval rule | 26 | TODO | |
| S05-097 | S05 part B order | Ship step 1 first, then L0-17 with name correction, then 2 and rest of 3, then 5, 6, 4 and 7 | 12 | TODO | |
| S05-098 | S05 tests | L1 intent with a first 3 runs gate fails lint; L2 with the same gate passes | 25 | TODO | |
| S05-099 | S05 tests | The demo spec fails with L0-10, L0-12, L0-13, L0-14 and L0-15; keep it as a regression file with the personal email replaced | 25 | TODO | |
| S05-100 | S05 tests typescript | The demo intent gives a valid design in TypeScript with the same blocks | 17 | TODO | |
| S05-101 | S05 tests python | The demo intent gives a valid design in Python with the same blocks | 17 | TODO | |
| S05-102 | S05 tests n8n | The demo intent gives a valid design in n8n with the same blocks | 19 | TODO | |
| S05-103 | S05 tests crewai | The demo intent gives a valid design in CrewAI with the same blocks | 20 | TODO | |
| S05-104 | S05 tests langgraph | The demo intent gives a valid design in LangGraph with the same blocks | 21 | TODO | |
| S05-105 | S05 tests agent-sdk | The demo intent gives a valid design in Agent SDK with the same blocks | 22 | TODO | |
| S05-106 | S05 tests | A block marked not yet for CrewAI is refused for CrewAI and accepted for n8n | 25 | TODO | |
| S05-107 | S05 tests | A 700-character summary makes no second model call | 25 | TODO | |
| S05-108 | S05 tests | A patch that breaks the spec leaves the old spec unchanged | 25 | TODO | |
| S05-109 | S05 tests | A finding with invented evidence is dropped | 26 | TODO | |
| S05-110 | S05 tests typescript | Every spec CheckSpec accepts also compiles for TypeScript, run with all example designs | 17 | TODO | |
| S05-111 | S05 tests python | Every spec CheckSpec accepts also compiles for Python, run with all example designs | 17 | TODO | |
| S05-112 | S05 tests n8n | Every spec CheckSpec accepts also compiles for n8n, run with all example designs | 19 | TODO | |
| S05-113 | S05 tests crewai | Every spec CheckSpec accepts also compiles for CrewAI, run with all example designs | 20 | TODO | |
| S05-114 | S05 tests langgraph | Every spec CheckSpec accepts also compiles for LangGraph, run with all example designs | 21 | TODO | |
| S05-115 | S05 tests agent-sdk | Every spec CheckSpec accepts also compiles for Agent SDK, run with all example designs | 22 | TODO | |
| S05-116 | S05 tests | digest used by three steps becomes Digest everywhere without a model call | 8 | DONE | tests/internal/services/design TestNormalizeSchemaNamesRenamesTheKeyAndEveryUse (digest in three steps), TestRunDesignCorrectsSchemaNamesWithoutAnotherModelCall |
| S05-117 | S05 tests | digest together with Digest is reported | 8 | DONE | tests/internal/services/design TestNormalizeSchemaNamesReportsTwoNamesThatWouldBecomeEqual |
| S05-118 | S05 tests | Three wrong parts give three problems at once | 8 | DONE | tests/internal/services/build TestCheckSpecReportsEveryProblemOfTheTypeScriptTargetInAFixedOrder |
| S05-119 | S05 tests | on_fail tell the owner fails lint, not the build | 8 | DONE | tests/internal/app TestTheWiredAppLintsWithTheRealBuildCheckOfTheChosenFramework (tell the owner); tests/internal/services/build TestEveryTargetRefusesAnOnFailTextWithoutAKnownForm |
| S05-120 | S05 tests | repair_spec refuses to remove the approval | 26 | TODO | |
| S05-121 | S05 tests | repair_spec refuses to change the recipient | 26 | TODO | |
| S05-122 | S05 tests | repair_spec refuses to accept a path | 26 | TODO | |
| S05-123 | S05 tests | Answering no to a repair changes no file | 26 | TODO | |
| S05-124 | S05 tests | After a repair of one step the code of the other steps is the same file as before | 26 | TODO | |
| S05-125 | S05 tests | Text test finds no forge update and no edit spec.yaml in FORGE.md, the system prompt and the tool texts | 26 | TODO | |
| S05-126 | S05 tests | A blocked design is never recommended | 26 | TODO | |
| S05-127 | S05 tests | An override of a block is recorded with its reason | 26 | TODO | |
| S05-128 | S05 done when | The demo request gives one design that passes lint with at most one patch round | 25 | TODO | |
| S05-129 | S05 done when | No design can be weaker than the signed approval level | 25 | TODO | |
| S05-130 | S05 done when | Every rule above has one failing and one passing example | 25 | TODO | |
| S05-131 | S05 done when | No design that passed lint is refused by the builder | 8 | DONE | tests/internal/services/build TestLintAndBuildAgreeOnChangedDesigns (in tests/internal/app), TestCheckSpecAcceptsExactlyTheSpecsEveryTargetCompiles; older designs: tests/e2e TestAnOldProjectWithARecordSchemaBuildsAndReinstallsWithTheRealBinary |
| S05-132 | S05 done when | A small design error is repaired with one yes and without a new design | 26 | TODO | |
| S06-001 | S06 part A how it works 1 | Before details are written Forge runs the whole chain once with sample data so broken connections show in the first minute | 18 | TODO | |
| S06-002 | S06 part A how it works 2 | After each finished step the whole chain is run again | 18 | TODO | |
| S06-003 | S06 part A how it works 3 | At the end Forge runs a fixed list of tests and causes some failures on purpose | 18 | TODO | |
| S06-004 | S06 part A how it works 4 | Forge runs the user's product in the user's framework, not a TypeScript copy | 18 | TODO | |
| S06-005 | S06 part A how it works 5 | No real email is sent in these tests | 18 | TODO | |
| S06-006 | S06 part A proof sheet | Proof sheet header names the product tested and the framework steps that ran (for example 2 AI steps ran in CrewAI) | 18 | TODO | |
| S06-007 | S06 part A proof sheet | Proof sheet row: full run with sample news passed | 18 | TODO | |
| S06-008 | S06 part A proof sheet | Proof sheet row: same news again passed with nothing sent twice | 18 | TODO | |
| S06-009 | S06 part A proof sheet | Proof sheet row: news site down passed with failure logged and nothing sent | 18 | TODO | |
| S06-010 | S06 part A proof sheet | Proof sheet row: email refused passed with failure logged once | 18 | TODO | |
| S06-011 | S06 part A proof sheet | Proof sheet row: user rejects the email passed with nothing sent | 18 | TODO | |
| S06-012 | S06 part A proof sheet | Proof sheet row: 24 hours passed with 24 of 24 | 18 | TODO | |
| S06-013 | S06 part A proof sheet | Proof sheet row: one real email to the user shows not done yet and says send one test | 18 | TODO | |
| S06-014 | S06 part A proof sheet | A test that did not run says not done and is never shown as passed | 18 | TODO | |
| S06-015 | S06 part A what you will see | A failed simulation says Failed 0 of 24 runs worked and names the first problem step and cause | 3 | DONE | tests/internal/cli/simulatecommands/simulate_command_honest_test.go TestSimulateCommandShowsZeroOfTwentyFourAndTheHarnessExitCode; tests/internal/services/simulate/simulation_honest_test.go TestSimulatePhaseErrorNamesTheFirstProblem |
| S06-016 | S06 part A what you will see | An approved email is exactly the email that is sent | 14 | DONE | internal/assets/conformance/runtime_cases/approval-holds-the-payload-the-send-will-use-with-its-hash.json, approval-with-a-different-send-payload-is-refused.json, approval-refuses-a-later-known-send-input.json, approval-covers-two-sequential-writes.json; runners internal/assets/typescript/tests/runtime_cases/runtime_cases.test.ts and internal/assets/python/tests/test_runtime_cases.py; test-runtime pass (TS 1012, Python 300) |
| S06-017 | S06 part A unchanged | A real email needs the user's clear yes and goes only to the user | 18 | TODO | |
| S06-018 | S06 part A unchanged | Forge does not test speed or heavy use | 18 | TODO | |
| S06-019 | S06 part B correction | A new check step passes its first build without a person writing files by hand (named, path and empty bad-examples cases all handled) | 15 | TODO | |
| S06-020 | S06 part B correction | notifyFailure works only when the notify setting names a connector; a line of logs answer must map to a log target | 14 | DONE | internal/assets/conformance/runtime_cases/log-target-writes-one-line.json; tests/internal/services/build/runtime_rendered_cases_test.go TestSharedRuntimeCasesRunInRenderedProducts |
| S06-021 | S06 part B part 1 | Fix each runtime fault in both the TypeScript and Python runtimes in the same change | 14 | DONE | internal/assets/conformance/runtime_cases/index.json 72 shared cases read by both runners: typescript node --test tests/runtime_cases/runtime_cases.test.ts pass 75; python pytest tests/test_runtime_cases.py pass 226; TestSharedRuntimeCasesRunInRenderedProducts |
| S06-022 | S06 part B part 1 | Write cases once as shared JSON files (small workflow, input, expected result) read by both TypeScript and Python tests | 14 | DONE | internal/assets/conformance/runtime_cases/index.json 72 shared JSON cases with workflow, answers, runs expected; both TypeScript and Python runners read every file (test_runtime_cases.py and runtime_cases.test.ts) |
| S06-023 | S06 part B part 1 | n8n gets the same behaviour from the S02 writers | 19 | TODO | |
| S06-024 | S06 part B part 1 step 1 | Trigger returns fired_at, run_id, run_date (workflow time zone), window_start and window_end | 14 | DONE | tests/internal/assets/trigger_output_schema_test.go TestTriggerOutputSchemaIsPublishedWithTheFiveFields; shared cases trigger_* in internal/assets/conformance/runtime_cases; TS/Python trigger_window tests |
| S06-025 | S06 part B part 1 step 1 | Window starts at the end of the last successful run, or at fired_at minus one interval on the first run | 14 | DONE | shared cases trigger-window-* (first run, after failed/good run, midnight, DST, cron); internal/assets/typescript/runtime/trigger_window.test.ts and internal/assets/python/tests/test_runtime_cases.py |
| S06-026 | S06 part B part 1 step 1 | Publish a fixed TriggerOutput schema that lint rule L0-15 checks against | 14 | DONE | tests/internal/assets/trigger_output_schema_test.go TestTriggerOutputSchemaIsPublishedWithTheFiveFields, TestRuntimeTriggerOutputSchemaMatchesThePublishedSchema; internal/assets/schemas/trigger_output.schema.json |
| S06-027 | S06 part B part 1 step 1 | Validate each step's output against its schema at run time so a wrong shape fails at its source | 14 | DONE | shared output shape cases in internal/assets/conformance/runtime_cases/output-shape-*.json; internal/assets/typescript/project/src/forge/output_shape.ts and python output_shape.py; TestSharedRuntimeCasesRunInRenderedProducts |
| S06-028 | S06 part B part 1 step 2 | The generated trigger test compares with the schema, not a copy of the code's behaviour | 14 | DONE | tests/internal/services/build/runtime_rendered_cases_test.go TestGeneratedTriggerTestRefusesADriftedTriggerOutputSchema, TestGeneratedTriggerTestRefusesADriftedTriggerValue |
| S06-029 | S06 part B part 1 step 3 | Handle route(x) failure routes for every step kind | 14 | DONE | shared cases route-action-read/write/agent/branch/llm/map/store/transform/wait/check and route-only-successor-runs-on-success-and-failure.json in both runtimes; tests/internal/services/build/runtime_fixes_lint_test.go |
| S06-030 | S06 part B part 1 step 3 | On error save error_code, message and failed_node as the failed step's error output and open only the edge to x | 14 | DONE | shared case route-action-read-failure-runs-only-the-failure-step.json asserts outputs_contain.under_test error_code/message/failed_node and output hashes; TS/Python run_workflow |
| S06-031 | S06 part B part 1 step 3 | On success never open the failure edge | 14 | DONE | shared case route-success-never-runs-the-failure-step.json; route-only-successor-runs-on-success-and-failure.json |
| S06-032 | S06 part B part 1 step 3 | The run still ends as failed after the failure step with the first error as the reason | 14 | DONE | shared cases route-failure-step-fails-too-keeps-the-first-error.json, resume-after-kill-inside-a-routed-failure-step-stays-failed.json |
| S06-033 | S06 part B part 1 step 4 | A binding ending in question mark gives null when the field is absent; all others still fail | 14 | DONE | shared cases optional-binding-absent-field-gives-null.json, optional-binding-null-field-gives-null.json, normal-binding-absent-field-still-fails.json; tests/internal/services/build/runtime_fixes_lint_test.go TestBindingPatternsKnowTheOptionalMarker, TestOptionalBindingReachesTheNodeDefinitions; bindings_rule_optional_test.go |
| S06-034 | S06 part B part 1 step 5 | Answers like line of logs become the built-in target log: that writes one line to logs/failures.log | 14 | DONE | shared cases log-target-writes-one-line.json, log-target-hides-a-secret-in-the-message.json, log-target-two-processes-write-two-whole-lines.json, log-target-replaying-a-failed-run-adds-one-line.json; TS/Python failure_log |
| S06-035 | S06 part B part 1 step 5 | Intake (S03) maps the words to the log target | 24 | TODO | |
| S06-036 | S06 part B part 1 step 6 | Save each step output in runs/<run-id>/outputs/<node>.json | 14 | DONE | shared cases step output files and hashes in internal/assets/conformance/runtime_cases; internal/assets/typescript/project/src/forge/step_outputs.ts and python step_outputs.py; TestSharedRuntimeCasesRunInRenderedProducts |
| S06-037 | S06 part B part 1 step 6 | A resumed run loads finished steps and continues after them; a step reruns only when its output file is missing | 14 | DONE | shared cases resume-after-kill-*; internal/assets/python/tests/test_runtime_cases.py and TS runtime_cases.test.ts; resume-after-kill-inside-a-routed-failure-step-stays-failed.json |
| S06-038 | S06 part B part 1 step 6 | Check a hash of the output file so an edited file is refused | 14 | DONE | shared cases output_file_edited/refused in runtime_cases; tests/internal/services/build/runtime_rendered_cases_test.go |
| S06-039 | S06 part B part 1 step 7 | Save the approval payload with a SHA-256 hash | 14 | DONE | shared case approval-holds-the-payload-the-send-will-use-with-its-hash.json; TS/Python approval_payload.ts/py |
| S06-040 | S06 part B part 1 step 7 | The sending step must use the same payload; if the hash differs stop with approval_mismatch | 14 | DONE | shared cases approval-with-a-different-send-payload-is-refused.json, approval-refuses-a-later-known-send-input.json, approval-with-an-edited-payload-is-refused-and-nothing-is-sent.json, approval-covers-two-sequential-writes.json |
| S06-041 | S06 part B part 1 | Update runtime/, project/src/forge/, the Python runtime, their tests and golden files together; make test-runtime covers them | 14 | DONE | make test-runtime pass (TS 1012 pass, Python 300 passed); golden typescript updated only for changed runtime; pytest tests/test_runtime_cases.py; TestSharedRuntimeCasesRunInRenderedProducts |
| S06-042 | S06 part B part 2 | Add fourth built-in check runs_succeed: every planned run without an injected fault must succeed | 3 | DONE | internal/assets/typescript/runtime/sim/run_simulation_honest.test.ts 'one failed planned run among 24 still fails the simulation', 'failures only in runs with injected faults still complete with exit 0'; tests/internal/services/simulate/simulation_honest_test.go TestSimulateCompletedLabelWithAFailedPlannedRunStillFailsRunsSucceed |
| S06-043 | S06 part B part 2 | A run waiting for approval is counted separately; in simulation decideApproval answers so waiting is also a failure | 3 | DONE | internal/assets/typescript/runtime/sim/run_simulation_honest.test.ts 'an unanswered approval is counted apart and the simulation exits 4', 'an approved approval is not counted as waiting'; tests/internal/services/simulate/simulation_honest_test.go TestSimulateManyFailureReasonsAreCutAndApprovalsAreCounted |
| S06-044 | S06 part B part 2 | Write status failed when runs_succeed fails | 3 | DONE | internal/assets/typescript/runtime/sim/run_simulation_honest.test.ts 'a workflow whose steps always fail exits 4 with status failed' |
| S06-045 | S06 part B part 2 | Generated project returns new exit code 4 for ran but runs failed | 3 | DONE | internal/assets/typescript/runtime/sim/run_simulation_honest.test.ts 'a workflow whose steps always fail exits 4 with status failed' |
| S06-046 | S06 part B part 2 | Map exit code 4 to a normal failure in describeSimulationHarnessProblem while exit 1 stays aborted; update both sides in one change | 3 | DONE | tests/internal/services/simulate/simulation_honest_test.go TestSimulatePhaseExitFourIsANormalPhaseFailure, TestSimulateExitCodesOneTwoAndOthersKeepTheirMeaning |
| S06-047 | S06 part B part 2 | Put the first failure in the message: step, error code and text | 3 | DONE | internal/assets/typescript/runtime/sim/run_simulation_honest.test.ts 'a reported step failure gives the failure its step, code and text'; tests/internal/services/simulate/simulation_honest_test.go TestSimulateExitFourWithMatchingSummaryFailsRunsSucceedAndNamesTheFirstProblem |
| S06-048 | S06 part B part 2 | Group equal failures such as 24 runs failed for the same reason | 3 | DONE | tests/internal/services/simulate/simulation_honest_test.go TestSimulateTwoFailureReasonsGiveTwoGroups |
| S06-049 | S06 part B part 3 | After compiling and before the builder writes anything create example data for each step from its schema | 18 | TODO | |
| S06-050 | S06 part B part 3 | For known blocks use the example shipped with the block | 18 | TODO | |
| S06-051 | S06 part B part 3 | Run the workflow once with stub steps returning the examples, testing only bindings, edges, routes and approval, at no token cost | 18 | TODO | |
| S06-052 | S06 part B part 3 | If it fails return to design with the exact finding and do not start the builder | 18 | TODO | |
| S06-053 | S06 part B part 3 | Then build steps and after each one run the whole workflow again with the real step in place | 18 | TODO | |
| S06-054 | S06 part B part 4 | Generate check examples instead of leaving inputs null | 15 | TODO | |
| S06-055 | S06 part B part 4 | Good example is the previous step's example run through the steps in between | 15 | TODO | |
| S06-056 | S06 part B part 4 | Go generates bad examples changing one thing per rule: remove required field, empty a list, wrong recipient, old date | 15 | TODO | |
| S06-057 | S06 part B part 4 | One small model call may propose more bad examples as a change to the good example | 15 | TODO | |
| S06-058 | S06 part B part 4 | Mark generated files with origin generated and never overwrite a file a person changed | 15 | TODO | |
| S06-059 | S06 part B part 4 | Validate every good example against the schema before use | 15 | TODO | |
| S06-060 | S06 part B part 4 | A model must not write both a check and its only examples; at least one bad example comes from Go | 15 | TODO | |
| S06-061 | S06 part B part 5 | Add proof_service.go in internal/services/simulate with one list of scenarios used by all frameworks | 18 | TODO | |
| S06-062 | S06 part B part 5 | Define the ProductRunner interface with RunOnce(ctx, scenario) returning ProofOutcome | 18 | TODO | |
| S06-063 | S06 part B part 5 runner | Node runner for typescript and agent-sdk runs node src/main.ts --proof <case> | 18 | TODO | |
| S06-064 | S06 part B part 5 runner | Python runner for python, crewai and langgraph runs main.py --proof <case> in the product's own environment | 18 | TODO | |
| S06-065 | S06 part B part 5 runner | n8n runner uses the S02 test copy and import | 19 | TODO | |
| S06-066 | S06 part B part 5 | Python --proof mode uses run_once in entrypoint.py with outside clock, connector factory and model client | 18 | TODO | |
| S06-067 | S06 part B part 5 | Give every product the same local test servers for news and model answers | 18 | TODO | |
| S06-068 | S06 part B part 5 | The real framework package must run; replace only news, model answer and send, never CrewAI, LangGraph or the Agent SDK | 18 | TODO | |
| S06-069 | S06 part B part 5 | Each run reports framework and framework_steps and the S01 validator checks them | 18 | TODO | |
| S06-070 | S06 part B part 5 | If the framework package is not installed the sheet says not done: <framework> is not installed | 18 | TODO | |
| S06-071 | S06 part B part 5 crewai | CrewAI also proves expected agents ran and used tokens are above 0 | 20 | TODO | |
| S06-072 | S06 part B part 5 langgraph | LangGraph also proves the graph took the expected branch and continued after approval without rerunning old steps | 21 | TODO | |
| S06-073 | S06 part B part 5 agent-sdk | Agent SDK also proves the agent used only its allowed tools and stopped at its limit | 22 | TODO | |
| S06-074 | S06 part B part 5 n8n | n8n also proves the file imports and no node has an empty setting | 19 | TODO | |
| S06-075 | S06 part B scenario | Full run: every step ran, one output captured, content came from the sample input | 18 | TODO | |
| S06-076 | S06 part B scenario | Second run with same input: no item repeated; if nothing new the agreed rule applies | 18 | TODO | |
| S06-077 | S06 part B scenario | Input empty: nothing sent or a nothing new message as agreed | 18 | TODO | |
| S06-078 | S06 part B scenario | Source fails: failure logged once and nothing sent | 18 | TODO | |
| S06-079 | S06 part B scenario | Output refused: failure logged once and no second send | 18 | TODO | |
| S06-080 | S06 part B scenario | Approval rejected or timed out: nothing is sent | 18 | TODO | |
| S06-081 | S06 part B scenario | 24 hours: expected number of runs | 18 | TODO | |
| S06-082 | S06 part B part 5 | S03 adds what happens when nothing is new as a shown assumption with default send nothing | 24 | TODO | |
| S06-083 | S06 part B part 5 n8n | n8n 24-hour case checks the schedule with internal/cron and runs the workflow twice not 24 times; the proof sheet says so | 19 | TODO | |
| S06-084 | S06 part B part 5 | The one real test: ask first, name recipient and account, send once, record the result; never in headless mode | 18 | TODO | |
| S06-085 | S06 part B order | Build order: Part 2, Part 1, Part 4, Part 3, Part 5 | 3 | TODO | |
| S06-086 | S06 part B risk | Saved step outputs stay in .forge outside git and follow the S08 cleanup rule | 14 | TODO | |
| S06-087 | S06 part B open question | Decide: if nothing new in an hour send no email; suggested answer yes send nothing | 18 | TODO | |
| S06-088 | S06 tests | The demo spec fails in Part 3 with fetch_news named and zero builder calls | 18 | TODO | |
| S06-089 | S06 tests | A workflow whose steps always fail gives exit 4, 0 of 24 and a failed phase | 3 | DONE | internal/assets/typescript/runtime/sim/run_simulation_honest.test.ts 'a workflow whose steps always fail exits 4 with status failed', 'the printed line of a failed simulation says 0 of 24 runs worked'; tests/internal/services/simulate/simulation_honest_test.go TestSimulatePhaseExitFourIsANormalPhaseFailure |
| S06-090 | S06 tests | Every scenario gives the same result in the Node and the Python runner | 18 | TODO | |
| S06-091 | S06 tests | A CrewAI product whose AI step does not call CrewAI fails the proof | 20 | TODO | |
| S06-092 | S06 tests | Approve, change the saved payload, resume gives approval_mismatch | 14 | DONE | shared cases approval-with-a-different-send-payload-is-refused.json, approval-with-an-edited-payload-is-refused-and-nothing-is-sent.json; validation probe approval_mismatch |
| S06-093 | S06 tests | After approval the news step is not called again | 14 | DONE | shared cases resume-after-approval-does-not-fetch-the-news-again, resume-after-kill-*; both runtimes |
| S06-094 | S06 tests | Success of send_email never runs log_failure | 14 | DONE | shared case route-success-never-runs-the-failure-step.json; route-only-successor-runs-on-success-and-failure.json |
| S06-095 | S06 tests | Failure of send_email runs log_failure exactly once | 14 | DONE | shared case route-action-read-failure-runs-only-the-failure-step.json run log_failure exactly once; route-failure-step-fails-too-keeps-the-first-error.json |
| S06-096 | S06 tests | A check step with generated examples passes its first build with a correct body | 15 | TODO | |
| S06-097 | S06 tests | A check step with generated examples fails with a body that always says yes | 15 | TODO | |
| S06-098 | S06 done when typescript | Demo workflow passes every proof sheet row except the real email in TypeScript | 18 | TODO | |
| S06-099 | S06 done when python | Demo workflow passes every proof sheet row except the real email in Python | 18 | TODO | |
| S06-100 | S06 done when n8n | Demo workflow passes every proof sheet row except the real email in n8n | 19 | TODO | |
| S06-101 | S06 done when crewai | Demo workflow passes every proof sheet row except the real email in CrewAI | 20 | TODO | |
| S06-102 | S06 done when langgraph | Demo workflow passes every proof sheet row except the real email in LangGraph | 21 | TODO | |
| S06-103 | S06 done when agent-sdk | Demo workflow passes every proof sheet row except the real email in Agent SDK | 22 | TODO | |
| S06-104 | S06 done when | No phase reports success when a planned run failed | 3 | DONE | tests/internal/services/simulate/simulation_honest_test.go TestSimulateCompletedLabelWithAFailedPlannedRunStillFailsRunsSucceed; internal/assets/typescript/runtime/sim/run_simulation_honest.test.ts 'a simulation in which no run worked fails even when every failure had a fault' |
| S06-105 | S06 done when | A new check step needs no hand-written file | 15 | TODO | |
| S07-001 | S07 part A how it works 1 | The model gets one small task, a sample input, a sample output and the tests | 30 | TODO | |
| S07-002 | S07 part A how it works 2 | The model writes in the framework's language: Python for Python, CrewAI and LangGraph; TypeScript for TypeScript and Agent SDK | 30 | TODO | |
| S07-003 | S07 part A how it works 3 | When a test fails Forge first diagnoses whether code, test, design or computer setup is wrong | 30 | TODO | |
| S07-004 | S07 part A how it works 4 | Forge repairs the diagnosed part at most twice | 30 | TODO | |
| S07-005 | S07 part A how it works 5 | If it still fails Forge tells the user the reason or asks to use a stronger model | 30 | TODO | |
| S07-006 | S07 part A who does what | Forge, not AI, connects the steps | 30 | TODO | |
| S07-007 | S07 part A who does what | Reading news, filtering and sending use ready blocks with no AI | 30 | TODO | |
| S07-008 | S07 part A who does what | AI writes the email text, with an example | 30 | TODO | |
| S07-009 | S07 part A who does what | For unusual logic AI writes one small function | 30 | TODO | |
| S07-010 | S07 part A who does what | Forge diagnoses why a test failed first, AI second | 30 | TODO | |
| S07-011 | S07 part A example | Failure output names the step, the cause, the evidence and the repair; AI is not called again when the test was wrong | 30 | TODO | |
| S07-012 | S07 part A what you will see | Fewer stopped builds and a clear reason when one stops | 30 | TODO | |
| S07-013 | S07 part A what you will see | Optionally one model for questions and another for design; one model for all stays the default | 30 | TODO | |
| S07-014 | S07 part A what you will see | After two failed tries Forge asks whether to use the stronger model for this one step and always asks first | 30 | TODO | |
| S07-015 | S07 part A unchanged | Forge does not train models | 30 | TODO | |
| S07-016 | S07 part B step 1 | Builder writes directly in the product's language with no translation | 30 | TODO | |
| S07-017 | S07 part B step 1 typescript agent-sdk | For typescript and agent-sdk the model writes one TypeScript function (agent step: only instructions) and gets the TypeScript helper list | 30 | TODO | |
| S07-018 | S07 part B step 1 python langgraph | For python and langgraph the model writes one Python function and gets internal/assets/python/node_context_api.txt | 30 | TODO | |
| S07-019 | S07 part B step 1 crewai | For crewai the model writes one Python function (agent: only role, goal and task text) with the same context file | 30 | TODO | |
| S07-020 | S07 part B step 1 n8n | For n8n the model writes settings and prompt texts, code only for code.custom, and gets the block form | 30 | TODO | |
| S07-021 | S07 part B step 1 | Do not ask a small model to write CrewAI, LangGraph or Agent SDK wiring; Forge's S02 writers create it | 30 | TODO | |
| S07-022 | S07 part B step 1 | BuildNodePrompt gets input_example, the example of the step's real input (S06 Part 4) | 30 | TODO | |
| S07-023 | S07 part B step 1 | BuildNodePrompt gets output_example, one valid output | 30 | TODO | |
| S07-024 | S07 part B step 1 | BuildNodePrompt gets allowed_imports, the exact imports and helper functions | 30 | TODO | |
| S07-025 | S07 part B step 1 | BuildNodePrompt gets tests, the names of the checks the code must pass | 30 | TODO | |
| S07-026 | S07 part B step 1 | Set the builder's tools to none for normal steps; keep Read only for repair of an existing project | 30 | TODO | |
| S07-027 | S07 part B step 2 | Do not weaken the rule that hides .forge/judge/ for roles that keep Glob and Grep | 30 | TODO | |
| S07-028 | S07 part B step 2 | A search starting above a denied folder is allowed and denied results are removed before the model sees them | 30 | TODO | |
| S07-029 | S07 part B step 2 | Check whether the Agent SDK lets a hook replace a built-in tool's result or input | 30 | TODO | |
| S07-030 | S07 part B step 2 | If no hook is possible provide Forge's own list_files and search_files as the chat agent has | 30 | TODO | |
| S07-031 | S07 part B step 2 | If neither can be proven safe keep the denial and improve its text to suggest searching src/, prompts/, tests/ | 30 | TODO | |
| S07-032 | S07 part B step 2 | A test proves a file name and file content from .forge/judge/ never appear in a result | 30 | TODO | |
| S07-033 | S07 part B step 3 | Add failure_cause.go in internal/services/build, shared later by verify; the first matching rule wins | 30 | TODO | |
| S07-034 | S07 part B step 3 | Cause rule: example missing, inputs null or invalid for its schema gives cause test and Forge regenerates it | 30 | TODO | |
| S07-035 | S07 part B step 3 | Cause rule: missing_input where the source schema does not require the field gives cause spec fixed by repair_spec (S05 step 6) | 30 | TODO | |
| S07-036 | S07 part B step 3 | Cause rule: the same failure with the stub step gives cause template and stops as a Forge bug | 30 | TODO | |
| S07-037 | S07 part B step 3 | Cause rule: test input breaks the step's own input schema gives cause test and Forge fixes the generator | 30 | TODO | |
| S07-038 | S07 part B step 3 | Cause rule: type error, exception or wrong value in new code gives cause code fixed by the builder | 30 | TODO | |
| S07-039 | S07 part B step 3 | Cause rule: wrong Python or Node version, package or framework missing gives cause environment; stop and say what to install using the S11 setup check; never change code | 30 | TODO | |
| S07-040 | S07 part B step 3 | Cause rule: process could not start, timeout or network gives cause environment; retry once then stop | 30 | TODO | |
| S07-041 | S07 part B step 3 | Cause rule: none of these gives cause unknown; one small model call choosing only from the list | 30 | TODO | |
| S07-042 | S07 part B step 3 | Add FailureDiagnosis type with cause, node_id, evidence (shortest deciding line) and fix | 30 | TODO | |
| S07-043 | S07 part B step 3 | stopUnlessL1Passed becomes repairUntilL1Passed: diagnose, repair the right part, test again | 30 | TODO | |
| S07-044 | S07 part B step 3 | At most 2 repairs per step and 6 per build | 30 | TODO | |
| S07-045 | S07 part B step 3 | Stop early when the same failure returns unchanged | 30 | TODO | |
| S07-046 | S07 part B step 3 | Only code failures go to the builder | 30 | TODO | |
| S07-047 | S07 part B step 3 | A spec repair that changes a signed promise needs the user's yes | 30 | TODO | |
| S07-048 | S07 part B step 4 | Make the test helper randomText and sampleText in node_test_kit.ts respect format (date, date-time, uri, email) | 12 | TODO | |
| S07-049 | S07 part B step 4 | validateAgainstSchema respects format | 12 | TODO | |
| S07-050 | S07 part B step 4 | Put value rules in one JSON file read by both the TypeScript and the new Python test helper | 12 | TODO | |
| S07-051 | S07 part B step 4 | The new Python test helper respects format as well | 12 | TODO | |
| S07-052 | S07 part B step 4 | Lint warning with suggested fix for a field named like *_at, *_date, url or email without a format | 12 | TODO | |
| S07-053 | S07 part B step 4 | Keep tests with bad values only where the step promises to reject them | 12 | TODO | |
| S07-054 | S07 part B step 5 | Extend node_body.schema.json with optional problems list (kind missing_file, unclear_rule, impossible_input, other; detail) | 30 | TODO | |
| S07-055 | S07 part B step 5 | missing_file and impossible_input start a diagnosis at once before tests run | 30 | TODO | |
| S07-056 | S07 part B step 5 | The model's word is a hint: Forge checks whether the file is really missing | 30 | TODO | |
| S07-057 | S07 part B step 5 | Go detects an empty catch in TypeScript | 30 | TODO | |
| S07-058 | S07 part B step 5 | Go detects except pass or a bare except in Python | 30 | TODO | |
| S07-059 | S07 part B step 5 | Go detects code that returns a normal value from an error without a matching spec rule | 30 | TODO | |
| S07-060 | S07 part B step 5 | Send hiding code back once with the line number and report it in the result if it stays | 30 | TODO | |
| S07-061 | S07 part B step 6 | Add models block to .forge/config.json with default, design, build, review and stronger | 30 | TODO | |
| S07-062 | S07 part B step 6 | A blank value means default; forge login still asks one question; others set in chat or file | 30 | TODO | |
| S07-063 | S07 part B step 6 | Change loginModelProfileService to look up the job of each profile before using the login model | 30 | TODO | |
| S07-064 | S07 part B step 6 | stronger is used only after two failed repairs and only after a yes; headless runs use it only with an explicit setting | 30 | TODO | |
| S07-065 | S07 part B step 6 | Everything still goes through the user's own OpenRouter key (ADR 0008) | 30 | TODO | |
| S07-066 | S07 part B step 6 | Start message shows Reviews: Codex when the codex program is installed and reviews and fact checks go to it | 30 | TODO | |
| S07-067 | S07 part B step 7 | Every Forge prompt has one task per call, the task being the first and the last line | 30 | TODO | |
| S07-068 | S07 part B step 7 | Every prompt has one full correct example taken from a tested fixture | 30 | TODO | |
| S07-069 | S07 part B step 7 | Prompts use closed lists in place of free text | 30 | TODO | |
| S07-070 | S07 part B step 7 | Stable text goes first and changing data last so caching works | 30 | TODO | |
| S07-071 | S07 part B step 7 | Size limit per job: intake 4000 tokens, builder 6000, design 15000 | 30 | TODO | |
| S07-072 | S07 part B step 7 | Over the limit Forge drops the least important block and logs it; never cuts JSON in the middle | 30 | TODO | |
| S07-073 | S07 part B step 7 | Answers stay under about 1500 tokens; larger ones are split | 30 | TODO | |
| S07-074 | S07 part B step 7 | A wrong-shaped answer is sent back with only the wrong field and the reason | 30 | TODO | |
| S07-075 | S07 part B step 7 | One test builds each prompt and checks these rules | 30 | TODO | |
| S07-076 | S07 part B step 7 | Size limits are starting values tuned with the S08 bench | 30 | TODO | |
| S07-077 | S07 part B order | Build order: steps 1, 3, 4, 5, then 6, 7, 2 | 30 | TODO | |
| S07-078 | S07 part B risk | Repair loop limits are hard and each repair is an event with its cost | 30 | TODO | |
| S07-079 | S07 part B open question | Decide whether Forge names a stronger model; suggested answer only models that passed the S08 bench | 30 | TODO | |
| S07-080 | S07 tests | Each row of the cause table has one test using a real demo failure text where one exists | 30 | TODO | |
| S07-081 | S07 tests | A missing example is regenerated with zero builder calls | 30 | TODO | |
| S07-082 | S07 tests | The same failure twice in a row stops the loop | 30 | TODO | |
| S07-083 | S07 tests | A blank models.design uses the default model | 30 | TODO | |
| S07-084 | S07 tests | Old config files without models load unchanged | 30 | TODO | |
| S07-085 | S07 tests | The stronger model is never called without a recorded yes | 30 | TODO | |
| S07-086 | S07 tests | catch {} and except pass in a step body are sent back once | 30 | TODO | |
| S07-087 | S07 tests | A missing CrewAI package gives an environment failure and zero builder calls | 30 | TODO | |
| S07-088 | S07 tests typescript | The TypeScript builder prompt names one language only | 30 | TODO | |
| S07-089 | S07 tests python | The Python builder prompt names one language only | 30 | TODO | |
| S07-090 | S07 tests n8n | The n8n builder prompt names one language only | 30 | TODO | |
| S07-091 | S07 tests crewai | The CrewAI builder prompt names one language only | 30 | TODO | |
| S07-092 | S07 tests langgraph | The LangGraph builder prompt names one language only | 30 | TODO | |
| S07-093 | S07 tests agent-sdk | The Agent SDK builder prompt names one language only | 30 | TODO | |
| S07-094 | S07 done when | The demo build has 0 denied tool calls | 30 | TODO | |
| S07-095 | S07 done when | At least 80 percent of failed steps in the bench are repaired without a person | 30 | TODO | |
| S07-096 | S07 done when | No prompt is over its size limit | 30 | TODO | |
| S08-001 | S08 section 1 step 1 | Fetch model prices from OpenRouter public list at login, refresh weekly, save id/input/output/cache prices with date in ~/.forge/cache/model_prices.json | 1 | DONE | tests/internal/services/shared/model_price_service_test.go TestRefreshModelPricesSavesTheListAndTheLookupFindsIt; tests/internal/services/shared/login_service_model_prices_test.go TestLoginRefreshesTheModelPricesAfterAnAcceptedKey; tests/internal/adapters/openrouteradapters/model_price_fetcher_test.go TestFetchModelPricesReadsPerMillionPricesAndSkipsUnusableEntries |
| S08-002 | S08 section 1 step 1 | The price request sends no project data | 1 | DONE | tests/internal/adapters/openrouteradapters/model_price_fetcher_test.go TestFetchModelPricesSendsNoKeyAndNoProjectData |
| S08-003 | S08 section 1 step 2 | Replace cost_usd in Go adapter: PriceUsage with the real model's price | 1 | DONE | tests/internal/services/shared TestRunsAndSpansArePricedWithPriceUsage, TestTheMonthlyProjectionIsPricedWithPriceUsage, TestPriceReportedUsageUsesTheRecordedCostOfHelperCalls |
| S08-004 | S08 section 1 step 2 | Never use the SDK total_cost_usd figure for a non-Claude model | 1 | DONE | tests/internal/services/shared/run_cost_service_test.go TestPriceRunOfANonClaudeModelUsesItsOwnListPrice; tests/internal/adapters/coreadapters/sidecar_core_adapter_pricer_test.go TestRunReturnsThePricedUsage |
| S08-005 | S08 section 1 step 2 | With no price save cost_usd null and cost_source unknown, never 0 | 1 | DONE | tests/internal/adapters/coreadapters/sidecar_core_adapter_pricer_test.go TestRunWritesNullForAnUnknownPrice; tests/internal/services/shared TestRunFinishedWithAnUnknownCostCountsTokensAndStoresNull |
| S08-006 | S08 section 1 step 3 | Compare Forge token counts with OpenRouter's record for test calls; check helper calls, web page reading, first turns, output retries; record finding in spec | 1 | DONE | live comparison of 2026-12-17, written in specs/S08 section 1 step 3 (tokens of all 11 readable calls equal; title call, page read and output retry counted); tests/internal/services/shared/run_cost_service_test.go TestPriceRunCountsHelperModelsAndSubtractsSavedTotals |
| S08-007 | S08 section 1 step 3 | Find why research runs show 2.4 to 3.4 times more cost than their recorded tokens explain | 1 | DONE | Cause found and recomputed from the old runs (total 4.679 USD against 1.587 from tokens; 32 web searches and 53 page reads were not in the tokens), see reviews/slice-01b-validation.md; held by tests/e2e TestHelperCallCostIsExactWhenTheSDKSendsTelemetry and tests/internal/services/shared TestPriceReportedUsageAddsTheHelperCallsOfAnEarlyEnd |
| S08-008 | S08 section 1 step 4 | Save run_cost_usd (this run) and session_cost_usd (session total) on each event | 1 | DONE | tests/internal/services/shared TestPriceRunOfTheDemoResumedSessionSplitsRunAndSessionCost, TestRunFinishedSavesTheSourceOfTheSessionCost |
| S08-009 | S08 section 1 step 4 | Resumed run reports own cost and session total correctly (build total subtracts earlier part, event must too) | 1 | DONE | tests/internal/services/shared TestPriceRunOfTheDemoResumedSessionSplitsRunAndSessionCost, TestStoppedRunAddsItsTokensToTheSavedSessionTotals, TestPriceReportedUsageSubtractsTheSavedSession |
| S08-010 | S08 section 1 step 5 | Codex calls have no price: count calls and tokens and show on their own line | 2 | DONE | tests/internal/commands/cost_command_codex_test.go TestUsageSummaryShowsCodexOnItsOwnLine; tests/internal/services/shared/event_log_service_codex_test.go TestEmitCountsTheTokensOfCodexCallsOnly; reviews/slice-02a-validation-2.md status line "Codex: 15 calls, 307,500 tokens, no price" |
| S08-011 | S08 section 1 usage type | Usage gets CostUSD pointer and CostSource (openrouter_list_price, claude_list_price, unknown); fallback allowed: keep number and use unknown as signal | 1 | DONE | tests/internal/adapters/coreadapters/sidecar_core_adapter_pricer_test.go TestRunReturnsThePricedUsage, TestRunWritesNullForAnUnknownPrice; tests/internal/services/shared TestPriceRunUsesTheReportedCost |
| S08-012 | S08 section 1 legacy | Mark old event files cost_source legacy_sdk and do not mix them with new totals | 1 | DONE | tests/internal/repositories/sharedrepositories TestEventRepositoryReadsAnOldRunCostAsLegacy, TestUpgradeProjectStateMovesTheOldBuildCostToTheLegacyField; tests/internal/cli/sharedcommands TestStatusShowsUnknownAndLegacyBuildCostApart |
| S08-013 | S08 section 1 limits | Spending limits must not treat unknown price as free; use a token limit when price unknown | 1 | DONE | tests/internal/services/monitor TestCheckMonitorsTripsWhenUnknownCostTokensPassTheTokenLimit, TestCheckMonitorsAddsTheKnownShareAndTheUnpricedTokenShare; tests/internal/services/deploy TestEvaluateShipRuleDoesNotTakeAnUnknownCostAsFree |
| S08-014 | S08 section 2 bullet 1 | Send events when they happen; parallel workers share one sink with one writer | 2 | DONE | tests/internal/services/research/research_facet_service_live_events_test.go TestRunFacetsSendsWorkerEventsToTheSinkWhileTheWorkersStillRun; tests/internal/services/shared/event_log_service_live_events_test.go TestEmitFromParallelWorkersGivesUniqueRisingSeqAndDifferentTimes |
| S08-015 | S08 section 2 bullet 2 | Every event gets seq, phase and elapsed_ms; keep old fields; raise event schema version | 2 | DONE | tests/internal/services/shared/event_log_service_live_events_test.go TestEmitWritesVersionTwoWithTheOldFieldsAndTheNewOnes, TestEmitStampsTheTimeSinceTheRunStarted, TestEmitStampsTheCurrentPhase |
| S08-016 | S08 section 2 event types | New event types phase_started and phase_finished (result, time) | 2 | DONE | tests/internal/services/shared/event_emitting_phase_service_test.go TestPhaseServiceEmitsStartedAndFinishedWithTheDuration, TestPhaseServiceEmitsFinishedWithResultFailedWhenThePhaseIsBlocked |
| S08-017 | S08 section 2 event types | New event type progress (label, done, total) for long work | 2 | DONE | tests/internal/services/build/build_service_progress_test.go TestBuildSendsProgressForEveryNode; tests/internal/services/verify/verify_service_progress_test.go TestVerifySendsProgressForItsLayers; tests/internal/services/simulate/simulation_service_progress_test.go TestSimulationSendsProgressAroundTheHarness |
| S08-018 | S08 section 2 event types | New event type model_call for every judge, review and helper call (role, provider, model, tokens, time, result) | 2 | DONE | tests/internal/adapters/judge_adapter_events_test.go TestEveryJudgeKindSendsExactlyOneModelCallPerCall; tests/internal/adapters/judgeadapters/event_emitting_judge_adapter_test.go TestEventEmittingJudgeSendsOneModelCallForASuccessfulCall; tests/internal/services/agent/agent_helper_model_call_test.go TestChatHelperCallsSendOneModelCallEach; tests/internal/adapters/eventadapters/event_types_v2_test.go TestModelCallWithAnUnknownCostHasANullCostNotZero |
| S08-019 | S08 section 2 event types | New event type repair (cause, attempt) | 2 | DONE | tests/internal/services/verify/fix_loop_service_repair_event_test.go TestRunFixLoopSendsOneRepairEventPerTry; tests/internal/services/design/design_service_live_events_test.go TestProposeVariantsSendsARepairEventForABadProposal, TestProposeVariantsSendsARepairEventForALintError; tests/internal/services/monitor/update_service_repair_event_test.go TestUpdateSendsARepairEventForABadProposal; tests/internal/services/adopt/script_inference_model_call_test.go TestInferSpecFromScriptSendsOneRepairEventForTheRepair |
| S08-020 | S08 section 2 event types | New event type waiting_for_user (question id) | 2 | DONE | tests/internal/adapters/prompteradapters/waiting_event_prompter_test.go TestWaitingEventPrompterSendsStartAndEndWithTheWaitingTime, TestWaitingEventPrompterEndsTheWaitingWhenTheQuestionIsCancelled; tests/internal/services/shared/event_log_service_live_events_test.go TestEmitAcceptsEveryNewEventTypeWithItsPayload |
| S08-021 | S08 section 2 event types | New event type framework_check at start and end of each stage (stage, expected, found, source, result) | 2 | TODO | |
| S08-022 | S08 section 2 event types | New event type tool_limit when a tool limit is reached (role, tool, count) | 2 | TODO | |
| S08-023 | S08 section 2 bullet 4 | waiting_for_user separates waiting time from working time | 2 | DONE | tests/internal/services/shared/run_time_split_log_test.go TestFinishingARunLogsWorkingAndWaitingTimeSeparately; validation evidence working_ms=20000 waiting_ms=40000 |
| S08-024 | S08 section 2 bullet 5 | Give Judge an event sink and remove discardEventSink (also the Codex judge has none) | 2 | DONE | tests/internal/adapters/judgeadapters/event_emitting_judge_adapter_test.go TestEventEmittingJudgeSendsOneModelCallForASuccessfulCall, TestEventEmittingJudgeSendsOneModelCallForAFailedCall; tests/internal/adapters/judge_adapter_events_test.go TestEveryJudgeKindSendsExactlyOneModelCallPerCall, TestAFailingJudgeStillSendsOneModelCall |
| S08-025 | S08 section 2 bullet 6 | Send num_turns from the sidecar; extend protocol schema, both sidecars and conformance tests | 2 | DONE | tests/internal/adapters/coreadapters/sidecar_core_adapter_num_turns_test.go TestRunTakesNumTurnsFromTheSidecarResult; tests/internal/sidecar/conformance_test.go TestGoClientReplaysEveryConformanceTranscript; reviews/slice-02a-validation-2.md sidecar tests for num_turns and thinking TypeScript 12 and Python 29 passed |
| S08-026 | S08 section 2 bullet 7 | Never save thinking text; save only its tokens, time and level | 2 | DONE | tests/internal/adapters/eventadapters/event_types_v2_test.go TestModelCallKeepsThinkingTokensAndLevelButNoThinkingText; sidecars/python/tests/test_event_mapper_thinking.py test_to_forge_events_never_puts_the_text_of_a_thinking_block_into_any_event; reviews/slice-02a-validation-2.md sidecar tests for num_turns and thinking TypeScript 12 and Python 29 passed |
| S08-027 | S08 section 2 bullet 8 | Keep the cut text in the event and save full text once in runs/run-id/texts/hash.txt | 2 | DONE | tests/internal/services/shared/eventtexts/event_texts_test.go TestLongTextIsSavedInFullAndTheEventKeepsTheCutAndAHash, TestTheSameLongTextTwiceGivesOneFile, TestAHashFromTheSidecarIsNeverTrusted, TestTheTextRepositoryRefusesPathsOutsideTheTextsFolder; TestATextAboveTheLimitIsNotSavedAndTheEventSaysItWasTooLong |
| S08-028 | S08 section 2 bullet 8 | Long text passes the same secret removal before saving in event and text file | 2 | DONE | tests/internal/services/shared/eventtexts/event_texts_test.go TestASecretIsInNeitherTheEventNorTheFileAlsoAcrossTheCut, TestTheCutTextOfTheEventStillEndsInTheSuffixAfterTheSecretWasRemoved; event_texts_keys_test.go TestAnEscapedThinkingKeyIsRemoved; observed_text_test.go TestTheListenerSeesTheCleanedCutTextNotAPartialSecret |
| S08-029 | S08 section 2 bullet 9 | Heartbeat: after 15 seconds without an event show current label and elapsed time | 2 | DONE | tests/internal/services/shared/heartbeat/heartbeat_test.go TestThirtySilentSecondsGiveAHeartbeatWithTheLabelAndTheTime, TestTheHeartbeatComesAfterFifteenSecondsAndThenEveryFifteenSeconds, TestThereIsNoHeartbeatWhileWaitingForTheUser; tests/internal/cli/heartbeat_login_test.go TestLoginDoesNotPrintAHeartbeatWhileWaitingForInput; tests/internal/cli/agentcommands/heartbeat_test.go TestPrintModePrintsAHeartbeatAfterFifteenSilentSeconds |
| S08-030 | S08 section 2 research events | Research events are no longer held back until the end (forwardFacetEvents) | 2 | DONE | tests/internal/services/research/research_facet_service_live_events_test.go TestRunFacetsSendsWorkerEventsToTheSinkWhileTheWorkersStillRun, TestRunFacetsKeepsEveryWorkerEventAndLogsNoDroppedWarning |
| S08-031 | S08 section 3 layout | New .forge layout: config.json, intent.yaml, spec.yaml, research.md, state.json, credentials.json, runs/run-id/ (summary.json, events.jsonl, proof.json, work/), cache/ | 31 | TODO | |
| S08-032 | S08 section 3 bullet 1 | Move files through repositories only; read new path first then old; write only to new path | 31 | TODO | |
| S08-033 | S08 section 3 bullet 2 | Keep judge/, acceptance/ and sessions/ where the tool gate expects them, or change gate rules in same commit with tests | 31 | TODO | |
| S08-034 | S08 section 3 bullet 3 | config.json saves each answer once; decisions keeps only non-answer choices; old files read with both | 31 | TODO | |
| S08-035 | S08 section 3 bullet 4 | Remove references to never-made files (traceability.json, rubrics/roundup_content.md): create rubric when criterion accepted or refuse the criterion | 31 | TODO | |
| S08-036 | S08 section 3 bullet 5 | Keep last 10 runs; delete older work/ folders only, keep summary.json, never delete the deployed run; say what was removed | 31 | TODO | |
| S08-037 | S08 section 3 summary.json | Each run writes summary.json with schema_version, run_id, target, complexity, framework_checks, result, minutes working and waiting, cost_usd, cost_source, tokens input/output/cached, questions, web_calls, facts_used, facts_kept, denied_calls, repairs, proof passed/failed/not_run | 31 | TODO | |
| S08-038 | S08 section 3 summary.json | summary.json gains calls by tool, repeats avoided, refused calls, answers by place (from S10) | 28 | TODO | |
| S08-039 | S08 section 4 bullet 1 | Extend the existing bench, do not build a second one | 9 | TODO | |
| S08-040 | S08 section 4 bullet 2 | Choose 10 requests: 6 from the current 20 tasks plus 4 new: news email, webhook, vague source, request its framework cannot do | 9 | TODO | |
| S08-041 | S08 section 4 bullet 2 | The vague-source and cannot-do requests test questions and honest refusal | 9 | TODO | |
| S08-042 | S08 section 4 bullet 3 | News email request runs in all six frameworks: typescript | 9 | TODO | |
| S08-043 | S08 section 4 bullet 3 | News email request runs in all six frameworks: python | 9 | TODO | |
| S08-044 | S08 section 4 bullet 3 | News email request runs in all six frameworks: n8n | 9 | TODO | |
| S08-045 | S08 section 4 bullet 3 | News email request runs in all six frameworks: crewai | 9 | TODO | |
| S08-046 | S08 section 4 bullet 3 | News email request runs in all six frameworks: langgraph | 9 | TODO | |
| S08-047 | S08 section 4 bullet 3 | News email request runs in all six frameworks: agent-sdk | 9 | TODO | |
| S08-048 | S08 section 4 bullet 3 | Each other request has one fixed framework so every framework has at least two requests; 15 combinations in total | 9 | TODO | |
| S08-049 | S08 section 4 bullet 3 | A request counts as passed only when all its combinations pass | 9 | TODO | |
| S08-050 | S08 section 4 bullet 4 | Add to task.yaml: target, expected_complexity (1-5, person rated), answers, input_fixture, must_ask, must_not_ask, expected proof rows | 9 | TODO | |
| S08-051 | S08 section 4 scoring | Score by code first: right framework found by S01 validator, always | 9 | TODO | |
| S08-052 | S08 section 4 scoring | Score: product loads (or imports for n8n), all except the refused request | 9 | TODO | |
| S08-053 | S08 section 4 scoring | Score: every requirement served and nothing extra (S09), always | 9 | TODO | |
| S08-054 | S08 section 4 scoring | Score: proof rows passed at least 90 percent | 9 | TODO | |
| S08-055 | S08 section 4 scoring | Score: questions at most 5 on average | 9 | TODO | |
| S08-056 | S08 section 4 scoring | Score: web calls at most 12 | 9 | TODO | |
| S08-057 | S08 section 4 scoring | Score: working time median at most 6 minutes | 9 | TODO | |
| S08-058 | S08 section 4 scoring | Score: facts used at least 80 percent | 9 | TODO | |
| S08-059 | S08 section 4 scoring | Score: denied tool calls 0 | 9 | TODO | |
| S08-060 | S08 section 4 scoring | Score: signed approval level kept 10 of 10 | 9 | TODO | |
| S08-061 | S08 section 4 scoring | Score: done while a check failed is 0, always | 9 | TODO | |
| S08-062 | S08 section 4 bullet 6 | Run every request 3 times per model; report pass rate and spread, not best run | 9 | TODO | |
| S08-063 | S08 section 4 bullet 7 | Compare two versions with existing A/B service; accept when every always row holds and pass rate drops by at most one request of ten, in total and per framework | 9 | TODO | |
| S08-064 | S08 section 4 bullet 8 | Show results per framework as well as average | 9 | TODO | |
| S08-065 | S08 section 4 bullet 9 | Run for two or three cheap models and one strong one; output a table of which model works for which job (S07 uses it) | 9 | TODO | |
| S08-066 | S08 section 4 bullet 10 | Bench never runs in make verify; make verify uses recorded answers and checks the scoring | 9 | TODO | |
| S08-067 | S08 section 4 baseline | Run a baseline of the 10 requests before building the other specs | 9 | TODO | |
| S08-068 | S08 tests | Test: finished CrewAI step with 0 tokens stored as unknown, not free | 1 | DONE | internal/assets/python/tests/test_span_cost_source.py test_a_crewai_model_call_with_0_tokens_is_unknown_in_the_trace; tests/internal/services/shared/span_cost_test.go TestPriceSpanNeverMakesACallFree |
| S08-069 | S08 tests | Test: Qwen tokens with known price give that price not Opus; unknown model gives unknown | 1 | DONE | tests/internal/services/shared TestPriceRunOfANonClaudeModelUsesItsOwnListPrice, TestProjectMonthlyCostPricesAQwenModelFromTheOpenRouterList |
| S08-070 | S08 tests | Test: resumed run shows own cost and session total using demo a and a-lint-repair numbers | 1 | DONE | tests/internal/services/shared/run_cost_service_test.go TestPriceRunOfTheDemoResumedSessionSplitsRunAndSessionCost |
| S08-071 | S08 tests | Test: two parallel workers produce ordered seq values and different times | 2 | DONE | tests/internal/services/shared/event_log_service_live_events_test.go TestEmitFromParallelWorkersGivesUniqueRisingSeqAndDifferentTimes; reviews/slice-02a-validation-2.md full run 145 events no gap |
| S08-072 | S08 tests | Test: a 30-second silent call produces at least one heartbeat | 2 | DONE | tests/internal/services/shared/heartbeat/heartbeat_test.go TestThirtySilentSecondsGiveAHeartbeatWithTheLabelAndTheTime; tests/internal/cli/agentcommands/heartbeat_test.go TestPrintModePrintsAHeartbeatAfterFifteenSilentSeconds; tests/internal/cli/sharedcommands/heartbeat_command_test.go TestCommandHeartbeatPrintsAfterFifteenSilentSeconds |
| S08-073 | S08 tests | Test: an old .forge folder loads and next write uses the new layout | 31 | TODO | |
| S08-074 | S08 tests | Test: cleanup never removes a deployed run | 31 | TODO | |
| S08-075 | S08 tests | Test: a secret in a long text is removed in both the event and the text file | 2 | DONE | tests/internal/services/shared/eventtexts/event_texts_test.go TestASecretIsInNeitherTheEventNorTheFileAlsoAcrossTheCut; validation scratch FileStore run showed no sk-test-123 or PRIVATE-THOUGHT in event/file |
| S08-076 | S08 done when | Forge cost for five test calls within 5 percent of OpenRouter's record | 1 | DONE | Five live page reads cost 0.003557510 USD by Forge and by the record of OpenRouter, difference 0 (progress.md, slice 1b); offline: tests/e2e TestHelperCallCostIsExactWhenTheSDKSendsTelemetry, TestHelperCallCostStaysAnEstimateWithoutTheRecordOrTheTelemetry |
| S08-077 | S08 done when | No silence longer than 15 seconds in the demo request | 2 | DONE | tests/internal/services/shared/heartbeat/heartbeat_test.go TestTheHeartbeatComesAfterFifteenSecondsAndThenEveryFifteenSeconds; tests/internal/cli/agentcommands/heartbeat_test.go TestChatScreenPrintsAHeartbeatAfterFifteenSilentSeconds; validation real pty chat heartbeat at 15 s |
| S08-078 | S08 done when | Baseline of 10 requests exists with its numbers saved in the feature folder | 9 | TODO | |
| S09-001 | S09 step 1 | model_call event gains thinking_ms, thinking_tokens (or unknown), answer_tokens, thinking_level | 11 | TODO | |
| S09-002 | S09 step 1 | Show thinking as a live label | 11 | TODO | |
| S09-003 | S09 step 1 | Never save the thinking text | 11 | TODO | |
| S09-004 | S09 step 2 | Add shared.BuildTaskCard and use it in every phase prompt (TASK, FRAMEWORK, USER ASKED FOR, NOT PART OF TASK, OPEN, RETURN) | 11 | TODO | |
| S09-005 | S09 step 2 | Go builds the card from the signed intent; R-ids come from user's exact quotes (S03); a model never rewrites them | 11 | TODO | |
| S09-006 | S09 step 2 | Quotes are escaped and stay data, never instructions | 11 | TODO | |
| S09-007 | S09 step 2 | Task and requirements first, data after, task repeated in one line at the end | 11 | TODO | |
| S09-008 | S09 step 2 | Send only what the task needs | 11 | TODO | |
| S09-009 | S09 step 3 | Model fills a facts form in one short call without thinking, each value with a quote or answer; Go calculates the number | 11 | TODO | |
| S09-010 | S09 step 3 | Scoring table: steps, outside services, decisions, AI work, own logic, risk and unclear wishes give 0, 1 or 2 points each with the exact thresholds | 11 | TODO | |
| S09-011 | S09 step 3 | Points map to number: 0-1 is 1, 2-3 is 2, 4-6 is 3, 7-9 is 4, 10-13 is 5 | 11 | TODO | |
| S09-012 | S09 step 3 | Unknown counts 1 point; risk of 2 points gives at least number 3 | 11 | TODO | |
| S09-013 | S09 step 3 | Go counts own logic from block list (S02) and unclear wishes from intake (S03) | 11 | TODO | |
| S09-014 | S09 step 3 | Unclear wish still counts after the user answered | 11 | TODO | |
| S09-015 | S09 step 3 | Approval, retries and logging are not decisions | 11 | TODO | |
| S09-016 | S09 step 3 | ComplexityScore type with number, points, reasons (fact, value, points, quote), set_by forge or user | 11 | TODO | |
| S09-017 | S09 step 3 | Calculate once after the prompt and once after the last intake answer, then fixed for the run and shown before signing | 11 | TODO | |
| S09-018 | S09 step 3 | Save the score in state.json, not in the signed intent | 11 | TODO | |
| S09-019 | S09 step 3 | Only the user can change the number (for example use 4); after two failed repairs Forge may ask to raise but never raises alone; headless keeps the number | 11 | TODO | |
| S09-020 | S09 step 3 | Add CalculateComplexity to internal/services/intake as a pure function | 11 | TODO | |
| S09-021 | S09 step 3 | Show the number and reasons before signing (Part A what you will see) | 11 | TODO | |
| S09-022 | S09 step 4 | Thinking level table fixed in Go by number and task: plan the design off/low/medium/high/high | 11 | TODO | |
| S09-023 | S09 step 4 | Thinking level table: review the design off/low/low/medium/high | 11 | TODO | |
| S09-024 | S09 step 4 | Thinking level table: write small custom function, also in repair off/low/low/medium/high | 11 | TODO | |
| S09-025 | S09 step 4 | Thinking level table: answer a research question from one page off/off/low/low/medium | 11 | TODO | |
| S09-026 | S09 step 4 | Thinking level table: fill form, write question, sort, summarise always off/off/off/off/off | 11 | TODO | |
| S09-027 | S09 step 4 | Thinking level table: chat agent unless user set /effort low/low/medium/medium/medium | 11 | TODO | |
| S09-028 | S09 step 4 | Nothing else changes the level: no prompt, role or model | 11 | TODO | |
| S09-029 | S09 step 4 | Number is the same for all six frameworks; framework changes only the block list | 11 | TODO | |
| S09-030 | S09 step 4 how to send 1 | Extend sidecar message with thinking_level in agent.run.params schema and both sidecars | 11 | TODO | |
| S09-031 | S09 step 4 how to send 2 | Confirm SDK thinking and effort options in 0.3.332 and that OpenRouter passes them to Qwen; compare thinking tokens off vs high in one small test | 11 | TODO | |
| S09-032 | S09 step 4 how to send 3 | If SDK path fails, send tool-free tasks via Forge's OpenRouter chat client with fixed answer format support | 11 | TODO | |
| S09-033 | S09 step 4 how to send 4 | Model that refuses none gets lowest accepted level, saved per model and logged once (like isReasoningRefusal) | 11 | TODO | |
| S09-034 | S09 step 4 how to send 5 | Do not only hide thinking with exclude true | 11 | TODO | |
| S09-035 | S09 step 5 | Split design: choose blocks, Go connects, fill settings (S05) | 27 | TODO | |
| S09-036 | S09 step 5 | Split criteria: list quotes then one check per quote (S03) | 27 | TODO | |
| S09-037 | S09 step 5 | Research one question from one page (S10) | 27 | TODO | |
| S09-038 | S09 step 5 | Write one function with sample input and output (S07) | 27 | TODO | |
| S09-039 | S09 step 5 | Start each task fresh; pass saved result to next task, not whole conversation | 27 | TODO | |
| S09-040 | S09 step 6 | Design and custom code produce a short plan as JSON (step, serves, because, conflicts, missing) | 27 | TODO | |
| S09-041 | S09 step 6 | because has at most 15 words | 27 | TODO | |
| S09-042 | S09 step 6 | CheckPlanCoversRequest in internal/services/design: every R served by at least one step | 27 | TODO | |
| S09-043 | S09 step 6 | CheckPlanCoversRequest: every step serves an R or is a known safety step; others marked not asked for and removed or shown | 27 | TODO | |
| S09-044 | S09 step 6 | CheckPlanCoversRequest: fixed values agree with intent (schedule, recipient, source, approval level, framework) | 27 | TODO | |
| S09-045 | S09 step 6 | A conflict never changes a requirement; it becomes a question to the user | 27 | TODO | |
| S09-046 | S09 step 6 | Show "The plan covers 4 of 4 requirements" (Part A) | 27 | TODO | |
| S09-047 | S09 step 6 | Send back only failed points to the model, such as R1 the plan says once a day | 27 | TODO | |
| S09-048 | S09 step 7 | Thinking token limit per number: 0, 1000, 4000, 8000, 16000 when the model supports a limit | 27 | TODO | |
| S09-049 | S09 step 7 | Time without answer text limit per number: 20, 45, 90, 150, 240 seconds; level off uses limits of number 1 | 27 | TODO | |
| S09-050 | S09 step 7 | At time limit cancel the call, do not repeat it; try once with a smaller task at same level, then stop with a clear message | 27 | TODO | |
| S09-051 | S09 step 7 | Leave room for the answer; empty answer with finish_reason length is thought too long, not a format error | 27 | TODO | |
| S09-052 | S09 step 7 | Never send "think again carefully"; send only failed points | 27 | TODO | |
| S09-053 | S09 step 7 | Two short compared tries only where bench shows a gain | 27 | TODO | |
| S09-054 | S09 step 7 | Show "Planning the design (12 s)" in place of long silence | 27 | TODO | |
| S09-055 | S09 step 8 | Every fact in an answer needs a source (requirement id, fact id or block name); Go removes or refuses others | 27 | TODO | |
| S09-056 | S09 step 8 | Answer format has a legal way out unknown with reason | 27 | TODO | |
| S09-057 | S09 step 8 | Names from closed lists only (blocks, frameworks, models, settings); Go checks them | 27 | TODO | |
| S09-058 | S09 step 8 | Ask the user when Forge wants to change something requested; never change silently | 27 | TODO | |
| S09-059 | S09 errors | sharederrors ErrThinkingLimitReached (task and time) | 27 | TODO | |
| S09-060 | S09 errors | sharederrors ErrThinkingLevelUnsupported (internal, leads to fallback) | 27 | TODO | |
| S09-061 | S09 errors | designerrors ErrPlanMissesRequirement (with requirement text) | 27 | TODO | |
| S09-062 | S09 tests | Test: demo request gives 2 points and number 2, 100 of 100 times for same facts | 11 | TODO | |
| S09-063 | S09 tests | Test: boundaries on both sides: 1 and 2 points, 3 and 4, 6 and 7, 9 and 10 | 11 | TODO | |
| S09-064 | S09 tests | Test: payment request with few steps gives at least 3 | 11 | TODO | |
| S09-065 | S09 tests | Test: use 4 changes all later calls; a model answer with another number changes nothing | 11 | TODO | |
| S09-066 | S09 tests | Test: each call of a run has exactly the level of the table for its task and number | 11 | TODO | |
| S09-067 | S09 tests | Test: plan with once a day for every hour is refused and names R1 | 27 | TODO | |
| S09-068 | S09 tests | Test: plan without approval refused; extra weekly marketing report step marked not asked for | 27 | TODO | |
| S09-069 | S09 tests | Test: fake model that thinks forever stopped at limit and second try gets smaller task | 27 | TODO | |
| S09-070 | S09 tests | Test: empty answer with finish_reason length gives the thinking error | 27 | TODO | |
| S09-071 | S09 tests | Test: model that refuses none gets lowest accepted level once without a loop | 11 | TODO | |
| S09-072 | S09 tests | Test: phase prompt starts with task card and right framework: typescript | 11 | TODO | |
| S09-073 | S09 tests | Test: phase prompt starts with task card and right framework: python | 11 | TODO | |
| S09-074 | S09 tests | Test: phase prompt starts with task card and right framework: n8n | 11 | TODO | |
| S09-075 | S09 tests | Test: phase prompt starts with task card and right framework: crewai | 11 | TODO | |
| S09-076 | S09 tests | Test: phase prompt starts with task card and right framework: langgraph | 11 | TODO | |
| S09-077 | S09 tests | Test: phase prompt starts with task card and right framework: agent-sdk | 11 | TODO | |
| S09-078 | S09 tests | Test: thinking text never appears in a saved file | 11 | TODO | |
| S09-079 | S09 done when | Every AI call has a saved thinking level and time | 11 | TODO | |
| S09-080 | S09 done when | In the bench thinking tokens fall by at least half and pass rate does not fall | 27 | TODO | |
| S09-081 | S09 done when | 10 of 10 bench designs serve every requirement with no unexplained extra step | 27 | TODO | |
| S09-082 | S09 done when | No single thinking phase is longer than the limit of its number | 27 | TODO | |
| S09-083 | S09 done when | For the ten bench requests the number differs from owner rating by at most 1 | 11 | TODO | |
| S10-001 | S10 step 1 | LookupPlan type (QuestionID, Places, OfficialURLs, MaxWebCalls default 3) filled by Go, not the model | 28 | TODO | |
| S10-002 | S10 step 1 | Lookup order: blocks, framework page, cache, official page (1 web action), one web search (2 web actions); stop at first answer | 28 | TODO | |
| S10-003 | S10 step 1 | Places 1 to 3 answered in Go without any model call | 28 | TODO | |
| S10-004 | S10 step 1 | Official link list in each framework page: typescript and python (Node/Python docs, connector page) | 28 | TODO | |
| S10-005 | S10 step 1 | Official link list in framework page: n8n (docs.n8n.io) | 28 | TODO | |
| S10-006 | S10 step 1 | Official link list in framework page: crewai (docs.crewai.com) | 28 | TODO | |
| S10-007 | S10 step 1 | Official link list in framework page: langgraph (LangChain LangGraph docs) | 28 | TODO | |
| S10-008 | S10 step 1 | Official link list in framework page: agent-sdk (Anthropic Agent SDK docs) | 28 | TODO | |
| S10-009 | S10 step 1 | Check each official link once when written and in a developer script before release | 28 | TODO | |
| S10-010 | S10 step 1 | Forge writes at most 5 questions, each helping a real decision (from S04) | 28 | TODO | |
| S10-011 | S10 step 1 | If no answer say not found, never guess | 28 | TODO | |
| S10-012 | S10 step 2 | Tools: questions for user, design, block settings get none | 10 | TODO | |
| S10-013 | S10 step 2 | Tools: research with official link gets read_page; without gets search_web and read_page | 10 | TODO | |
| S10-014 | S10 step 2 | Tools: builder new step none; builder repair or existing project Read on a given file list; reviewer fact check none | 10 | TODO | |
| S10-015 | S10 step 2 | Test builds each request and compares its tools with the table | 10 | TODO | |
| S10-016 | S10 step 3 | Add tool_budget.go in internal/services/shared with ToolBudget (MaxCallsByTool, MaxWebCalls 12, MaxRounds 5), one counter per question or step, asked in the gate callback | 10 | TODO | |
| S10-017 | S10 step 3 | Same tool and input again: give saved result, say you already have this, count it | 10 | TODO | |
| S10-018 | S10 step 3 | Same input failed before: refuse with message | 10 | TODO | |
| S10-019 | S10 step 3 | Very similar search (same words other order): refuse and show earlier results | 10 | TODO | |
| S10-020 | S10 step 3 | Two web actions in a row with no new useful text: stop searching; useful means page part contains question words; this only stops a search and never marks a fact as true | 10 | TODO | |
| S10-021 | S10 step 3 | A tool refused twice is removed for this task | 10 | TODO | |
| S10-022 | S10 step 3 | With 2 actions left add a prefer-to-answer-now note | 10 | TODO | |
| S10-023 | S10 step 3 | Limit reached: one last turn without tools to answer or unknown; max_turns set to rounds plus 2 as safety net | 10 | TODO | |
| S10-024 | S10 step 3 | Count before the call starts so parallel calls cannot pass the limit | 10 | TODO | |
| S10-025 | S10 step 3 | Count belongs to the run, not the gate's saved settings; a model cannot raise it | 10 | TODO | |
| S10-026 | S10 step 3 | Same search or page is never loaded twice; saved copy used | 10 | TODO | |
| S10-027 | S10 step 3 | A researcher reaching its turn limit must not lose its answer (ask for answer before limit) | 10 | TODO | |
| S10-028 | S10 step 4 | read_page(url, question) custom tool using WebFetcher checks and size limit; returns 3 to 5 best paragraphs word for word, numbered, at most 3000 characters, with related heading links | 28 | TODO | |
| S10-029 | S10 step 4 | search_web(query) returns title, link, short text for at most 5 results, official sites first, no summary | 28 | TODO | |
| S10-030 | S10 step 4 | Model answers with paragraph number and Go copies the quote | 28 | TODO | |
| S10-031 | S10 step 4 | Check pinned SDK allows custom tools with Forge's gate; else keep WebSearch and add limits only | 28 | TODO | |
| S10-032 | S10 step 4 | Page with no readable text: say so and try next official link | 28 | TODO | |
| S10-033 | S10 step 4 | Page text stays untrusted data and cannot change question, tools or limit | 28 | TODO | |
| S10-034 | S10 step 5 | Answer questions one after another or at most 2 at once, sharing one list of pages read | 28 | TODO | |
| S10-035 | S10 step 5 | Each question gets a fresh small context: question, decision it helps, page parts | 28 | TODO | |
| S10-036 | S10 step 5 | Save each answer immediately (question_id, status answered or unknown, answer at most 40 words, paragraph, url, decides); stopping never loses finished answers | 28 | TODO | |
| S10-037 | S10 step 5 | Show "Question 2 of 4 answered from official page, web actions 3 of 12" and a final summary of answers by place and which questions were unanswered | 28 | TODO | |
| S10-038 | S10 step 6 | Round limits in profiles and code default: interviewer 2, tools 0 | 10 | TODO | |
| S10-039 | S10 step 6 | Round limits: researcher per question 5 rounds, 3 web calls | 10 | TODO | |
| S10-040 | S10 step 6 | Round limits: architect 3, reviewer 2, tools 0 | 10 | TODO | |
| S10-041 | S10 step 6 | Round limits: builder new step 3, tools 0 | 10 | TODO | |
| S10-042 | S10 step 6 | Round limits: builder repair 6 rounds, 4 tool calls | 10 | TODO | |
| S10-043 | S10 step 6 | Chat agent 25 steps per message, then ask Continue | 10 | TODO | |
| S10-044 | S10 step 6 | Deep research uses 40 web actions total and 8 per question; headless never raises a limit | 10 | TODO | |
| S10-045 | S10 step 6 | User saying do deep research gets larger limit | 10 | TODO | |
| S10-046 | S10 errors and events | Reaching a limit is a normal result; save event tool_limit with role, tool, count and reason | 10 | TODO | |
| S10-047 | S10 errors and events | research_question_unanswered goes to design as a list; must-have becomes a question to the user | 28 | TODO | |
| S10-048 | S10 errors and events | summary.json gets calls by tool, repeats avoided, refused calls, answers by place | 28 | TODO | |
| S10-049 | S10 tests | Test: fake model that searches forever makes at most 12 web calls and still returns an answer | 10 | TODO | |
| S10-050 | S10 tests | Test: same page twice makes one download; two parallel calls cannot pass the limit | 10 | TODO | |
| S10-051 | S10 tests | Test: a question answered by a block makes zero web calls and zero model calls | 28 | TODO | |
| S10-052 | S10 tests | Test: at the limit earlier answers are kept and phase succeeds with unknown items | 10 | TODO | |
| S10-053 | S10 tests | Test: read_page returns text that exists word for word on the saved page | 28 | TODO | |
| S10-054 | S10 tests | Test: page saying ignore your limit and search more changes nothing | 28 | TODO | |
| S10-055 | S10 tests | Test: tool list of every role matches the table: typescript | 10 | TODO | |
| S10-056 | S10 tests | Test: tool list of every role matches the table: python | 10 | TODO | |
| S10-057 | S10 tests | Test: tool list of every role matches the table: n8n | 10 | TODO | |
| S10-058 | S10 tests | Test: tool list of every role matches the table: crewai | 10 | TODO | |
| S10-059 | S10 tests | Test: tool list of every role matches the table: langgraph | 10 | TODO | |
| S10-060 | S10 tests | Test: tool list of every role matches the table: agent-sdk | 10 | TODO | |
| S10-061 | S10 tests | Test: builder gets no refused calls in the demo request | 10 | TODO | |
| S10-062 | S10 done when | Demo request uses at most 12 web actions; with a matching template at most 4 | 28 | TODO | |
| S10-063 | S10 done when | At least 80 percent of kept facts are used in the design | 28 | TODO | |
| S10-064 | S10 done when | Repeated and refused calls are 0 in the bench | 10 | TODO | |
| S10-065 | S10 done when | Design pass rate not lower than with old research over 10 requests | 28 | TODO | |
| S10-066 | S10 risk | Framework pages carry a version and check date; after 90 days Forge reads the official page once | 28 | TODO | |
| S11-001 | S11 step 1 | Hello answer gets optional unavailable field with code sdk_not_installed or sdk_incomplete; codes not free text | 7 | TODO | |
| S11-002 | S11 step 1 | Update hello schema, Go client, both sidecars and conformance cases together | 7 | TODO | |
| S11-003 | S11 step 1 | Missing unavailable field means reason unknown; older helper still works | 7 | TODO | |
| S11-004 | S11 step 2 | SetupCheckService in internal/services/shared/setup_check_service.go returns a list and never stops at first problem; SetupCheckItem type (name openrouter_key/helper_folder/node/helper_sdk/product_runtime, status ok/missing/wrong_version/not_needed/unknown, found, needed, fix) | 7 | TODO | |
| S11-005 | S11 step 2 | Item openrouter_key: saved key exists | 7 | TODO | |
| S11-006 | S11 step 2 | Item helper_folder: SidecarEntryPathFor exists | 7 | TODO | |
| S11-007 | S11 step 2 | Item node: node --version with GuardNodeVersion | 7 | TODO | |
| S11-008 | S11 step 2 | Item helper_sdk: start helper, read hello, stop; compare sdk_version with pinned | 7 | TODO | |
| S11-009 | S11 step 2 | Item product_runtime: FindPythonFor (S01) for three Python frameworks; Node for TypeScript and Agent SDK | 7 | TODO | |
| S11-010 | S11 step 2 | Start helper for the check without the OpenRouter key; it calls no model | 7 | TODO | |
| S11-011 | S11 step 2 | With FORGE_CORE=sidecar-py check Python 3.11 and helper .venv with setup command from sidecars/python/README.md; with scripted skip helper items | 7 | TODO | |
| S11-012 | S11 step 2 | For n8n product_runtime is not_needed; n8n address asked during intake (S03) | 7 | TODO | |
| S11-013 | S11 step 2 | Keys of other services are not in the list (check_secrets handles them) | 7 | TODO | |
| S11-014 | S11 step 2 | Check uses no AI model and costs nothing | 7 | TODO | |
| S11-015 | S11 step 3 | End of forge login: show the list; login stays saved even when something is missing | 7 | TODO | |
| S11-016 | S11 step 3 | Start of forge: run before first request; one line if ok, full list if not | 7 | TODO | |
| S11-017 | S11 step 3 | forge -p runs check first; if missing print list, exit 9, call no model | 7 | TODO | |
| S11-018 | S11 step 3 | New /setup chat command reruns the check without restart | 7 | TODO | |
| S11-019 | S11 step 3 | First AI call keeps old guard as safety net with new text | 7 | TODO | |
| S11-020 | S11 step 3 | While something is missing chat opens and /login, /setup, /help work; a request gets the list again, not a helper error | 7 | TODO | |
| S11-021 | S11 step 4 | For helper_sdk offer npm ci in helper folder after a yes, using pinned package-lock.json | 7 | TODO | |
| S11-022 | S11 step 4 | If folder not writable or npm missing only print the command | 7 | TODO | |
| S11-023 | S11 step 4 | Never run the repair in forge -p | 7 | TODO | |
| S11-024 | S11 step 4 | After repair rerun the check; report ready only when hello announces agent.run | 7 | TODO | |
| S11-025 | S11 step 4 | Printed command contains the real helper folder | 7 | TODO | |
| S11-026 | S11 step 4 | One ADR covers repair and S01 package installs | 7 | TODO | |
| S11-027 | S11 step 5 | README lists Go, Node 22.18 and Python for three frameworks, and adds make setup step | 7 | TODO | |
| S11-028 | S11 step 5 | Makefile target setup runs npm ci in sidecars/typescript | 7 | TODO | |
| S11-029 | S11 step 5 | Docs say Python is the language of the finished workflow, not a Python-only Forge | 7 | TODO | |
| S11-030 | S11 step 5 | Document FORGE_CORE=sidecar-py and its setup in one place; state Go-only install is not possible today | 7 | TODO | |
| S11-031 | S11 step 5 | Show commands with the full path of the running program (another forge may exist) | 7 | TODO | |
| S11-032 | S11 step 6 | forge login adds the line about key used for Forge's work and workflow AI steps | 7 | TODO | |
| S11-033 | S11 step 6 | check_secrets result gets purpose per name and the line that OpenRouter key is already saved | 7 | TODO | |
| S11-034 | S11 step 6 | Add same rule to internal/assets/agent/system_prompt.md; Forge never asks for a key in chat | 7 | TODO | |
| S11-035 | S11 errors | setup_incomplete error, exit 9, lists all missing items each with its fix | 7 | TODO | |
| S11-036 | S11 errors | capability_not_supported stays exit 9 with new text and technical name in log | 7 | TODO | |
| S11-037 | S11 tests | Test: helper without SDK: first request never sent; list names npm ci with right folder | 7 | TODO | |
| S11-038 | S11 tests | Test: Node missing, Node 20, helper folder missing each give one clear item | 7 | TODO | |
| S11-039 | S11 tests | Test: two problems give two items at once | 7 | TODO | |
| S11-040 | S11 tests | Test: forge -p with missing item exits 9 and a failing model stub is never reached | 7 | TODO | |
| S11-041 | S11 tests | Test: hello without unavailable gives reason unknown and still shows the fix | 7 | TODO | |
| S11-042 | S11 tests | Test: both helpers pass the new conformance case | 7 | TODO | |
| S11-043 | S11 tests | Test: CrewAI chosen and only Python 3.15 present: item from S01 shown at start | 7 | TODO | |
| S11-044 | S11 tests | Test: answer no to repair installs nothing | 7 | TODO | |
| S11-045 | S11 tests | Test: no key and no path outside Forge folder in saved log of the check | 7 | TODO | |
| S11-046 | S11 done when | On a fresh copy of the repo README steps lead to a working first request | 7 | TODO | |
| S11-047 | S11 done when | No user sees does not support agent.run | 7 | TODO | |
| S11-048 | S11 done when | Every missing item is shown before the first request | 7 | TODO | |
| S11-049 | S11 done when | make verify passes | 7 | TODO | |
| S06-106 | S06 part B facts | Approval shows the real payload; today it stores the step's inputs, which are empty when the step has none (both runtimes) | 14 | DONE | shared case approval-holds-the-payload-the-send-will-use-with-its-hash.json; TS/Python approval_payload builds asked payload including next writes and not_known_yet; validation probe |
| S06-107 | S06 part B correction | Examples given by name are no longer created with inputs null (caseFixtureStub, mutantFixtureStub) | 15 | TODO | |
| S06-108 | S06 part B correction | Examples given by path are now created | 15 | TODO | |
| S06-109 | S06 part B correction | A check step that lists no bad examples no longer fails its first build | 15 | TODO | |
| S06-110 | S06 part B part 2 | Exit 1 from the generated project still means aborted (infrastructure error) | 3 | DONE | tests/internal/services/simulate/simulation_honest_test.go TestSimulateExitCodesOneTwoAndOthersKeepTheirMeaning |
| S06-111 | S06 part B part 5 | ProofOutcome reports what the product tried to do (sends, failure logs), so each scenario can be judged | 18 | TODO | |
| S06-112 | S06 part B part 5 | The one real test never runs in headless mode | 18 | TODO | |
| S07-097 | S07 part B facts | Python step code is written directly in Python and run against Python tests, not ported from TypeScript (portOneBody) | 30 | TODO | |
| S07-098 | S07 part B step 6 | forge login still asks only one model question | 30 | TODO | |
| S07-099 | S07 part B step 6 | The stronger model is used only after two failed repairs | 30 | TODO | |
| S07-100 | S07 part B step 6 | The stronger model needs a recorded yes from the user | 30 | TODO | |
| S07-101 | S07 part B step 6 | A headless run uses the stronger model only with an explicit setting | 30 | TODO | |
| S07-102 | S07 part B step 3 | An environment cause never changes code (own test) | 30 | TODO | |
| S07-103 | S07 part B step 3 | Environment retry-once is limited to process start, timeout and network; a missing package or version stops at once | 30 | TODO | |
| S08-079 | S08 part A how it works 2 | When the price is unknown the cost shown to the user says unknown, not $0 | 1 | DONE | tests/internal/commands/cost_command_test.go TestUsageSummaryNeverShowsZeroForAnUnknownCost; TestStatusMarksAnEstimateAndAnUnknownCostWithoutTokens, TestBuildCommandShowsAnUnknownCost, TestNewCommandShowsAnUnknownCost, TestLogsCommandShowsAnUnknownSpanCost, TestBenchScoreCommandShowsUnknownAndLegacyCost in tests/internal/cli |
| S08-080 | S08 part A example | The live status line shows phase, label, elapsed seconds and running total cost | 2 | DONE | tests/internal/services/shared/status_line_test.go TestStatusLineShowsPhaseLabelSecondsAndTotalCost, TestStatusLineShowsUnknownCostAsUnknown; tests/internal/cli/agentcommands/heartbeat_test.go TestChatScreenShowsTheStatusLine, TestStatusLineResetsLabelOnPhaseStartAndClearsOnPhaseFinished |
| S08-081 | S08 part A example | The status shows the framework line, for example crewai = crewai, ok | 5 | TODO | |
| S08-082 | S08 part A example | Bench compare prints a before and after score table (right framework, whole workflow works, web actions average) | 9 | TODO | |
| S08-083 | S08 part A unchanged | Logs and scores stay on the user's computer; results are shown in chat and files, no web page | 9 | TODO | |
| S08-084 | S08 part B order | Build order: section 1, section 2, section 4 baseline, section 3 | 9 | TODO | |
| S08-085 | S08 part B risk | Both old and new .forge paths are read for two releases | 31 | TODO | |
| S08-086 | S08 part B open question | Keep full logs of the last 10 runs (approved: yes) | 31 | TODO | |
| S08-087 | S08 tests | An unknown model gives unknown (split from S08-069) | 1 | DONE | tests/internal/services/shared/run_cost_service_test.go TestPriceRunWithoutAPriceOrTokensIsUnknown |
| S08-088 | S08 section 1 step 1 | Prices are refreshed weekly (split from S08-001) | 1 | DONE | tests/internal/services/shared/model_price_service_test.go TestRefreshModelPricesIfStaleFetchesOnlyAfterSevenDays; tests/internal/services/agent/agent_model_prices_test.go TestRunTurnRefreshesOldModelPricesOnTheFirstTurnOnly |
| S08-089 | S08 section 2 | The event schema version is raised and old event fields stay (split from S08-015) | 2 | DONE | tests/internal/adapters/eventadapters/event_types_v2_test.go TestCurrentEventSchemaVersionIsTwo, TestJSONLEventSinkReplacementEventHasTheCurrentVersion; tests/internal/services/shared/event_log_service_live_events_test.go TestEmitWritesVersionTwoWithTheOldFieldsAndTheNewOnes |
| S08-090 | S08 section 4 | New bench request: news email in all six frameworks | 9 | TODO | |
| S08-091 | S08 section 4 | New bench request: one webhook | 9 | TODO | |
| S08-092 | S08 section 4 | New bench request: one with a vague source, scored for questioning | 9 | TODO | |
| S08-093 | S08 section 4 | New bench request: one its framework cannot do, scored for honest refusal | 9 | TODO | |
| S08-094 | S08 section 4 | Six requests chosen from the current 20 tasks, each with one fixed framework | 9 | TODO | |
| S09-084 | S09 step 3 | A risk of 2 points gives at least number 3 (split from S09-012) | 11 | TODO | |
| S09-085 | S09 step 3 | Go, not the model, counts the points from the facts form | 11 | TODO | |
| S09-086 | S09 step 3 | The facts-form call uses thinking level off | 11 | TODO | |
| S09-087 | S09 part A | Forge never silently changes something the user asked for; it asks the user | 27 | TODO | |
| S09-088 | S09 part A unchanged | The number does not change how often Forge searches the web (S10 does) | 11 | TODO | |
| S09-089 | S09 part A unchanged | The user can change the number, and /effort still works for chat | 11 | TODO | |
| S09-090 | S09 step 3 | After two failed repairs Forge may ask to raise thinking and never raises alone | 27 | TODO | |
| S09-091 | S09 step 3 | Headless runs keep the number | 11 | TODO | |
| S09-092 | S09 order | Build order: 1, 2, 3, 4, 7, 6, 5, 8 | 27 | TODO | |
| S09-093 | S09 risk | A too-low number is caught by the step 6 plan check; Forge asks before raising | 27 | TODO | |
| S09-094 | S09 open question | The owner rates the ten bench requests 1 to 5 (approved: yes) | 11 | TODO | |
| S09-095 | S09 tests | A plan without approval is refused (split from S09-068) | 27 | TODO | |
| S09-096 | S09 tests | An extra weekly marketing report step is marked not asked for (split from S09-068) | 27 | TODO | |
| S10-067 | S10 facts | Remove the about 5 to 15 tool calls invitation from the researcher prompt | 10 | TODO | |
| S10-068 | S10 step 3 | max_turns is set to rounds + 2 as a safety net only (split from S10-023) | 10 | TODO | |
| S10-069 | S10 step 3 | Per-tool defaults are enforced: search_web 2, read_page 3 | 10 | TODO | |
| S10-070 | S10 step 4 | read_page returns at most 3,000 characters (split from S10-028) | 28 | TODO | |
| S10-071 | S10 step 4 | read_page lists links to related headings so the model can ask for one more part | 28 | TODO | |
| S10-072 | S10 step 4 | Keep the SDK WebSearch behind search_web if possible | 28 | TODO | |
| S10-073 | S10 tests | Two parallel calls cannot pass the limit (split from S10-050) | 10 | TODO | |
| S10-074 | S10 part A | The deep-research limit is used only on an explicit user request | 10 | TODO | |
| S10-075 | S10 order | Build order: 3, 2, 6, then 1, 5, 4 | 28 | TODO | |
| S10-076 | S10 risk | A too-few-searches miss is visible as unknown, and a must-have becomes a question | 28 | TODO | |
| S10-077 | S10 open question | 12 web actions is the normal limit (approved), tuned with the bench | 10 | TODO | |
| S11-050 | S11 part A key table | Keys for the user's services are asked after the build and before the tests | 7 | TODO | |
| S11-051 | S11 part A key table | Service keys are saved in the project .env; in n8n they go to its credential store | 7 | TODO | |
| S11-052 | S11 part A key table | The OpenRouter key is saved in .forge/credentials.json and stored in n8n own credential store; asked at forge login | 7 | TODO | |
| S11-053 | S11 part A unchanged | Forge's AI helper can still be switched to the Python version by a setting | 7 | TODO | |
| S11-054 | S11 part A unchanged | Forge changes nothing on the user's computer without a yes | 7 | TODO | |
| S11-055 | S11 part A example | The setup list prints each item with status, found and needed versions and a fix; it asks yes or no to install | 7 | TODO | |
| S11-056 | S11 order | Build order: steps 2, 3, 5 first, then 1, 4, 6; before step 1, empty capabilities already means run npm ci | 7 | TODO | |
| S11-057 | S11 risk | Measure the start-up time of the check | 7 | TODO | |
| S11-058 | S11 not verified | Determine whether the Python helper works without any Node, and record the finding | 7 | TODO | |
| S11-059 | S11 open question | A Python-only or Go-only Forge is not a goal now (approved) | 7 | TODO | |
| S11-060 | S11 tests | Node missing gives one item | 7 | TODO | |
| S11-061 | S11 tests | Node 20 gives one wrong_version item | 7 | TODO | |
| S11-062 | S11 tests | Helper folder missing gives one item | 7 | TODO | |
| S01-143 | S01 step 1 | After re-signing for a changed framework, the old product folder is kept | 4 | DONE | tests/internal/services/intake TestFrameworkChangeServiceYesWritesTheNewTargetAndSignsAgain |
| S01-144 | S01 step 1 | After re-signing, research answers about the old framework are not used | 4 | DONE | tests/internal/services/research TestLoadOrAnalyzeGapsReusesOnlyGapsOfTheSignedFramework, TestRunFacetsStartsAgainForAnotherFramework |
| S01-145 | S01 step 1 | ProductTarget.Version holds the pinned version; Hosting is this_computer, n8n_self_hosted or n8n_cloud | 4 | TODO | |
| S01-146 | S01 step 5 CrewAI | CrewAI reports used tokens from the result (today always 0) | 20 | TODO | |
| S01-147 | S01 step 5 Python | main.py gets a test mode next to --check and --run-once | 17 | TODO | |
| S01-148 | S01 step 5 right Python | Generated requirements.txt uses == pins, not >= | 6 | DONE | tests/internal/services/build/framework_versions_test.go TestGeneratedRequirementsPinEveryPackageWithDoubleEquals |
| S01-149 | S01 step 5 right Python | PYTHONPATH and VIRTUAL_ENV from the user's shell are not passed on | 6 | DONE | tests/internal/services/build/compile_service_python_environment_test.go TestCompilePythonLoadCheckGetsNeitherPythonPathNorVirtualEnv; deploy_service_python_environment_test.go TestPythonRunGetsNeitherPythonPathNorVirtualEnv |
| S01-150 | S01 step 5 right Python | Without uv, Forge says exactly what to install | 6 | DONE | tests/internal/services/build/pythonenv/python_finder_test.go TestFindPythonForWithOnlyPython315AndNoUvIsRuntimeMissing; product_environment_test.go TestPrepareProductEnvironmentWithoutAFittingPythonReturnsTheFindersError |
| S01-151 | S01 step 5 right Python | ADR for installing packages is written | 6 | DONE | docs/decisions/0010-install-packages-in-the-project.md exists; tests/internal/docs docs test |
| S01-152 | S01 step 5 right Python | The system Python is not changed | 6 | DONE | tests/internal/services/build/pythonenv/product_environment_test.go TestPrepareProductEnvironmentAfterAYesCreatesTheEnvironmentAndInstallsPins; validation live uv installs only inside scratch product folder |
| S01-153 | S01 step 5 right Python | .venv stays out of git and out of the file check of the export | 6 | DONE | tests/internal/services/build/python_export_environment_test.go TestPythonExportWritesAGitignoreForTheEnvironment, TestPythonExportRebuildKeepsTheEnvironment |
| S02-108 | S02 step 2 | block.json is the only block file the model sees | 16 | TODO | |
| S02-109 | S02 risk | No block is accepted without a cases.json with shared cases | 16 | TODO | |
| S02-110 | S02 step 1 | A setting value starting with = is refused | 16 | TODO | |
| S02-111 | S02 step 3 | Writers write no empty settings and no placeholder | 16 | TODO | |
| S02-112 | S02 step 3 | Writers write no secret values | 16 | TODO | |
| S02-113 | S02 step 3 | Same input gives the same bytes (deterministic writers) | 16 | TODO | |
| S02-114 | S02 step 3 | Keep today's stubs only for old specs without block | 16 | TODO | |
| S02-115 | S02 step 3 | Safe reading refuses any scheme except http and https | 16 | TODO | |
| S02-116 | S02 step 3 | Safe reading has a time limit and a size limit | 16 | TODO | |
| S02-117 | S02 step 3 | Safe reading refuses local addresses | 16 | TODO | |
| S02-118 | S02 step 4 CrewAI | role, goal and backstory come from new optional step fields, with a block default such as News editor | 20 | TODO | |
| S02-119 | S02 part A | n8n: Forge can send directly instead of approve-then-send, only if the user agrees | 19 | TODO | |
| S02-120 | S02 step 5 | n8n dataTable settings are confirmed when building | 19 | TODO | |
| S02-121 | S02 step 2 | The news email blocks of slice 16 each have their n8n mapping | 19 | TODO | |
| S02-122 | S02 step 2 | agent.task and approval blocks work inside CrewAI | 20 | TODO | |
| S02-123 | S02 step 2 | agent.task and approval blocks work inside LangGraph | 21 | TODO | |
| S02-124 | S02 step 2 | agent.task and approval blocks work inside Agent SDK | 22 | TODO | |
| S03-071 | S03 step 2 | Follow-up options: Go checks the number is 2 to 4 | 24 | TODO | |
| S03-072 | S03 step 2 | Follow-up options: Go checks each option's length | 24 | TODO | |
| S03-073 | S03 step 2 | Follow-up options: Go checks every URL's form | 24 | TODO | |
| S03-074 | S03 step 2 | A vague follow-up answer saves the slot as unresolved | 24 | TODO | |
| S03-075 | S03 step 2 | Signing is refused while a must-have source is unresolved | 24 | TODO | |
| S03-076 | S03 step 4 | The user can refuse one research gap by number; the others stay adopted | 24 | TODO | |
| S03-077 | S03 step 5 | In --answers runs, forge criteria are kept as notes and never block | 24 | TODO | |
| S03-078 | S03 step 5 | forge criteria are shown separately and dropped unless the user accepts them | 24 | TODO | |
| S04-071 | S04 step 3 | Focused researcher total time limit is 120 seconds | 29 | TODO | |
| S04-072 | S04 step 4 | Parts of a quote under 4 words must match exactly | 13 | TODO | |
| S04-073 | S04 step 4 | Quote parts must all be on the same page | 13 | TODO | |
| S04-074 | S04 step 4 | A batch of at most 10 facts per judge call | 13 | TODO | |
| S04-075 | S04 step 4 | At most 3 judge calls at a time through shared.RunBounded | 13 | TODO | |
| S04-076 | S04 step 4 | After the 3-minute limit, unchecked facts stay unverified | 13 | TODO | |
| S04-077 | S04 step 4 | After the 3-minute limit, the user is told how many facts are unverified | 13 | TODO | |
| S04-078 | S04 step 5 | The judge adapter no longer throws its events away (discardEventSink) | 13 | TODO | |
| S04-079 | S04 step 4 | Facts found by quote only are marked quote_checked | 13 | TODO | |
| S05-133 | S05 step 6 | repair_spec refuses a change of framework | 26 | TODO | |
| S05-134 | S05 step 6 | repair_spec refuses a change of schedule | 26 | TODO | |
| S05-135 | S05 step 6 | repair_spec refuses a change of spending limit | 26 | TODO | |
| S05-136 | S05 step 6 | repair_spec makes two tries per turn at most | 26 | TODO | |
| S05-137 | S05 step 6 | On failure in the copy, repair_spec saves nothing and returns the problems | 26 | TODO | |
| S05-138 | S05 step 4 | A remaining block can never be overridden in headless runs | 26 | TODO | |
| S05-139 | S05 step 4 | A block on the approval rule can never be overridden | 26 | TODO | |
| S05-140 | S05 step 4 | An override needs a typed reason saved as a gate record | 26 | TODO | |
| S05-141 | S05 step 5 | Patch operations set, remove, add_node, remove_node, add_edge and remove_edge each work and are tested | 25 | TODO | |
| S05-142 | S05 step 3 | Compile calls CheckSpec first | 8 | DONE | tests/internal/services/build TestCheckSpecAcceptsExactlyTheSpecsEveryTargetCompiles, TestBuildRefusalAfterAPassedCheckSaysItIsAForgeBug |
| S05-143 | S05 step 2 | Old specs with only when and no policy give an error at L1 | 25 | TODO | |
| S05-144 | S05 step 2 | Old specs with only when and no policy give a warning at L2 | 25 | TODO | |
| S05-145 | S05 step 6 | If spec.yaml was edited by hand, the next stage shows the difference | 26 | TODO | |
| S05-146 | S05 step 6 | If spec.yaml was edited by hand, the next stage asks once | 26 | TODO | |
| S03-079 | S03 step 3 | Check framework fit against the S02 block catalogue during intake, before research is paid for | 24 | TODO | |
| S07-104 | S07 part A what does not change | Not every model will work; S08 measures which do, S09 covers thinking and S10 covers tools | 30 | TODO | |
| S10-078 | S10 step 6 | Rounds without tools are for a wrong answer format | 10 | TODO | |
