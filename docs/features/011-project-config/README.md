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
    "framework": "python",
    "model": "deepseek/deepseek-v4.1-flash"
  },
  "answers": [
    {"slot": "schedule", "goal": "…", "question": "How often should it run? …", "values": ["every hour"], "answered_at": "2026-12-15T09:00:00Z"},
    {"slot": "framework", "question": "Which tool should Forge build it with? …", "values": ["python"], "answered_at": "…"}
  ],
  "decisions": [
    {"id": "design.pick", "slot": "design.pick", "question": "Pick one design variant", "values": ["A"], "answered_at": "…"},
    {"id": "agent.sign_intent", "question": "Sign the intent contract …?", "values": ["yes"], "answered_at": "…"}
  ]
}
```

- `framework` and `model` are the non-secret login choices. The OpenRouter API key stays only in
  `.forge/credentials.json` (never copied to `config.json`).
- `preferences` holds persistent login and user inputs (`framework`, `model`, and any slot value written there).
- `answers` mirrors every intake and `ask_user` answer, keyed by slot or question text.
- `decisions` records every question a stage asked through the agent prompter and the answer the user gave.

## Where it is used

| Where | What changed |
|---|---|
| Models / repository | `internal/models/sharedmodels/project_config.go`, `internal/repositories/sharedrepositories/config_repository.go` read/write `.forge/config.json` atomically and refuse a newer schema version. |
| Config service | `internal/services/shared/config_service.go` loads/saves the config, keeps preferences, upserts answers, removes forgotten answers, moves answers to a new goal and records decisions. A missing file is an empty config; a broken file is `ErrLoadingConfig` (exit 1), never silently overwritten. A failed write is `ErrSavingConfig` (exit 1). |
| `forge login` and `/login` | `LoginService.Login` saves the key in `credentials.json` and the model and framework in `config.json`. `SavedFramework` and `SavedAgentModel` read `config.json` first and fall back to `credentials.json`. |
| Project init | `forge init` creates `.forge/config.json` when missing, keeping login preferences written before init. |
| Intake | `applyConfigAnswers` runs before saved answers and before the interview. It fills every open slot from `config.json` (including the framework from login, matched case-insensitively against slot options) through the same `acceptAnswer` checks as a typed answer. The framework or any other provided input is therefore not asked again, even for a new or reworded goal. `forget_answers` and `change_answers` still force a question; `--answers` file runs ignore the config so the file alone decides. Every new accepted answer is mirrored to `config.json`. |
| Saved answers / `ask_user` | `SavedAnswerService` reads and mirrors the config's answers, so answers written by hand in `config.json` are reused and every new answer lands in both files. |
| Agent stages | `AgentService` wraps the prompter with `ConfigPrompter`: every answered question (signing, design pick, gap decisions, acceptance, updates, reflection, recipe promotion) is recorded in `config.decisions`. It returns the answer unchanged and never auto-answers a gate. |
| Agent prompt and tool descriptions | Tell the agent to read `.forge/config.json` first (then `.forge/answers.json`), never ask the framework picked at login again, and save `ask_user` answers in both files. |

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
- An `--answers` file run ignores `config.json` answers so headless runs stay deterministic.

## Tests

- `tests/internal/services/shared/config_service_test.go` — missing config, preferences, framework/model from login,
  answer replacement/forget/move, question lookup ignoring case/spacing, decision replacement, existing-file
  preservation on ensure, broken/newer schema, config prompter recording, config never stores the API key.
- `tests/internal/services/intake/config_answers_test.go` — framework from config never asked, config answers
  applied before asking for a new goal, forget still asks, `--answers` file ignores config, asked questions and
  answers recorded in config decisions.
- `tests/internal/services/agent/agent_config_test.go` — `ask_user` saves its answer and decision in config and
  reuses it from config; an unanswered prompter error records no decision.
