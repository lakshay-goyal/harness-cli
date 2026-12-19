# 011 · One configuration file: `.forge/config.json`

> Status: **done** · Built as one owner change (no spec waves) · Decisions: [`decisions.md`](decisions.md)

## What it does

Before this change, `forge login` saved the framework only as the default answer of intake's framework question,
so intake still asked which framework or service to build with. Answers lived only in `.forge/answers.json`, and
the answers to every later stage (signing the intent, picking a design variant, research gaps, acceptance,
reflection, updates) were not in one project configuration file.

Now every project has one central configuration file, `.forge/config.json`. Forge reads it before asking anything:

```
forge login                  → .forge/config.json: framework = python, model = …
forge / start_project        → reads config.json first; framework is already answered, no question
forge ask_user / stages      → reads config.json and answers.json; every asked question is recorded in config.json
```

### `.forge/config.json`

```json
{
  "schema_version": 1,
  "framework": "python",
  "model": "deepseek/deepseek-v4.1-flash",
  "preferences": {
    "model": "deepseek/deepseek-v4.1-flash"
  },
  "answers": [
    {"slot": "schedule", "goal": "…", "question": "How often should it run? …", "values": ["every hour"], "answered_at": "2026-12-15T09:00:00Z"}
  ],
  "decisions": [
    {"id": "design.pick", "slot": "design.pick", "question": "Pick one design variant", "values": ["A"], "answered_at": "…"},
    {"id": "agent.sign_intent", "question": "Sign the intent contract …?", "values": ["yes"], "answered_at": "…"}
  ]
}
```

- `framework` and `model` are the non-secret login choices. The OpenRouter API key stays only in
  `.forge/credentials.json` (never copied to `config.json`).
- `framework` is fixed after the first login (feature 012). `config.json` is the only place that holds the choice,
  and the user changes it by editing the file; see "The fixed framework".
