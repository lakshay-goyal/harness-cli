# S01 · Build the framework the user picked, and prove it

> Status: draft · Depends on: nothing · Needed by: every other spec
> Covers: TypeScript, Python, n8n, CrewAI, LangGraph and Agent SDK
> Part A is the product description. Part B is how to build it.

## Part A: In simple words

### The problem

You can choose six frameworks: TypeScript, Python, n8n, CrewAI, LangGraph or Agent SDK. But Forge always builds a
**TypeScript** project first. It converts this to your framework only at the very end.

You chose n8n. One TypeScript test failed, so the converting step never started. You got 73 TypeScript files and no
n8n workflow. **The same would happen with Python, CrewAI, LangGraph and Agent SDK.**

Research, design and testing also never look at which framework you chose.

### The fix

1. **Build directly in your framework.** No TypeScript project first.
2. **Check your choice at every stage** with a fixed check. It is normal code, not AI, so it gives the same answer every
   time.

### How the check works

**You choose the framework once, in `forge login`.** This choice always wins, also when your request names another
framework. Forge copies it into `intent.yaml`, and you sign that file. At the start and end of each stage, Forge compares
it with what it is really building.

| Stage | What Forge compares with `intent.yaml` |
|---|---|
| Start | Your login choice in `.forge/config.json` |
| Research | The framework the questions are about |
| Design | The framework the design is for |
| Build | **The real files in the folder** |
| Test | The program that was really started |
| Delivery | The files you receive |

- **Same:** Forge continues.
- **Different:** Forge stops and tells you. It never switches by itself.

### Example

```
Framework check: you asked for crewai
  login ........... crewai   ok
  intent.yaml ..... crewai   ok (signed)
  research ........ crewai   ok
  design .......... crewai   ok
  build folder .... python   STOPPED

The build folder has a Python project without CrewAI. Nothing was marked as done.
```

### What you get for each framework

| You choose | Today | After |
|---|---|---|
| TypeScript | Built and tested | The same |
| Python | Converted at the end, not tested | Built directly and tested |
| CrewAI | Converted; each AI step is one agent without a real role | Named agents with clear roles, tested |
| LangGraph | Converted; the graph is one straight line | A real graph with branches, tested |
| n8n | Mostly empty steps | A complete workflow, imported and tested |
| Agent SDK | Only works for one single agent | Agents inside a full workflow, with approval |

### What you will see

- "Framework: CrewAI (from your login)" at every stage.
- If your framework cannot do something, you hear it during design, not at the end.
- `forge login` tells you clearly that the choice is fixed:

```
Framework for this project: crewai. It cannot be changed here.
To change it, edit "framework" in .forge/config.json yourself.
Names you can use: typescript, python, n8n, crewai, langgraph, agent-sdk
```

- If you edit that file, Forge notices it. It asks you to sign again, then makes a new design and a new build.

### The right Python version, without work for you

CrewAI does not work with every Python version. The current one needs Python 3.10 to 3.13. The normal `python3` on your
computer is 3.15, so CrewAI cannot be installed with it.

**The fix:** Forge no longer takes "the normal Python". It looks for a version that fits your framework and uses it only
inside your project folder. Your computer's own Python stays as it is.

```
CrewAI needs Python 3.11 to 3.13. Found Python 3.12 on this computer.
May I set it up inside this project folder?   yes
Ready: Python 3.12, CrewAI 1.15.52
```

If there is no fitting version, Forge can download one after you say yes. This check runs **before** research, so you do
not pay for work that cannot run.

### What does not change

- One project has one framework.
- "Agent SDK" means the Claude Agent SDK for TypeScript, as today.

---

## Part B: How to implement it

### What the code does now

