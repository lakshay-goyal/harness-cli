---
name: plan
description: Plans ONE change against the repo's conventions before any code — lists every affected layer in order and shows reuse before proposing anything new. Use for small changes outside the full feature lifecycle, or to sanity-check a spec's section 5.
argument-hint: "<what you want to change>"
---

# plan: plan against conventions first

## Steps
1. Read `AGENTS.md` §3–§6 and `docs/architecture/overview.md`.
2. Search first. Launch `codebase-explorer`: "What existing code does <change> touch, and what can be reused?"
3. Go through **every layer in this order** and write what changes in each, or "none":
   ```
   | # | layer | file | new/changed/none | what | copies (reference example) |
   | 1 | model / file format      | internal/models/<phase>models/… |
   | 2 | migration needed?         | (migration skill)          |
   | 3 | errors                    | internal/apperrors/<phase>errors/… |
   | 4 | repository                | internal/repositories/<phase>repositories/…    |
   | 5 | storage                   | internal/storage/…         |
   | 6 | request + validators      | internal/requests/…        |
   | 7 | service + guards          | internal/services/<phase>/… |
   | 8 | DTO + mapper              | internal/dtos/<phase>dtos/…, mappers/<phase>mappers/… |
   | 9 | command                   | internal/cli/<phase>commands/… |
   | 10 | wiring                   | internal/app/app.go, root_command.go |
   | 11 | background work?         | (add-job skill)            |
   | 12 | tests: unit / command / e2e |                          |
   | 13 | docs                     | docs/features/…, docs/architecture/… |
   ```
4. List **Reuse** (path:line) and anything **new** (a new pattern, dependency or exit code) with a reason.
5. Show the plan to the human. Don't write code in this skill.
