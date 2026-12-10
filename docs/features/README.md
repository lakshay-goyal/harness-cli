# Features

Each feature gets its own folder, `<NNN>-<slug>/`, created by the `feature-init` skill. Each file in
the folder is owned by one skill. A file still holding the `<!-- PLACEHOLDER` marker means that stage has not run yet.

| # | Feature | Status | Folder |
|---|---|---|---|
| 001 | Project init & status (reference example) | done | [001-project-init](001-project-init/) |
| 002 | Forge v1 | in progress (`forge intake`, `forge intent sign`, `forge compile`, `forge gaps`, `forge design`, `forge diff`, `forge simulate`, `forge build`, `forge accept`, `forge report`, `forge deploy`, `forge undeploy`, `forge runs`, `forge logs`, `forge approvals`, `forge approve`, `forge reject`, `forge verify`, `forge monitor`, `forge history`, `forge rollback`, `forge recipes promote`, `forge update`, `forge adopt`, `forge claims`, `forge bench`, `forge new`, `forge resume`, `forge research`, `forge bench ab` available; wave 9 wired) | [002-forge-v1](002-forge-v1/) |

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