| Fact | Where |
|---|---|
| The six names are one closed list | `FrameworkOptions()` in `internal/models/intakemodels/intent_contract.go` |
| The choice is stored as an assumption with the slot `framework` | `FrameworkOf` in `internal/services/intake/framework_choice.go` |
| A missing value counts as TypeScript, without a message | `FrameworkOf` |
| An unknown name edited by hand into the config becomes TypeScript, without a message | `frameworkOrDefault` in `internal/services/shared/login_service.go` |
| **Pressing Enter at the framework question of a second `forge login` saves TypeScript** over the earlier choice. The question offers the fixed default, not the saved value | `login_command.go:64`, then `SetPreferences` in `login_service.go` |
| The framework is stored in up to four places: `framework`, `preferences` and `answers` in `config.json`, and `credentials.json`. An entry in `answers` beats `framework`, so a manual change can have no effect | `FindAnswerForSlot` in `internal/services/shared/config_service.go` |
| The chat can change it too, with `forget_answers` or `change_answers` | `startProjectDescription` in `internal/services/agent/agent_tools.go` |
| The login choice fills the slot before any question. This is the wanted behaviour and stays | `applyConfigAnswers` in `internal/services/intake/config_answers.go` |
| `Build` always compiles TypeScript first and exports last | `Build`, `compileAgainAndExport` in `internal/services/build/build_service.go` |
| Python code is a model translation of TypeScript code. It is not run against tests | `portOneBody` in `internal/services/build/framework_export_service.go`; D1673 of feature 005 |
| No code in the research, design, verify or simulate packages reads the framework | search for "framework" in those folders: no match |
| Verify and simulate start `node src/main.ts` | `llm_eval_service.go:53`, `simulation_service.go:294` |
| Agent SDK accepts one agent and one trigger, with no approval, rule or failure route | `compile-target/agent-sdk/guards.go` |
| Deploy checks only that the export's entry file exists, so an old export can pass this check | `guardFrameworkExportExists` in `deploy_service_guards.go` |

**This is a known limit, not an accident.** Decision D1671 of feature 005 rejected testing in every framework, because it
"would multiply the test surface by six". Step 4 answers that concern: the six frameworks share **three** runtimes.

### Step 1: Make the framework a real field

Add `internal/models/sharedmodels/product_target.go`:

```go
// ProductTarget names what Forge must hand over. It is fixed when the intent is signed.
type ProductTarget struct {
	Framework string `yaml:"framework" json:"framework"`                 // one of intakemodels.FrameworkOptions()
	Version   string `yaml:"version,omitempty" json:"version,omitempty"` // pinned version of n8n, crewai, langgraph or the SDK
	Hosting   string `yaml:"hosting,omitempty" json:"hosting,omitempty"` // this_computer | n8n_self_hosted | n8n_cloud
}
```

- Add it as `target` to `IntentContract`, `WorkflowSpec`, the saved research, `BuildResult`, the simulation result, the
  verify report and `deployment.json`. Use `omitempty`, so old files keep their hash and signature.
- **The login choice is the source of truth.** It is saved once, as `framework` in `.forge/config.json`. Go copies it into
  `target` in `intent.yaml`, where the user signs it. All later stages compare with the signed value. A model never
  writes either value.
- `FrameworkOf` returns an error for a missing or unknown value in new projects. Only an old intent, without `target`,
  may still mean TypeScript, and then Forge says so.
- `frameworkOrDefault` refuses an unknown name instead of replacing it, and lists the allowed names.

**The framework is fixed after the first login.** Change these places together:

| Place | New behaviour |
|---|---|
| First `forge login` and first `/login` | Ask for the framework. Say before the question: "This is fixed for this project after you press Enter." |
| Later `forge login` and `/login` | Do not ask. Keep the saved value and print the message from Part A. The key and the model can still change |
| Three lines piped in, with another framework | Save key and model, keep the framework, print the same message, exit 0 |
| `SetPreferences`, `RememberAnswer` | Refuse to replace a saved framework with another one |
| `start_project` with slot `framework` in `forget_answers` or `change_answers` | Refuse with the same message. Update the tool text and `internal/assets/agent/system_prompt.md`, so the chat gives this answer too |
| `forge login --help` | Remove "or with start_project" |
| Request text names another framework | Ignore it for the choice. Ask nothing. The line "Framework: crewai (from your login)" is always visible |

**One place only.** For the framework, read only the top-level `framework` key. Ignore copies in `preferences`, `answers`
and `credentials.json`, and stop writing them. For old files: if `framework` is blank, take the first copy that exists
and save it once. If both exist and differ, `framework` wins.

