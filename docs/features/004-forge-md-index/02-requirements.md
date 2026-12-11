# Requirements · forge init: git init and the FORGE.md index

### R01 · Init makes the project a git repository
- **Priority:** must
- **Source:** 00-prd.md "it should first git init the repo if it is not"
- **What it means:** after `forge init`, the project folder is under git.
- **What we build:** when the folder is not in a git repo, init runs `git init` in the project root before writing anything else, and says so in its output.
- **How we keep it working:** unit (fake process runner sees `git init` with the project root), e2e (real binary in a temp folder → `.git` exists).
- **Open:** does "not a repo" include sitting inside a parent repo? (Q02)

### R02 · Init leaves an existing repository alone
- **Priority:** must
- **Source:** 00-prd.md "if it is not"
- **What it means:** never re-initialise or touch an existing repo.
- **What we build:** when the folder is already in a git repo, no git command that changes anything runs; output says git was already there.
- **How we keep it working:** unit (fake detects repo → no `git init` call), e2e (pre-made `.git` → unchanged).
- **Open:** none.

### R03 · Init behaves well when git is missing or fails
- **Priority:** must
- **Source:** implied by R01 — git may not be installed, and many existing tests run init in plain temp folders.
- **What we build:** a clear, typed outcome when `git` is not on PATH or `git init` fails.
- **How we keep it working:** unit (fake runner returns "not found" / non-zero exit), command test (message + exit code).
- **Open:** fail init, or warn and continue? (Q01)

### R04 · Init writes FORGE.md at the project root
- **Priority:** must
- **Source:** 00-prd.md "should add an FORGE.md in the main project as well"
- **What we build:** `FORGE.md` next to `.forge/`, written atomically, listed in init's output.
- **How we keep it working:** unit (memory project store holds `FORGE.md`), e2e (file exists after init).
- **Open:** what if `FORGE.md` already exists? (Q03)

### R05 · FORGE.md contains the project goal
- **Priority:** must
- **Source:** 00-prd.md "and put the goal there"
- **What we build:** the name and the `--goal` text appear in a "Goal" section.
- **How we keep it working:** unit (rendered text contains the goal), e2e.
- **Open:** what goes there when `--goal` is empty? (Q04)

### R06 · FORGE.md is an index that says where to look and where to change
- **Priority:** must
- **Source:** 00-prd.md "where to look to get a better context about the project and where exactly it should make the changes" · "act as an entry point or index file"
- **What we build:** fixed sections that point to files (for example the intent, spec, research, build output) with one line each on what they hold, plus a "where changes go" section.
- **How we keep it working:** unit (golden-file test of the rendered template).
- **Open:** none — the addendum answers Q05: Forge adds the points itself as the project grows (see R12).

### R07 · FORGE.md is at most 100 lines
- **Priority:** must
- **Source:** 00-prd.md "this file should be … in 100 lines so the context will not gets bloated"
- **What we build:** what Forge itself writes stays compact (≤ 100 lines in total for its own block). Per D07 the cap is guidance only: a file the user made longer is passed to agents as is, with no check, warning or truncation.
- **How we keep it working:** unit (Forge's own block after every phase has added its points is ≤ 100 lines).
- **Open:** none (Q06 → D07).

### R08 · Every Forge agent run gets FORGE.md as context
- **Priority:** must
- **Source:** 00-prd.md "whenever i am using my forge harness, then it should look into this forge.md file to gets all the context"
- **What we build:** the agent runs Forge starts receive `FORGE.md`, so the agent starts from it.
- **How we keep it working:** unit per phase (the run request contains the `FORGE.md` text), e2e with the scripted core (recorded prompt contains it).
- **Open:** do the judges and the interviewer get it too? (Q07) Inline it or tell the agent to read it? (Q08)

### R09 · Missing FORGE.md does not break existing projects
- **Priority:** should
- **Source:** implied by R08 — projects created before this feature have no `FORGE.md`.
- **What we build:** an agent run without `FORGE.md` proceeds exactly as today.
- **How we keep it working:** unit (no file → prompt unchanged).
- **Open:** should `forge status` or another command offer to create it? (Q05)

### R10 · Init output tells the user what happened
- **Priority:** should
- **Source:** implied by R01, R04 — the user should see that a repo and a file were created.
- **What we build:** init prints one line each for git (initialised / already a repo / skipped) and `FORGE.md` (written / kept).
- **How we keep it working:** command test on stdout.
- **Open:** none.

### R11 · FORGE.md starts small: 10–15 lines at init
- **Priority:** must
- **Source:** 00-prd.md addendum "initially u can just add 10-15 lines only"
- **What we build:** the file init writes is between 10 and 15 lines, whatever the goal length (a long goal is wrapped or shortened to fit).
- **How we keep it working:** unit (line count of the init file is 10–15, with empty, short and 500-character goals).
- **Open:** none.

### R12 · Forge adds index points to FORGE.md as the project grows
- **Priority:** must
- **Source:** 00-prd.md addendum "based on the project grow, my harness will automatically add more points in this md file"
- **What we build:** when a phase produces a file worth pointing to (intent, research, spec, build output, deploy …), Forge adds or updates one index line for it in FORGE.md, without duplicates and without going past 100 lines (R07).
- **How we keep it working:** unit per phase (after the phase, FORGE.md has its line exactly once), e2e (after a scripted run, FORGE.md lists the produced files).
- **Open:** are user edits outside Forge's lines kept? (Q05b) What happens when adding a point would pass 100 lines? (Q06)

| id | name | priority | test kind |
|---|---|---|---|
| R01 | Init makes the project a git repository | must | unit, e2e |
| R02 | Init leaves an existing repository alone | must | unit, e2e |
| R03 | Init behaves well when git is missing or fails | must | unit, command |
| R04 | Init writes FORGE.md at the project root | must | unit, e2e |
| R05 | FORGE.md contains the project goal | must | unit, e2e |
| R06 | FORGE.md is an index: where to look, where to change | must | unit |
| R07 | FORGE.md is at most 100 lines | must | unit |
| R08 | Every Forge agent run gets FORGE.md as context | must | unit, e2e |
| R09 | Missing FORGE.md does not break existing projects | should | unit |
| R10 | Init output tells the user what happened | should | command |
| R11 | FORGE.md starts small: 10–15 lines at init | must | unit |
| R12 | Forge adds index points as the project grows | must | unit, e2e |
