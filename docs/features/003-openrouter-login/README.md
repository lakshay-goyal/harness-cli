# 003 · OpenRouter with per-user keys, and `forge login`

> Status: **done** · Built on the lean path (plan → test-first build → verify → review), not the full lifecycle ·
> Decision record: [ADR 0008](../../decisions/0008-openrouter-with-per-user-keys.md)

## What it does

Forge and the workflows it builds call models through **OpenRouter**, with the user's **own** API key. There is no
shared key and no environment variable that can hold one.

| Command | Args | Flags | Output | Exit codes |
|---|---|---|---|---|
| `forge login` | none (the key is read from standard input, never from an argument) | — | `Logged in to OpenRouter with key sk-or-v1-…cdef.` | 0 saved · 2 blank/odd key, an argument given, or key rejected by OpenRouter · 9 OpenRouter could not be reached · 1 the file could not be written |

```bash
forge login                 # paste the key when asked
forge login < key.txt       # or pipe it in
```

The key shows on screen while you paste it (hiding it needs a new dependency, `golang.org/x/term`, which needs an
ADR). Pipe it in from a file if that matters. `forge login` only checks the key (`GET https://openrouter.ai/api/v1/key`, no credits spent) and saves it. Nothing
else. Run it again to replace the key.

## Where the key goes

| Who | How it gets the key |
|---|---|
| Forge's agent calls (sidecar core, TypeScript and Python) | when the sidecar first starts: `ANTHROPIC_BASE_URL=https://openrouter.ai/api`, `ANTHROPIC_AUTH_TOKEN=<key>`, and blank `ANTHROPIC_API_KEY`, `CLAUDE_CODE_USE_BEDROCK`, `CLAUDE_CODE_USE_VERTEX`; `CLAUDE_CODE_DISABLE_TERMINAL_TITLE=1` (feature 012: no hidden title call) |
| generated TypeScript workflows (`runtime/llm_client.ts`) | read `<FORGE_DIR>/credentials.json`; SDK client with `baseURL`, `authToken`, `apiKey: null` |
| generated Agent SDK workflows (`src/forge/sdk_loader.ts`) | read `<FORGE_DIR>/credentials.json`; set the three variables on the process before the SDK starts |
| `forge bench` tasks, verify agent-eval sandbox | a copy in the task's / sandbox's own forge folder |
| verify llm evals, also inside a `forge update` workspace | Forge passes `FORGE_CREDENTIALS_DIR=<live forge folder>`; the eval runner reads it before `FORGE_DIR`. Update candidates share the live login service |
| scheduled runs | nothing extra: the scheduler already sets `FORGE_DIR`, the runtime reads the file there |

Model ids are translated only on the wire: `claude-opus-5-5` → `anthropic/claude-opus-5.5`. Ids with a `/`
(for example `openai/gpt-5`) are sent as they are. Using a non-Anthropic model this way is not tested end to end.

**Prices (since feature 012).** After the key is saved, `forge login` downloads OpenRouter's public price list (no key is
sent) to `~/.forge/cache/model_prices.json`. Every cost and the cost projection look there first, then in the Claude list
inside Forge, so a model such as `qwen/…` has a price. A failed download is only a warning (its error is `ErrRefreshingModelPrices`, code `model_prices_not_refreshed`, exit 1; the
old list stays in use). A download is refused, and the saved list kept, when the answer is empty, has less than half
of the saved models, or redirects to another address; a saved list dated in the future counts as old. Cost projection still fails
(`ErrUnknownModelPrice`) for a model that is in neither list.

## Files, by layer

| Layer | File |
|---|---|
| command | `internal/cli/sharedcommands/login_command.go` |
| request / validator | `internal/requests/login_request.go`, `validators.RequireNoWhitespace` |
| service | `internal/services/shared/login_service.go`, `login_service_guards.go` |
| adapter | `internal/adapters/openrouteradapters/` (key checker, model ids, sidecar environment) |
| repository | `internal/repositories/sharedrepositories/credentials_repository.go` |
| storage | `storage.SecretFileStore`, `LocalFileStore.WriteSecretFile` (atomic, 0600), `storage.AsSecretFileStore` |
| model | `internal/models/sharedmodels/credentials.go` |
| DTO / mapper | `internal/dtos/shareddtos/login_dto.go`, `internal/mappers/sharedmappers/login_mapper.go` |
| errors | `internal/apperrors/sharederrors/login_errors.go` |
| wiring | `internal/app/app.go` (login service, core key source, deploy, bench, agent eval), `internal/cli/root_command.go` |
| changed | `adapters/core_adapter_factory.go`, `coreadapters/sidecar_core_adapter.go`, `services/deploy`, `services/bench`, `services/verify/agent_sdk_eval_runner.go` |
| generated projects | `assets/typescript/runtime/openrouter.ts`, `llm_client.ts`, `project/src/main.ts`, `eval_runner.ts.tmpl`; `assets/agentsdk/project/src/forge/sdk_loader.ts`, `agent_options.ts`, `run_agent.ts`, `src/main.ts` |