**After a manual change** of `config.json`, the next stage finds that it differs from the signed `intent.yaml`:

1. An unknown name stops Forge and lists the six names.
2. A known name gives: "You changed the framework from n8n to crewai. The contract and the design are for n8n. Sign again
   for crewai?"
3. After yes, Go writes the new `target`, the user signs, and design and build start again. Research answers about the old
   framework are not used. The old product folder is kept.
4. After no, or without a person (headless), Forge stops and changes nothing.

### Step 2: The framework validator

One pure function in `internal/services/intake/framework_match.go`. Every later phase may import this package. The
function uses no model, network or clock, and it reads no file.

```go
// FrameworkEvidence is one place that says which framework is in use.
type FrameworkEvidence struct {
	Stage     string // login | research | design | build | verify | simulate | deploy | run | report
	Source    string // "config.json", "spec.yaml", "exports/crewai/forge_workflow.json" …
	Framework string // "" means: nothing was found
}

// CheckFrameworkMatch returns an error unless every piece of evidence names the framework of the signed intent.
func CheckFrameworkMatch(intent *intakemodels.IntentContract, evidence []FrameworkEvidence) error
```

Rules:

1. The intent's framework must be one of the known names.
2. Compare exact lower-case names. `python` and `crewai` are different, although a CrewAI project is written in Python.
3. **Empty evidence is a failure**, never "probably fine".
4. An empty evidence list is a failure too, so a stage cannot pass by forgetting to collect it.
5. Report every mismatch in one error, not only the first.

**Read evidence from the product itself.** A label that Forge wrote can be wrong together with the product. So add
`DetectFramework(store, folder)` to `compile-target/`, with one detector per target:

| Framework | Folder | All of these must be true |
|---|---|---|
| typescript | project root | `package.json` has `forge.target: typescript`; `src/main.ts` exists; no Agent SDK dependency |
| python | `exports/python` | `forge_workflow.json` says `python`; `orchestrator.py` has `FRAMEWORK = "python"`; requirements name neither CrewAI nor LangGraph |
| crewai | `exports/crewai` | The same two labels say `crewai`; requirements contain `crewai`; at least one AI step exists |
| langgraph | `exports/langgraph` | The same two labels say `langgraph`; requirements contain `langgraph`; the graph is built from the design's edges |
| n8n | `exports/n8n` | `workflow.json` has `nodes` and `connections`; each node type is in the catalogue; there is no `src/` folder |
| agent-sdk | `exports/agent-sdk` | `package.json` has `forge.target: agent-sdk` and the SDK dependency; at least one step uses the SDK |

Every product must also carry the current spec hash. This catches an old folder from an earlier build.

**Where it runs.** One helper, `guardFrameworkMatches(stage)`, at the start and the end of each stage:

| Stage | Evidence | Catches |
|---|---|---|
| Every stage, first | `framework` in `config.json` | A manual change after signing |
| Signing | `target`, the assumption slot | Two different values in one file |
| Research | Target of the plan and of the saved result | Facts for another framework |
| Design | `spec.target`, the blocks used | A step with no version for this framework |
| Build, before | Build strategy name | A wrong or missing strategy |
| Build, after | `DetectFramework` and the spec hash | A wrong product, or an old one |
| Verify, simulate | The tested folder, and the name printed by the running product | Testing one product and delivering another |
| Deploy, each run | `deployment.json`, `DetectFramework` | A changed folder after the tests |
| Report | All of the above | "Done" without a full chain |

**Was the framework really used?** Files alone cannot prove it. Each runner therefore reports
`framework_steps: <number>`, counted where the framework is called. For CrewAI, LangGraph and Agent SDK the number must
be above zero in the full test run. If a design has no AI step, CrewAI and Agent SDK would do nothing. Say that during
design and offer plain Python or TypeScript.

**When it fails.** Stop the phase. Save an event `framework_check` with stage, expected, found and source. Do not repair
automatically, and do not let a setting or a model skip this check.

### Step 3: Tell every stage

Put one line at the top of every research, design, review and build prompt, from one function, `shared.ProductLine`:

```
Framework: langgraph 1.3 (Python 3.12). Build only for this framework. Do not propose another one.
```

