# Slice 7: setup check

Ledger: all S11 rows. Spec: S11 (both parts). Depends on slice 6 (`FindPythonFor`) and slice 4 (login text).

## Facts (`I/` = internal/)
- Helper start: `I/sidecar/client.go:59-185`, time-out 30 s; `I/adapters/core_adapter_factory.go:39-190` (`SidecarEntryPathFor` `:76`, lazy adapter `:137`,
  the starter refuses without a key `:170`, so the check needs a key-less starter). Capability guard
  `sidecar_core_adapter_guards.go:56,108`; error `sidecar_errors.go:183`, also raised at `client.go:219`, `messages.go:82`.
- Hello: schema `sidecars/protocol/schemas/sidecar.hello.result.schema.json` (no extra fields; `protocol_files_test.go:166`), `conformance/01_hello.json`,
  `README.md:51`. TypeScript: `sdk_loader.ts:25-40`, `sidecar_host.ts:70,162-174`, `protocol_types.ts:8`. Python: `sdk_loader.py:43-49`, `main.py:17,37`,
  `sidecar_host.py:152`. Go type `I/types/sidecar.go:51`.
- `GuardNodeVersion` `compile-target/compile_service_guards.go:67`. `I/services/shared` may not import `compile-target` or `build`: use interfaces from `I/types`.
- Login end `login_command.go:83`; chat start `session_model.go:84,237`, `session_keys.go:205`; `forge -p` `session_command.go:44-100`; slash registry
  `I/commands/command.go:56` (copy `login_command.go`). `check_secrets`: `agent_tools.go:72,396`, `SecretEnvFiles` `secret_env_file.go:19`.
- Exit 9: `exit_codes.go:18`. README `:6-19`. Makefile `.PHONY` `:21`.

## Behaviour
The spec's steps 1 to 6 are exact; follow them. Decisions on top:
1. One check, run in order (no goroutines; no ADR allows them). Measure its time with the SDK installed and write it into S11.
   The helper's time-out for the check is 10 s; a time-out is `unknown` with a fix, not a crash.
2. The check also reads `unavailable.code`. No field: "reason unknown", same fix.
3. A request typed while something is missing gets the list again. `/login`, `/setup`, `/help` work.
4. The repair runs `npm ci` in the real helper folder after a yes; ready only when hello then announces `agent.run`. Never in `-p`.
5. `forge_core=scripted` (tests) skips the helper items, so existing e2e tests keep working without Node. With `-p` the list goes to
   the output and the exit code is 9.
6. Commands in texts use the full path of the running program.
7. `purpose` per secret name: from the connector that needs it, in plain words ("sends your email"); unknown: the step that uses it.
8. The saved log of the check holds no key and no path outside the Forge folder.

## Tests (red first)
| Row | Test |
|---|---|
| T1 | Each item alone in each status; two problems give two items; order fixed; n8n `not_needed` |
| T2 | Helper without SDK: first request never reaches a failing model stub; list names `npm ci` with the right folder |
| T3 | `-p` with a missing item: list, exit 9, no model call. `/setup` after a repair: ready without a restart |
| T4 | Hello with `sdk_not_installed`, `sdk_incomplete`, without the field; both helpers pass the new conformance cases |
| T5 | Repair: yes, no, folder not writable, no `npm`, `npm ci` fails |
| T6 | CrewAI with only Python 3.15: item at the start |
| T7 | Login shows the list, stays saved, exit 0; key line; `check_secrets` purpose; no text contains "does not support agent.run" |
| T8 | Log without key or foreign path |
| T9 | Makefile `setup`, README steps (checked by a text test) |

## Live proof (validator)
A fresh clone in a scratch folder: follow the README to a working first answer. Then move `node_modules` away: see the list.

## Out of scope
Asking for the n8n address (slice 24).
