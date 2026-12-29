# Features

Each feature gets its own folder, `<NNN>-<slug>/`, created by the `feature-init` skill. Each file in
the folder is owned by one skill. A file still holding the `<!-- PLACEHOLDER` marker means that stage has not run yet.

| # | Feature | Status | Folder |
|---|---|---|---|
| 001 | Project init & status (reference example) | done | [001-project-init](001-project-init/) |
| 002 | Forge v1: the full pipeline, bench and headless exec | done | [002-forge-v1](002-forge-v1/) |
| 003 | OpenRouter with per-user keys, and `forge login` | done | [003-openrouter-login](003-openrouter-login/) |
| 004 | forge init: git init and the FORGE.md index | done | [004-forge-md-index](004-forge-md-index/) |
| 005 | Build the workflow in the framework the user picks (export + deploy) | done | [005-framework-export](005-framework-export/) |
| 006 | Never ask for credentials up front: build, fill `.env`, then verify and simulate | done | [006-deferred-secrets](006-deferred-secrets/) |
| 007 | `forge` is an agent: one chat session that runs the whole pipeline | done | [007-forge-agent-session](007-forge-agent-session/) |
| 008 | Never ask the same question twice: saved answers, plain questions, Tab to take a suggestion | done | [008-saved-answers](008-saved-answers/) |
| 009 | Stop the research rerun loop: judge model, fail-soft quote checks, honest run_research results | in progress | [009-research-loop-fixes](009-research-loop-fixes/) |
| 010 | Agent memory (global + project facts and procedures, episodes) and context engineering (grep/list/windowed reads, lossless + lossy compaction, `/compact`), end-of-session reflection, `/memory` | done | [010-agent-memory-and-context](010-agent-memory-and-context/) |
| 011 | One configuration file: `.forge/config.json` holds login choices, every answer and every stage decision and is checked before asking | done | [011-project-config](011-project-config/) |
| 012 | Better workflows for every framework, also with cheaper models | built, slices 1–31 | [012-harness-quality](012-harness-quality/) |
| 013 | Forge compared with Codex, OpenCode and Pi: 24 reports, a ranked backlog, and the improvements built from it | done | [013-harness-comparison](013-harness-comparison/) |

## The folder layout

```
<NNN>-<slug>/
├── README.md            feature card + stage status table        (feature-init, docs-writing)
├── 00-prd.md            the PRD or description, as given          (feature-init)
├── 01-explain.md        the PRD in plain words                    (prd-explain)
├── 02-requirements.md   one card per requirement                  (prd-requirements)
├── 03-questions.md      open product decisions                    (prd-grill-me)
├── 03-answers.json      the human's answers                       (prd-grill-me, GATE)
├── 04-diagrams.md       context, user flow, sequences, data model (prd-diagram)
├── 05-architecture.md   system map + package boundaries           (prd-architecture)
├── 06-context.md        what exists today, with path:line         (feature-exploration)
├── 06-contracts.md      commands, files, interfaces it touches    (feature-exploration)
├── 07-insight.html      one-page technical overview               (prd-insight)
├── 08-workflow.md       build order: tasks, waves, tiers          (feature-workflow)
├── specs/Sxx-<slug>.md          one spec per task                 (feature-spec / spec-orchestrator)
├── specs/Sxx-<slug>.tests.md    the test manifest                 (feature-tdd)
├── 09-rfc.md            the design doc to approve before building (feature-rfc, GATE)
├── reviews/Sxx-review.md        review findings + fixes           (feature-review)
├── reviews/branch-review.md     whole-feature review              (feature-review-branch)
├── insight/Sxx.html     what this spec really changed             (feature-insight)
├── progress.md          append-only log of every stage            (every skill)
└── decisions.md         append-only decisions + defaults taken    (every skill)
```
