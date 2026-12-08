# S57 brief · n8n-target

## Task row (08-workflow.md:82)
| S57 | n8n-target | REQ-F14 | S05, S34 | 7 | standard | Owns: `int/services/{n8n_target,n8n_node_mapping}*`, `int/models/n8n_workflow.go`, `int/assets/n8n/**`, `int/assets/n8n_assets.go`, `int/services/testdata/golden/n8n/**` |
Implicit (D16): `internal/apperrors/n8n_errors.go` (if typed errors needed). Plus built/S57 doc.

## REQ-F14 (02-requirements.md:28)
§8 phase 3 · n8n JSON and Agent SDK compile targets · Two more CompileTargets · Golden-file tests per target · S57, S58.

## SPEC-NOTES S57
n8n JSON CompileTarget: mapping table (trigger→Schedule/Webhook, action→node or HTTP Request, llm→AI node, check→IF/Code, human→wait/approval, store→data store), pinned data for mocked runs, credentials by name, unsupported constructs reported; golden tests; n8n format facts from official docs, cited.

## Contracts
- §1 `forge compile [--target typescript|n8n|agent-sdk] [--out dir]` — S34 owns command + TS target; S57 adds target.
- §5 S34: `CompileTarget{Name() string; Compile(spec, intent, out storage.FileStore) (models.CompileResult, error)}` in package services; CompileResult{Target, OutDirectory, Files, TemplatedFiles, LLMFiles, LLMOwnedFiles, KeptFiles, SpecHash, Checked, NodeVersion}.
- 05-architecture §3 rule 7: S34 owns the CompileTarget interface; S57/S58 add targets; wiring registers them.
- S64 (W8) adopt = reverse of S57 mapping: the mapping table must be exported/documented.

## PRD
§8 (line 377): n8n workflow JSON — non-developers, visual editor, reuses n8n connectors; "Pinned node data enables mocked runs"; v1.5. Line 143 deploy adapters cron · n8n · cloud fn (deploy is not this spec). §14 secrets are references (credentials by name).
## Answers / decisions: none specific.