## Rules it enforces

| Rule | Where | Error | Exit |
|---|---|---|---|
| key not blank, no spaces, ≤ 256 chars | `LoginRequest.Validate` | `ErrInvalidInput` | 2 |
| `forge login` takes no argument (and never echoes one) | `refuseLoginArguments` | `ErrInvalidInput` | 2 |
| OpenRouter must accept the key (401/403 = refused) | `guardOpenRouterAcceptsKey` | `ErrOpenRouterKeyRejected` | 2 |
| a check that cannot finish saves nothing (fail closed) | `guardOpenRouterAcceptsKey` | `ErrOpenRouterUnreachable` | 9 |
| a sidecar core needs a saved key | `NewCoreAdapterFromConfig` | `ErrNotLoggedIn` | 7 |
| deploying a workflow with llm/agent nodes needs a saved key | `guardLoggedInWhenSpecCallsAModel` | `ErrNotLoggedIn` | 7 |
| a corrupt or newer `credentials.json` | `SavedOpenRouterAPIKey` | `ErrLoadingCredentials` | 1 |
| disk failure while saving | `Login` | `ErrSavingCredentials` | 1 |
| the price list cannot be downloaded or saved (login still succeeds) | `RefreshModelPrices` | `ErrRefreshingModelPrices` (`model_prices_not_refreshed`) | 1 |

## Data

`.forge/credentials.json`, mode 0600, written atomically (an owner-only temp file, then a rename):

```json
{
  "schema_version": 1,
  "openrouter_api_key": "sk-or-v1-…",
  "model": "deepseek/deepseek-v4.1-flash"
}
```

`model` (D1695) is optional: a file without it means the default model. The framework is not saved here: its only
home is `framework` in `.forge/config.json` (feature 012). A `framework` in an older credentials file fills a blank
one in `config.json` once and is then ignored. The TypeScript and Python runtimes read only `openrouter_api_key`.

The first login asks the framework, after the line "This is fixed for this project after you press Enter." A later
`forge login` or `/login` does not ask it again: it keeps the framework, says how to change it, and still saves a new
key and model. The key check goes to the address in `FORGE_AGENT_API_BASE_URL` when it is set (https, or http on this
computer only), so login can be tested without OpenRouter. The check calls `<that address>/v1/key`. A proxy set in
`FORGE_AGENT_API_BASE_URL` that does not serve `/v1/key` therefore refuses every key at login, although the chat would
work through it. Leave the variable unset at login, or let the proxy answer `GET /v1/key` with 200 for a good key.

`.forge/.gitignore` gets the line `credentials.json` before the key is written; other lines are kept.

## Tests

| Behaviour | Test |
|---|---|
| 0600 atomic secret write, tightening an old 0644 file | `TestLocalWriteSecretFile…` (storage) |
| key saved and found; `.gitignore` written first and kept | `TestCredentialsRepository…` |
| key check: bearer header, 200/401/403, other status, no network, no redirects | `openrouteradapters/key_checker_test.go` |
| model id translation (Go, runtime TS, agent TS) | `TestToOpenRouterModel…`, `openrouter.test.ts`, `sdk_loader.test.ts` |
| login: accepted, refused, unreachable, save failure, replace | `login_service_test.go` |
| command output masks the key; never prints it; argument refused | `login_command_test.go`, `TestLoginWithAnArgumentDoesNotPrintIt` |
| sidecar env and not-logged-in core | `TestOpenRouterProcessSpecAddsTheOpenRouterEnvironment`, `TestNewCoreAdapterFromConfigNeedsASavedKeyForSidecarCores` |
| usage priced under the Forge id | `TestRunReportsUsageUnderTheForgeModelId` |
| deploy refuses without a key, only for model workflows | `deploy_service_login_test.go` |
| bench copies and scrubs the key | `bench_runner_service_login_test.go` |
| agent eval sandbox gets the key | `agent_sdk_eval_runner_login_test.go` |
| runtime client uses OpenRouter and the saved key only | `llm_client.test.ts` T30, T32 |
| agent records never hold the key | `run_agent.test.ts` "redacts the OpenRouter key" |
| real binary: login refuses blank input and arguments; model call says "run forge login" | e2e `login_e2e_test.go` |

## Not covered

- The real OpenRouter endpoint is never called by a test (Go tests need no network). The key check runs against a
  local test server.
- `output_config` (structured output) is sent as before; whether OpenRouter passes it through for every model was
  not checked against the live service.
- The n8n export still uses n8n's Anthropic chat node (follow-up).
