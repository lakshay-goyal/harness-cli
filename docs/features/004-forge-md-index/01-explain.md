# Explain · forge init: git init and the FORGE.md index

## In one sentence
`forge init` makes sure the project folder is a git repository and writes a short `FORGE.md` index file at the project root. Every Forge agent then starts from that file, so it knows what the project is and where to look.

## Who it is for and why they care
- **The person using Forge.** One command leaves them with a ready project: version control is on, and a human-readable file states the goal.
- **Forge's agents (researcher, architect, builder, verifier …).** Today each agent starts with no map of the repo. It has to rediscover the layout every run, which wastes tokens and sometimes means changing the wrong place. A small, fixed entry point gives each agent the same starting map.
- **Keeping cost down.** The file is capped at 100 lines. It points to deeper files (the agent reads them only when needed); it does not paste them in.

## What changes for the user
| | Before | After |
|---|---|---|
| Run `forge init demo --goal "..."` in a plain folder | Only `.forge/state.json` is created; the folder is not a git repo | The folder becomes a git repo (if it was not one), `.forge/state.json` is created, and `FORGE.md` appears at the root with the goal |
| Run it in a folder that is already a git repo | Same as above | Git is left alone (no second `git init`) |
| Forge runs any agent later | The agent sees only its own phase prompt | The agent also gets `FORGE.md`: the project's goal, map, and where to make changes |
| Someone opens the project | No single "start here" file for Forge | `FORGE.md` is the start-here file, at most 100 lines |

## What already exists
- `forge init` command: reads `<name>` and `--goal`, validates, calls the project service — `internal/cli/sharedcommands/init_command.go:17`.
- Init itself only saves the project state file (goal included) — `internal/services/shared/project_service.go:43`, goal copied in `internal/mappers/sharedmappers/project_mapper.go:28`, stored as `ProjectState.Goal` in `internal/models/sharedmodels/project_state.go:81`.
- The goal is limited to 500 characters — `internal/requests/init_project_request.go:14`.
- Forge already has a file store rooted at the project folder (not `.forge/`), used for compiled output — `internal/app/app.go:65`, built at `internal/app/app.go:164`.
- Forge already runs outside programs through one adapter with a working directory, which tests can fake — `internal/adapters/processadapters/process_runner.go:73`.
- Forge already keeps a `.gitignore` inside `.forge/` so the login key is never committed — `internal/repositories/sharedrepositories/credentials_repository.go:76`.
- Agent runs are started with the project folder as their working directory — `internal/adapters/coreadapters/core_adapter.go:47`, set in `internal/app/app.go:636`.
- Most builder agents can read files themselves (Read, Glob, Grep), but the interviewer and the judges cannot — `internal/assets/profiles/interviewer.yaml:7`, `internal/adapters/judgeadapters/core_judge_adapter.go:73`.
- Each phase builds its own system prompt; many go through one shared lookup — `internal/services/shared/profile_service.go:115`.
- Nothing in the code runs git, detects a `.git` folder, or reads/writes any project index file today (searched; no hits).
- Tests currently assert that init writes nothing to the project folder — `internal/cli/cli_test.go:188`. Many end-to-end tests run `init` in a temporary, non-git folder — `tests/e2e/forge_e2e_test.go:63`.

## What is left to build
- Detect whether the project folder is already inside a git repository.
- Run `git init` when it is not, and decide what happens when git is missing or fails.
- Write `FORGE.md` at the project root with the goal and an index of where to look.
- Keep `FORGE.md` at or under 100 lines, including when it is edited later.
- Decide what happens when `FORGE.md` already exists before init.
- Give `FORGE.md` to every agent run (or to the agreed set of agents).
- Keep `FORGE.md` true as the pipeline moves on (new phases produce new files worth pointing to).
- Show the user what init did (git initialised or not, `FORGE.md` written).

## Words that need a precise meaning
- **FORGE.md** — the index file at the project root. Not the same as `.forge/` (Forge's private state folder).
- **Index / entry point** — a file that *points* to other files and says what each is for, rather than copying their content.
- **Project root** — the folder `forge init` ran in (`FORGE_PROJECT_DIR`, default `.`).
- **Already a git repo** — the folder itself has `.git`, or it sits inside a parent folder that does.
- **Every agent** — which runs count: builder agents only, or also the interviewer and the judges (who are kept isolated on purpose).
- **100 lines** — a hard cap that Forge enforces, or guidance for whoever edits the file.