Add a short fixed page per framework, `internal/assets/frameworks/<name>.md`, of at most 40 lines: what it is good at,
its limits, how steps map to it, and one correct example. It goes into the design and build prompts. This replaces the
knowledge a small model lacks or remembers from an old version.

The prompt line helps the model. The validator does not trust it.

### Step 4: Build directly, with three runtimes for six frameworks

```go
// BuildStrategy makes the product of one framework.
type BuildStrategy interface {
	Framework() string
	Build(ctx context.Context, run *BuildRun) (buildmodels.BuildResult, error)
}
```

| Runtime family | Frameworks | Shared | Different |
|---|---|---|---|
| Node | typescript, agent-sdk | run engine, approvals, retries, stores, tests | who runs an AI step |
| Python | python, crewai, langgraph | the same parts, in Python | who runs an AI step (CrewAI), who walks the graph (LangGraph) |
| n8n | n8n | n8n's own engine | everything |

- Every strategy follows the same order: check the framework, compile blocks (S02), run the whole workflow with sample
  data (S06), let the builder write the remaining parts, test each part, run the whole workflow again, check the
  framework.
- The builder writes Python for the Python family and TypeScript for the Node family. Remove the translation step
  (`portEveryBody`). It costs one model call per step, and its result is never tested.
- Keep tests small with **shared cases**: one JSON file per step, with input and expected output. A small test runner
  per family reads the same files. Cases are written once, not six times.
- Register the six strategies in `internal/app/app.go`. A missing one is an error, never a fallback to TypeScript.

### Step 5: Close the gaps of each framework

| Framework | Work |
|---|---|
| TypeScript | Move today's build into the Node strategy. Output stays the same |
| Python | Write code directly; add a test runner and a test mode to `main.py`, which today has only `--check` and `--run-once` |
| CrewAI | Named agents and tasks from the design; the right Python version; record used tokens, which are always 0 today |
| LangGraph | Build real branches from the design's edges in place of one straight line |
| n8n | Fill the settings, real connections, import check (S02) |
| Agent SDK | Put agents **inside** the Node run engine. Approvals, checks and failure routes then come from the engine. Keep the single-agent form as the simple case |

**The right Python.** Today all three Python frameworks use one command, `python3` (`DefaultPythonCommand` in
`internal/config/python_config.go`), and open requirements: `crewai>=0.80`, `langgraph>=0.2`. The user can only set
`FORGE_PYTHON_COMMAND` by hand. Forge never checks the upper limit of a version.

1. **One version file,** `internal/assets/frameworks/versions.json`:

```json
{"schema_version": 1, "frameworks": {
  "python":    {"package": "",          "version": "",        "python_min": "3.11", "python_below": ""},
  "crewai":    {"package": "crewai",    "version": "1.15.52", "python_min": "3.11", "python_below": "3.14"},
  "langgraph": {"package": "langgraph", "version": "1.3.4",   "python_min": "3.11", "python_below": "3.14"}
}}
```

   CrewAI itself allows 3.10, but Forge's own `main.py` needs 3.11. LangGraph has no upper limit, but lists only 3.11 to
   3.13 as tested, so Forge stays in that range. The generated `requirements.txt` uses `==`, not `>=`.

2. **Find a fitting Python.** Add `FindPythonFor(framework)` in `internal/services/build`. It starts each program with
   `--version` and takes the first one in the allowed range:

| Order | Where it looks |
|---|---|
| 1 | `FORGE_PYTHON_COMMAND`, if set. If it does not fit, stop and say why. Never replace it silently |
| 2 | The project's own environment, if it exists |
| 3 | `python3.12`, `python3.13`, `python3.11`, then `python3` |
| 4 | `uv python find '>=3.11,<3.14'`, if `uv` is installed |
| 5 | With `uv` and the user's yes: `uv python install 3.12`. Without `uv`: say exactly what to install |

   On this computer, places 1 to 3 find nothing that fits. **Place 4 finds Python 3.12**, which is already installed
   through `uv`. So place 4 is needed, not only nice to have.