- One rule finds the framework (D75): `FrameworkFinder` in `internal/services/intake/framework_finder.go`. It takes
  `config.json` first, then the signed contract when its signature fits, and an old copy only when no contract file
  exists at all. The old copies are `preferences`, `answers` (in that order) and `credentials.json`. A contract that
  is unsigned, edited after signing or unreadable counts as a contract: no old copy is used then. The answer says where
  it came from. Login, the interview, the framework check and the status line all ask the finder; nothing else holds
  the rule. The interview never takes an old copy silently: it asks, and only an `--answers` file run uses the copy
  (with the notice that the file's own framework is not used).
- Loading and reading never write `config.json`. Only three things write the framework: login, signing, and the check
  before a stage or a run, which saves the signed framework when `config.json` has none and says so once ("No
  framework was saved in .forge/config.json ..."). A run that cannot write it only logs. Saving another answer
  (`RememberAnswer`) never writes the framework, and it deletes the old copies only once a framework is saved.
- At login: when a contract file exists but names no usable framework (unsigned, edited or unreadable) and
  `config.json` has none, login asks no framework question, saves only the key and the model, and says "The framework
  is settled when you sign the contract." (D89).
- `preferences` holds persistent login and user inputs (`model`, and any slot value written there).
- `answers` mirrors every intake and `ask_user` answer, keyed by slot or question text.
- `decisions` records every question a stage asked through the agent prompter and the answer the user gave.

## Where it is used

| Where | What changed |
|---|---|
| Models / repository | `internal/models/sharedmodels/project_config.go`, `internal/repositories/sharedrepositories/config_repository.go` read/write `.forge/config.json` atomically and refuse a newer schema version. |
| Config service | `internal/services/shared/config_service.go` loads/saves the config, keeps preferences, upserts answers, removes forgotten answers, moves answers to a new goal and records decisions. A missing file is an empty config; a broken file is `ErrLoadingConfig` (exit 1), never silently overwritten. A failed write is `ErrSavingConfig` (exit 1). |
| `forge login` and `/login` | `LoginService.Login` saves the key in `credentials.json` and the model in `config.json`; the first login also saves the framework there, and a later one keeps it. `SavedAgentModel` reads `config.json` first and falls back to `credentials.json`. |
| Project init | `forge init` creates `.forge/config.json` when missing, keeping login preferences written before init. |
| Intake | `applyConfigAnswers` runs before saved answers and before the interview. It fills every open slot from `config.json` (including the framework from login, matched case-insensitively against slot options) through the same `acceptAnswer` checks as a typed answer. The framework or any other provided input is therefore not asked again, even for a new or reworded goal. `forget_answers` and `change_answers` still force a question; `--answers` file runs ignore the config so the file alone decides, except for the framework: the saved one wins and a notice says so. Every new accepted answer is mirrored to `config.json`. |
| Saved answers / `ask_user` | `SavedAnswerService` reads and mirrors the config's answers, so answers written by hand in `config.json` are reused and every new answer lands in both files. |
| Agent stages | `AgentService` wraps the prompter with `ConfigPrompter`: every answered question (signing, design pick, gap decisions, acceptance, updates, reflection, recipe promotion) is recorded in `config.decisions`. It returns the answer unchanged and never auto-answers a gate. |
| Agent prompt and tool descriptions | Tell the agent to read `.forge/config.json` first (then `.forge/answers.json`), never ask the framework picked at login again, and save `ask_user` answers in both files. |

## The fixed framework (feature 012, slice 4)

- The interview saves an unsigned draft with no `target`; signing copies `framework` into `target` in `intent.yaml`
  (framework, version, hosting). The target is part of the signed hash. Design, build, simulation, verification and research copy it from the contract. No model writes it.
- Before every stage (research, design, build, verify, simulate, deploy, and each run) Forge compares `config.json`
  with the signed target. `FrameworkChangeService` does the check; the `PhaseService` wrapper
  `framework_checked_phase_service.go` calls it, so no stage can start without it.
- When they differ, the chat and `forge resume` ask whether to sign again for the new framework. With yes, the
  contract is signed again and research, design and build run again; `exports/<old framework>/` stays. With no, and
  where nobody can be asked, Forge stops with `framework_mismatch` (exit 6) and changes nothing. Only a person can say
  yes: an answer for `framework_change` in an `--answers` file does not count, and neither does an ended input. A yes
  piped to `forge -p` (for example `echo yes | forge -p ...`) counts as a person (D114).
- `gaps --refresh`, `gaps decide`, `design pick`, a partial verify (`--node`, or `--layer` below L4) and an acceptance in
  a simulate phase that is already running start no stage, so they call the check themselves.
- Steps that make something new (research to deploy) compare the hash of the contract too. A contract edited after
  signing, for example one whose `target` was deleted, is refused, also when every name agrees.
- A run of a deployed workflow compares only the frameworks: `config.json`, the signed target and
  `deploy/deployment.json`. A hand edit of another field of `intent.yaml` does not stop it. A `target` deleted after
  signing stops it, when the deployed spec still names one. An old project, whose spec names no target either, goes on.
  This also covers `forge approve`. `forge reject` is never checked, because it only stops something.
  Stage check and run check share one comparison (`compareFrameworks` in `framework_change_service.go`, with the
  table of every case in its comment). The run differs from the stage check in four ways: an `intent.yaml` that cannot be read is a warning for a run and an error for a stage (an old copy is never used instead); a contract without a
  `target` (made before feature 012) is compared with the deployment only, and a different framework in `config.json`
  is only logged (D62); a `config.json` that cannot be read or written is logged and the run goes on (D63); a
  `config.json` that names a different framework, with a signed `target`, stops the run with `framework_mismatch`.
  A stage still refuses a broken `config.json`.
- A service that is built without the check service reports `framework_check_missing` (exit 1) when it is used. It
  never means "no check". The deploy that restores the version before an update uses the explicit
  `NewUncheckedFrameworkService`, because that restore is never blocked.
- `forge status` and `project_status` add one line (`framework_notice` in JSON) when `config.json` names another
  framework than the signed contract, or cannot be read: `Framework  typescript (signed) · config.json says python,
  used only after you sign again`. This notice is not shown when they agree, or when `config.json` names none (D62,
  D63). Since feature 012, slice 5, the line `Framework   crewai = crewai, ok` (`framework_line` in JSON) is always
  shown once a contract is signed.
- When the contract names another framework (its `target`, or its framework answer in a draft) than the one chosen
  for the project (`config.json`, else the contract's own answer), signing asks once: "The contract says X, your
  settings say Y. Sign for Y?" (D89). A yes just given in the chat or in `forge new` counts, so it is not asked again.
  In a terminal the question is typed. With no person (no input, an answers file) signing stops with
  `framework_mismatch` (exit 6), names both frameworks and the way out, and signs and changes nothing. A contract
  that is signed already and unchanged is not asked about at signing: the check before a stage asks then.
- `forge status` and `project_status` show the project even when the run index (`deploy/runs.jsonl`) cannot be read:
  they add `Runs: could not be read: <reason>` (`runs_error` in JSON).
- After signing again for another framework, the runs of the workflow deployed before stop until the new one is
  deployed.
- A `target` in `spec.yaml` that is not the signed one stops every stage after design with `framework_mismatch`
  (exit 6). The message names the file. A spec without a target must be designed again.
- When `config.json` is missing or names no framework, Forge goes on with the signed one, says so once when the stage
  starts, and writes it back.
- A scheduled run that is stopped changes nothing but the run index: one `refused` entry per fire time, with the
  reason. `forge status`, `forge runs`, `forge monitor` and the agent's `project_status` show it.
- `forge update` checks before it starts and once more right before it undeploys. It never asks. The version that ran
  before always comes back without a check, also with `--abort`, and with the framework its deployment record had when
  the update started (`live_framework` in the update record), also when the contract was signed again since.
- The agent's `change_answers` and `forget_answers` refuse another framework before anything is asked or saved.
- Research for another framework is not used: the gaps and facets are made again, and design refuses them with
  `research_for_other_framework` (exit 6). Saved facets that name no framework are from before this change. They are
  used only when they belong to exactly this contract. When saved research is forgotten, a notice says so (it was only
  a log line before). Saved facets that name no framework are still forgotten after any edit that is signed again,
  because the old framework cannot be told from the file.
- A contract without a target is from before this change. It counts as its saved framework answer, or as TypeScript,
  and each stage says so when it starts.

## Files

- `internal/models/sharedmodels/project_config.go` — `ProjectConfig`, `ConfigAnswer`, `ConfigDecision`.
- `internal/repositories/sharedrepositories/config_repository.go` — `ProjectConfigRepository` for `config.json`.
- `internal/services/shared/config_service.go` — `ProjectConfigService`.
- `internal/services/shared/config_prompter.go` — `ConfigPrompter` records stage questions and answers.
- `internal/apperrors/sharederrors/config_errors.go` — `ErrLoadingConfig`, `ErrSavingConfig`.
- `internal/services/intake/config_answers.go` — intake applies config answers before asking.
- `internal/services/intake/saved_answer_service.go` — reads and mirrors answers in `config.json`.
- Wiring: `internal/app/app.go` (`App.ConfigService`, login, project init, intake, saved answers, agent).

## Limits

- The API key is deliberately not written to `config.json`; it stays in `credentials.json`.
- Changing a slot value in `config.json` by hand wins over `answers.json`; `forget_answers` asks that slot again.
- Decisions are recorded for audit and continuity; safety gates are still asked by their own tool in each run.
- An `--answers` file run ignores `config.json` answers so headless runs stay deterministic. Only the framework is
  taken from `config.json`; without one there, the file's framework becomes the first choice and is saved.

## Tests

- `tests/internal/services/shared/config_service_test.go` — missing config, preferences, framework/model from login,
  answer replacement/forget/move, question lookup ignoring case/spacing, decision replacement, existing-file
  preservation on ensure, broken/newer schema, config prompter recording, config never stores the API key.
- `tests/internal/services/intake/config_answers_test.go` — framework from config never asked, config answers
  applied before asking for a new goal, forget still asks, `--answers` file ignores config except the framework, asked questions and
  answers recorded in config decisions.
- `tests/internal/services/intake/framework_change_test.go`, `framework_stage_start_test.go` — the check before a
  stage: yes, no, nobody to ask, unknown name, edited target, and the line every started stage shows.
- `tests/internal/services/intake/framework_change_person_test.go`, `framework_spec_target_test.go` — only a person
  signs again, a missing config is written back, and a spec for another target is refused.
- `tests/internal/services/intake/framework_run_check_test.go`,
  `tests/internal/services/verify/framework_check_test.go` — what stops a deployed run, a partial verify and a resumed
  acceptance.
- `tests/internal/services/deploy/deploy_service_framework_check_test.go`,
  `tests/internal/services/monitor/update_service_framework_test.go` — stopped runs are recorded once, and an update
  never takes the live workflow down.
- `tests/internal/app/app_framework_check_test.go`, `tests/e2e/framework_fixed_paths_e2e_test.go` — the same rules
  with the real wiring and the real binary.
- `tests/internal/services/agent/agent_config_test.go` — `ask_user` saves its answer and decision in config and
  reuses it from config; an unanswered prompter error records no decision.

## Models per job (slice 30)

`.forge/config.json` may also have an optional `models` block: `default`, `design`, `build`, `review` and `stronger`.
A blank job uses `default`, and a blank default uses the saved login model, so old config files keep working. The
`stronger` model is used only after two failed repairs and only with a recorded yes (`FORGE_STRONGER_MODEL=yes` is also
required for a headless run); Forge suggests it only when the S08 bench pass table (`model_table.json`) passed that model.

The chat command `/models [job] [model id]` shows the five jobs and sets or resets one in `.forge/config.json` (a blank
model id resets that job to default). The `stronger` model is recorded with a `models.stronger` decision yes only after
the person answers yes; a headless run also needs `FORGE_STRONGER_MODEL=yes`.
