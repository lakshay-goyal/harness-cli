# Questions · forge init: git init and the FORGE.md index

### Q01 · What happens when git is not installed or `git init` fails?
- Why it matters: many people (and every e2e test) run init in places where git might be missing; failing blocks them entirely.
- Options: A) warn, skip git, finish init (recommended) · B) fail init with a clear error, write nothing
- Default if unanswered: A
- Affects: R01, R03, R10

### Q02 · Does a folder inside a parent git repo count as "already a repo"?
- Why it matters: running `git init` inside an existing repo creates a nested repo, which hides files from the parent.
- Options: A) yes — inside any repo, skip `git init` (recommended) · B) no — only a `.git` in this exact folder counts
- Default if unanswered: A
- Affects: R01, R02

### Q03 · What if `FORGE.md` already exists when init runs?
- Why it matters: the user may have written one by hand; overwriting loses their work.
- Options: A) keep the existing file untouched and say so (recommended) · B) fail init · C) overwrite it
- Default if unanswered: A
- Affects: R04, R10

### Q04 · What goes in the Goal section when `--goal` is empty?
- Why it matters: the goal is optional today; FORGE.md must still be useful.
- Options: A) a placeholder line saying no goal yet and how to set it (recommended) · B) make `--goal` required for init
- Default if unanswered: A
- Affects: R05

### Q05 · Who keeps FORGE.md current as the pipeline adds files?
- Why it matters: an index that points to stale or missing files misleads the agents.
- Options: A) Forge refreshes its own marked section after each phase; anything the user writes outside it is kept (recommended) · B) written once at init; the user maintains it · C) Forge rewrites the whole file after each phase
- Default if unanswered: A
- Affects: R06, R09, R12
- **Answered by the human in the PRD addendum:** Forge adds the points automatically as the project grows.

### Q05b · Are lines the user writes in FORGE.md kept when Forge adds points?
- Why it matters: the user may add their own notes to the index.
- Options: A) yes — Forge only touches its own marked block; everything else is kept (recommended) · B) no — Forge owns the whole file
- Default if unanswered: A
- Affects: R12

### Q06 · What if FORGE.md grows past 100 lines (e.g. user edits)?
- Why it matters: the cap exists to protect agent context.
- Options: A) give agents only the first 100 lines and print a warning (recommended) · B) refuse to run agents until it is shortened · C) no check, the cap is only guidance
- Default if unanswered: A
- Affects: R07

### Q07 · Which agent runs receive FORGE.md?
- Why it matters: judges are kept isolated on purpose so they grade only the evidence in front of them.
- Options: A) every builder-side agent incl. the interviewer, but not the judges (recommended) · B) every agent run including judges
- Default if unanswered: A
- Affects: R08

### Q08 · How does an agent get FORGE.md?
- Why it matters: some agents (interviewer, judges) have no Read tool; asking the agent to read it costs a turn and may be skipped.
- Options: A) Forge puts the file's text into the agent's system prompt (recommended) · B) the prompt tells the agent to read FORGE.md itself
- Default if unanswered: A
- Affects: R08

### Q09 · Should init make a first git commit?
- Why it matters: a first commit gives later phases a clean baseline, but commits on the user's behalf may surprise them.
- Options: A) no — only `git init`, the user commits (recommended) · B) yes — commit FORGE.md and the `.forge` files that should be tracked
- Default if unanswered: A
- Affects: R01
