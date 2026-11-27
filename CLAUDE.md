# CLAUDE.md

@AGENTS.md

## Claude Code specifics

- **Rules** in `.claude/rules/*.md` load automatically. Each one is scoped to the paths it applies to.
- **Skills** in `.claude/skills/` are the only way to do recurring work. Start feature work with
  `/build-feature`. For one change inside an existing feature, use the single skill (for example `/new-service`).
  The skill catalogue is in `.claude/README.md`.
- **Agents** in `.claude/agents/` are fixed personas (reviewer, fixer, explorer, edge-case finder,
  test writer, claim verifier). Skills launch them. Don't invent new ad-hoc personas.
- **Hooks**: Go files are run through `gofmt` after every edit, and dangerous shell commands are blocked.
- **Gates**: when a skill reaches a human gate (product questions, RFC approval), ask with
  `AskUserQuestion` and wait. Never answer a gate yourself.
- **State lives on disk**: before feature work, read the feature's `progress.md` and `decisions.md`,
  then `06-context.md`. Don't re-explore what is already written down.
