# S57 n8n target: what was built

`forge compile --target n8n` turns a valid spec into an importable n8n workflow. The target is built and unit-tested;
it is not registered yet. Wiring (S61, wire-wave-7) must call
`services.NewN8nTarget(assets.N8nNodeTypesJSON, specService.SpecHash)` and add it to the `targets` list of
`NewCompileService`, then add the e2e test T18.

## Output (written to the compile output folder, in this order)
- `n8n/compile-report.json`: per node status (`mapped` or `needs_setup`) and notes, credentials to create, spec-level notes.
- `n8n/workflow.json`: the file to import into n8n (no pinned data).
- `n8n/workflow.mock.json`: the same plus `pinData` samples from each node's `out.schema`, for mocked manual runs.

## Files by layer
| layer | file |
|---|---|
| model | `internal/models/n8n_workflow.go` |
| errors | `internal/apperrors/n8n_errors.go` (`ErrN8nConstructsUnsupported` exit 2, `ErrN8nNodeTypesInvalid` exit 1) |
| asset | `internal/assets/n8n/node_types.json`, `internal/assets/n8n_assets.go` |
| service | `internal/services/n8n_target.go` (Compile and mapping), `internal/services/n8n_target_guards.go` (catalog and unsupported-construct checks) |
| goldens | `internal/services/testdata/golden/n8n/{x_posting,supported_kinds}/n8n/` |

## Mapping table (spec construct to n8n node)
| spec construct | n8n node (catalog key) | status | note |
|---|---|---|---|
| trigger `schedule` with `cron` | Schedule Trigger (`schedule_trigger`) | mapped | cron expression, spec time zone |
| trigger `webhook` | Webhook (`webhook`) | mapped | works only while the workflow is active |
| trigger `manual` (or no trigger) | Manual Trigger (`manual_trigger`) | mapped | |
| action on a known connector | the connector's own node (catalog `connectors`) | needs_setup | choose the operation; credential by name |
| action on any other connector | HTTP Request (`http_request`) | needs_setup | GET for read or no effects, POST otherwise; set URL and auth |
| llm | Basic LLM Chain (`llm_chain`) plus Anthropic Chat Model (`anthropic_chat_model`) | needs_setup | paste the prompt; choose a model if the spec has none |
| check, transform | Code (`code`) | needs_setup | stub that throws until the logic is written |
| wait | Wait (`wait`) | mapped, or needs_setup when the timeout cannot be read | |
| human | Wait (`wait`), resume by webhook | needs_setup | send the resume URL to the approver |
| store | Data Table (`data_table`) | needs_setup | choose the table and operation |
| poll or `every` trigger, agent, branch, map | none | refused | listed in the error; nothing written |

## Rules
- Unsupported: `poll` and `every` triggers, `agent`, `branch`, `map` nodes, malformed `uses`, text starting with `=`
  (`cron`, llm `model`), edge cycles. All reasons are listed; nothing is written.
- Credentials are references by name with `id: null`; no secret value is ever written.
- Ids are SHA-256 based, so the same spec always gives the same files.
- Code-node stubs throw until the user writes the logic; rule text is embedded only as JSON.

## Try it (after wiring)
`forge compile --target n8n --out n8n-out`, then import `n8n-out/n8n/workflow.json` in n8n and create the credentials
the report lists. Node type ids, versions and parameter names are unverified against a live n8n (spec Q01/Q02).
