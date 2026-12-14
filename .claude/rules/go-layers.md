---
paths:
  - "internal/**/*.go"
  - "cmd/**/*.go"
---

# Go layer rules

| Package | Allowed | Forbidden |
|---|---|---|
| `cli` | build request, `Validate()`, call **one** service method, map to DTO, print | business rules, repositories, `os.Exit`, logging decisions |
| `requests` | fields + `Validate()` using `validators` | I/O, services |
| `validators` | one rule per function, returns `ErrInvalidInput` | domain knowledge |
| `services` | guards, decisions, repository calls, logging, typed errors | printing, flags, raw storage errors leaking out |
| `repositories` | model ⇄ bytes via `storage.FileStore` | logging, validation, decisions |
| `storage` | file I/O behind `FileStore` | domain types |
| `models` | structs + json tags + constants | methods with logic |
| `dtos` | output structs | models inside them |
| `types` | every exported interface and plain data type shared by layers, in files named after their layer/phase | implementation structs, behaviour methods, imports of services/repositories/adapters/storage/apperrors |
| `mappers` | pure `ToXxx` functions | I/O, errors |
| `apperrors` | typed errors with `Error()`, `ExitCode()`, `ErrorCode()`, `Unwrap()` | anything else |
| `app` | constructing and wiring | logic |
| `adapters` | interfaces to outside things (core, judge, node, web, scheduler) + implementations incl. scripted fakes; raw errors | business rules, logging, printing, SDK types above this package |
| `sidecar` | generic JSON-RPC 2.0 stdio client; the reader goroutine, write mutex, pending-call mutex and per-call channels of ADR 0005 | domain knowledge |
| `assets` | `//go:embed` files, one `<area>_assets.go` per area | logic |
| `cron` | pure schedule functions | I/O |
| `lintrules` | one L0 rule per file implementing `lintrules.Rule` | I/O, logging |

- Every layer is split into feature folders. `services/<phase>`, `apperrors/<phase>errors`, `repositories/<phase>repositories`,
  `models/<phase>models`, `dtos/<phase>dtos`, `mappers/<phase>mappers` and `cli/<phase>commands` use the same phases:
  `shared → intake → research → design → build → simulate → verify → deploy → monitor → pipeline → bench → adopt → execution → agent`.
  `adapters/<kind>adapters` is split by what it talks to (core, judge, scripted, deploy, prompter, process, web, event, openrouter).
- A service phase imports only phases **before** it in that chain (Go forbids import cycles; depguard
  `services-<phase>-imports-only-earlier-phases` checks it). A helper two phases need goes in the earlier one, or in `shared`.
- A command goes in `cli/<phase>commands`, where `<phase>` is the latest service phase it calls. Its constructor is
  exported (`New<Action>Command`) because `internal/cli/root_command.go` registers it.
- A model package imports only other model packages; a DTO package only other DTO packages. The `types` package imports only `models` (and `requests`) besides the standard library.
- A service depends on repository **interfaces** from `internal/types`, given through its constructor.
- A new domain's services are built in `internal/app/app.go` and its commands registered in `internal/cli/root_command.go`. In a wave program only the `wire-wave-N` spec edits those files (ADR 0006).
- Services depend on adapter interfaces through constructors. Adapters return raw errors; the service wraps and logs them.
- Pass data you already loaded. Don't re-fetch by ID. Never load inside a loop when one load would do.
