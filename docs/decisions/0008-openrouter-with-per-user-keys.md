# 0008 · OpenRouter as the model provider, with each user's own key

- **Status:** accepted
- **Date:** 2026-12-11
- **Sources:** `docs/features/003-openrouter-login/README.md` · owner decision of 2026-12-11

## Context
Forge called Anthropic directly. Its own agent calls (sidecar core) and the workflows it generates read
`ANTHROPIC_API_KEY` from the environment, so whoever set that variable paid for every call. The owner wants each
user to bring their own key. There must be no central or shared key.

## Decision
- Every model call goes to **OpenRouter** (`https://openrouter.ai/api`, its Anthropic-compatible Messages API).
- The key is the user's own. `forge login` reads it from standard input, checks it with `GET /api/v1/key` (no credits
  spent), and only then saves it to `<FORGE_DIR>/credentials.json` (mode 0600). It also writes
  `<FORGE_DIR>/.gitignore` so git never picks the key up.
- **No other source of a key**: no `ANTHROPIC_API_KEY` fallback, no `OPENROUTER_API_KEY` variable, no built-in key.
  When no key is saved, every model call, every live run of a generated workflow and `forge deploy` of a workflow
  with llm or agent nodes stop with `ErrNotLoggedIn` (exit 7, "run `forge login`").
- Sidecar cores start with `ANTHROPIC_BASE_URL=https://openrouter.ai/api`, `ANTHROPIC_AUTH_TOKEN=<key>`, and
  `ANTHROPIC_API_KEY=`, `CLAUDE_CODE_USE_BEDROCK=`, `CLAUDE_CODE_USE_VERTEX=` (blank, so neither a key left in the
  shell nor a provider switch sends calls anywhere but OpenRouter). The key is read when the sidecar first starts,
  so commands that call no model never read `credentials.json`.
- Generated projects read the same file through `FORGE_DIR`. Forge's llm evals also pass `FORGE_CREDENTIALS_DIR` (the
  live forge folder), which the eval runner reads first, so an update workspace (`forge update`) finds the key that
  `forge login` saved in the live project; candidate Apps share the live `LoginService` for the same reason. This
  variable names a folder, never a key. The TypeScript runtime builds the Anthropic SDK client
  with `baseURL`, `authToken` and `apiKey: null`. Agent SDK projects set the three variables on their own process.
- Model ids stay Forge ids everywhere they are stored and priced (`claude-opus-5-5`). They become OpenRouter ids
  only on the wire (`anthropic/claude-opus-5.5`); an id with a `/` is sent unchanged. The rule lives in
  `openrouteradapters.ToOpenRouterModel` and, for generated projects, in `runtime/openrouter.ts` and
  `agentsdk/.../sdk_loader.ts`.

## Options considered
| Option | Good | Bad |
|---|---|---|
| keep `ANTHROPIC_API_KEY` from the environment | no change | a shared key is easy to set once for everyone |
| OpenRouter key from an environment variable | simple | same problem; not "taken by users only" |
| key saved by `forge login` in the user's home folder | one login for every project | the owner chose per-project |
| **key saved by `forge login` in the project's `.forge`** | each project names whose key it uses; no shared key | one login per project; the file must stay out of git |

## Consequences
- Supersedes the key handling of 002 specs S26 (runtime `ANTHROPIC_API_KEY`), S51 (deploy adds `ANTHROPIC_API_KEY`
  to the required secrets) and S77 D08. Those spec files are not edited; this ADR is the newer rule.
- A deployment saved before this change still lists `ANTHROPIC_API_KEY` in `required_secrets`. Run
  `forge undeploy` and `forge deploy` again to drop it.
- Bench tasks and the verify agent-eval sandbox get a copy of the key in their own forge folder.
- Forge needs network access to openrouter.ai for `forge login` and for every live model call.
- The n8n export still emits n8n's Anthropic chat node. Moving it to n8n's OpenRouter node is a follow-up.
