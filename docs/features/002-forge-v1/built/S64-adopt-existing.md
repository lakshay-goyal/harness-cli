# S64 · adopt-existing: what was built

`forge adopt <path> [--kind auto|n8n|script] [--name <spec id>] [--json]` turns an existing automation (an n8n export or
a script) into a Forge spec and intent, saves them, and runs the first check (L0). It is a feature only: the command is
not registered in `root_command.go` and the service is not built in `app.go` yet. The next wire-wave spec (S68) does that.

## Files by layer
| layer | file |
|---|---|
| errors | `internal/apperrors/adopt_errors.go` (12 typed errors, spec §4.7) |
| models | `internal/models/adopt.go` (`AdoptFinding`, `AdoptPrompt`, `AdoptedWorkflow`, `AdoptOutcome`) |
| service (feature function) | `internal/services/adopt_service.go` (`Adopt`, intent builder, ordered save with cleanup, audit, L0) |
| service (checks) | `internal/services/adopt_service_guards.go` (`ValidateAdoptRequest`, start guards, kind, source read, spec and intent checks) |
| service (n8n) | `internal/services/n8n_importer.go` (decode, ids, connections), `n8n_importer_mapping.go` (reverse table of §4.3) |
| service (script) | `internal/services/script_inference.go` (architect call, strict proposal check, one repair) |
| command | `internal/cli/adopt_command.go` (thin command, text and `--json` output) |
| outside the Owns cell | `internal/services/intent_service_guards.go`: assumption slots may now contain dots (see decisions) |

## Rules
- n8n files never call a model. Nodes map by the §4.3 table; effects that are not clearly a read become `external_write`
  and are recorded as assumed. A parameter starting with `=` is an n8n expression: never copied, always a finding.
- Scripts are redacted, put in a data block and sent to the architect profile with an empty write allowlist; the answer
  is decoded strictly and repaired once in the same session.
- The adopted intent gets a default budget of 10 USD a month and failure policy `notify: forge status` on `run_failed`,
  both recorded as assumed, because the intent check (V26 and the failure-policy rule) requires them.
- An HTTP method that is an n8n expression is not clearly a read: effects become `external_write` (assumed).
  A node reached only by an error route gets no manual trigger edge.
- Adopt never overwrites: a started intake, an existing `intent.yaml`, `spec.yaml` or prompt file gives exit 4.
- Save order is prompt files, `intent.yaml`, `spec.yaml`; a failed write deletes what this run wrote (exit 1).
- After saving: audit `adopted`, then `VerifyService.RunVerification(TopLayer: "L0")`. Phases never move. An L0 error is
  returned unchanged (exit 6, 7, 9, 10) after the summary is printed.

## Data on disk
`prompts/<node>.md` (project folder), `intent.yaml` and `spec.yaml` (Forge folder), one audit line of kind `adopted`.

## Try it
```bash
forge init demo && cd demo
cp <repo>/internal/services/testdata/adopt/lead_reply.n8n.json .
forge adopt lead_reply.n8n.json          # summary, exit 0 or 6
forge adopt lead_reply.n8n.json          # exit 4: adopt would overwrite
```
Tests: `go test ./internal/services/ -run 'Adopt|N8nWorkflow|InferSpecFromScript'` and `go test ./internal/cli/ -run Adopt`.

## Open items
- T25 (real binary) belongs to wire-wave-8.
