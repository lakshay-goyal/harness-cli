# 006 · Never ask for credentials up front: build first, fill .env, then verify and simulate

> Status: **done** · Built as one owner change (no spec waves) · Decisions: [`decisions.md`](decisions.md)

## What it does

When a user asks Forge to build an automation ("draft a mail to my manager every Monday"), Forge builds the whole
workflow without ever asking for a password, API key, token or other credential. The credentials are named in the
spec (`secrets:`, environment names only) and the user fills in their values once, after the build, in `.env`.

```
forge new "draft a mail to …"     intake → research → design → build
                                   build writes .env.example and .env (empty values)
                                   ⏸ paused at verify: fill in GMAIL_USER, SMTP_PASSWORD in .env …
<user fills in .env>
forge resume                      checks every value is set → verify → simulate (with the .env values)
```

| Where | What changed |
|---|---|
| Intake | The `accounts` slot asks only which services the workflow uses, and says not to type a password or key. A reworded interviewer question that mentions a password, API key, token, secret, credential or similar is dropped and the slot's own text is asked (`asksForCredential`, `internal/services/intake/intake_service_guards.go`). |
| Agent profiles | `interviewer.md`, `researcher.md`, `architect.md` and `builder.md` say: never ask for a credential, never wait for one, never report a missing one as a gap; the architect lists every credential in `secrets` by environment name. |
| Build | After the export and before the `build_compiled` gate, `forge build` writes `.env.example` (names only, safe to commit), adds every missing name to `.env` as `NAME=` (owner-only file, existing lines kept byte for byte) and adds `.env` to the project's `.gitignore`. A spec without secrets writes nothing. `forge build` prints `Secrets: fill in … in <.env>` while a value is missing; `--json` has a `secrets` object (names only). |
| Build guard | Every `secrets` entry must be an environment name (`^[A-Za-z_][A-Za-z0-9_]*$`). Anything else (a pasted key, `A=B`, `#X`) stops the build with `invalid_secret_name` (exit 2); the message gives the entry's position, never its text. |
| Pipeline | Before verify and before simulate, `forge new` / `forge resume` write the secret files again (so a project built before this feature, or a spec that gained a secret, still gets them) and pause (exit 5, `pipeline_paused`) while a secret has no value in `.env` or the shell. The hint names the empty secrets, never a value. Only the pipeline is gated: `forge verify` and `forge simulate` run alone are not. `forge exec` (the unattended bench child) sets `SkipSecretsWait`: it still writes the files but never pauses, since nobody is there to fill them. |
| Simulate | The harness runs with Forge's environment plus the filled `.env` values; a value already set in the shell wins. Every `.env` value of three or more characters is replaced by `[REDACTED]` in the harness's stderr before the run is judged, so an echoed credential never reaches `result.json` or the terminal. |
| Deploy (live runs) | `forge runs start` (each scheduled tick and a manual run) and `forge approve` / `forge reject` read `.env` once per run, under the run lock. The required-secret check (R39 of feature 002) and node's environment both use Forge's environment plus the filled `.env` values; a value set in the environment wins. The scheduler entry still holds no secret value (D07): the values stay in `.env` (0600) and are read when the run starts. `.env` values are redacted in `runs/<id>/output.log` before S13's scanner runs. An unreadable `.env` ends the run `failed` with error code `secret_env_unreadable` and node never starts. |
| Deploy (live probe) | `forge probe` and `forge deploy --probe` check the spec's secrets against the same environment, give it to node, and redact `.env` values from node's output before the report is read. The update flow's workspace probe uses the live project's `.env`. |
| `.env` format | `NAME=value`, `export NAME=value`, `#` comment lines, CRLF line ends. A quoted value ends at its closing quote; an unquoted value ends before ` #` (quote a value that contains ` #`). |

## Files

- `internal/services/build/secret_env_file_service.go` — `SecretEnvFileService`: `WriteSecretEnvFiles`, `FindMissingSecrets`, `SecretEnvironment`.
- `internal/repositories/buildrepositories/secret_env_file_repository.go` — reads and writes `.env`, `.env.example` and the `.gitignore` line.
- `internal/models/buildmodels/secret_env_file.go`, `internal/apperrors/builderrors/secret_env_file_errors.go`.
- Wiring: `internal/app/app.go` (`App.SecretEnvFileService`, passed to build, simulate and the pipeline).

## Limits

- Verify (L1 tests, evals) runs on fakes and the user's OpenRouter key, so it does not receive the `.env` values.
- Only the harness's stderr is redacted. Files the generated workflow itself writes during the simulation (ledger,
  traces) are not scanned for `.env` values; the runtime's own redaction rules still apply there.
- The credential word list in intake is a heuristic: a rewording that hides the request in other words is not caught,
  but the interviewer profile also forbids it.

## Tests

- Unit: `internal/repositories/buildrepositories/secret_env_file_repository_test.go`,
  `internal/services/build/secret_env_file_service_test.go`, `internal/services/pipeline/pipeline_secrets_test.go`,
  `internal/services/simulate/simulation_secrets_test.go`, intake reword cases, build command and mapper tests.
- Deploy: `internal/services/deploy/deploy_service_secrets_test.go` (value only in `.env` reaches node and is redacted
  in `output.log`, environment value wins, blank `.env` value refused, unreadable `.env` fails the run) and
  `live_probe_service_secrets_test.go` (same for the probe, plus redaction of node's stderr detail).
- E2E: `tests/e2e/deferred_secrets_e2e_test.go` runs the real binary: `forge new` pauses at verify (exit 5) with
  `.env`, `.env.example` and `.gitignore` written; the test fills `.env` (one value with an inline comment, one
  quoted); `forge resume` runs to simulate passed, and no value appears in any output.
- The wave 9 e2e rows now export fake values for the scripted spec's two secrets (`waveNineFilledSecrets`), the
  "already set in the shell" path, so they still run every phase; their assertions are unchanged.