3. **One environment per product:** `exports/<framework>/.venv`. Create it with the Python found and install the pinned
   packages there, after one yes. Do not change the system Python. Keep `.venv` out of git and out of the file check of
   the export. Do not pass `PYTHONPATH` or `VIRTUAL_ENV` from the user's shell, because they can load other packages.
4. **Use it everywhere.** Load check, proof, simulation and the scheduled run all start `.venv/bin/python`
   (`.venv\Scripts\python.exe` on Windows). Save the path in `deployment.json`, so a new system Python cannot break a
   running schedule.
5. **Do it early.** Find Python in the setup check of S11, right after login, and again before research. A missing
   version costs nothing then.
6. The load check passes only with `framework_available: true` and the pinned version. Without installation the result is
   "built, not run", never "done".

Installing packages is new for Forge, so it needs an ADR. The Agent SDK uses the same idea with `npm ci` and a fixed Node
range.

### Step 6: Later stages use the same product

`verify`, `simulate` and `deploy` get their program from one function, `productProgram(target)`, in place of the fixed
`src/main.ts`:

| Framework | Test run | Regular run |
|---|---|---|
| typescript, agent-sdk | `node src/main.ts --proof <case>` | this computer's scheduler |
| python, crewai, langgraph | `<environment>/python main.py --proof <case>` | this computer's scheduler |
| n8n | Test copy in a temporary n8n (S02) | n8n, after the user activates it |

Deploying n8n must no longer start the TypeScript project.

### Adding a framework later

A new framework is complete only with: a name in `FrameworkOptions`, a build strategy, a detector, block writers (S02), a
framework page, a pinned version, a product program and one bench request (S08). One test loops over
`FrameworkOptions()` and fails if any part is missing.

### Errors

| Error | Exit | When |
|---|---|---|
| `framework_mismatch` | 6 | Evidence and intent differ; lists stage, expected, found and file |
| `framework_not_proven` | 6 | No evidence, or `framework_steps` is 0 |
| `framework_has_no_strategy` | internal | A part is not registered |
| `framework_runtime_missing` | 9 | No fitting Python, Node, package or n8n; says what to install |
| `framework_is_fixed` | 2 | The chat or a command tries to change the saved framework; says which file to edit |

`unknown_framework` (exit 2) exists already.

### Tests

- **All pairs:** for each of the 6 frameworks, give the validator a product of each of the 6. Exactly 6 of the 36 pairs
  pass.
- Same input, 100 calls: same answer. A model stub that fails when called proves that no model is used.
- A CrewAI folder with all `crewai` lines removed from its requirements fails.
- An old export with another spec hash fails.
- "Build it in n8n" with the login choice `python` asks nothing and builds Python. The shown line says "from your login".
- A second `forge login` with Enter keeps the saved framework. Three piped lines with another one keep it too and print
  the message. Repeat both for `/login`.
- A manual change in `config.json` works even when `answers` holds an older framework.
- After a manual change the old signature is not accepted, and design and build run again.
- With only Python 3.15 and no `uv`, CrewAI stops before research. With `uv` and 3.12, it is found and used.
- `FORGE_PYTHON_COMMAND` pointing to 3.15 gives an error for CrewAI and works for plain Python.
- Editing `framework` in a signed `intent.yaml` fails the existing signature check first.
- Each strategy builds the demo design without calling another strategy.
- An old intent without `target` still loads with the same hash.

### Done when

- [ ] The news email request gives a working product in all six frameworks.
- [ ] No stage can finish without a saved `framework_check` result.
- [ ] A forced mismatch at each stage in the table stops the run.
- [ ] `make verify` passes.

### Order, risk and decisions

1. Steps 1 and 2 first. They are small, and they make every wrong product visible at once, also with today's build.
2. Then step 3 and "The right Python" of step 5. Both help today's builds too.
3. Then step 4: Node family, Python family, n8n. Agent SDK follows the Node family.

- **Until a strategy is finished,** its framework keeps today's path and is labelled "converted, not tested".
- **Needs ADRs:** direct build per framework (replaces D1671 and D1673), and installing packages.
- **Risk:** more code to maintain. Shared runtimes and shared cases keep it at three engines, not six.
- **Open question for you:** may Forge install packages in the project folder after asking once? Suggested answer: yes.
