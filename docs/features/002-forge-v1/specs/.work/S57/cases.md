# S57 cases (summary; full tables in ../../S57-n8n-target.md §2, §6, §7)

## Design outcome
- Target name "n8n"; writes n8n/workflow.json (import), n8n/workflow.mock.json (same + pinData), n8n/compile-report.json (per-node status mapped|needs_setup, credentials to create, what was not carried over).
- Unsupported (refuse, write nothing, list ALL): agent, branch, map kinds; poll trigger; schedule with `every` only; edge cycle.
- Facts from n8n source/docs: node fields, connections by name, credentials {id:null,name}, pinData items {json}. Type ids/typeVersions/parameter shapes in one asset with docs URLs (unverified → Q01/Q02).
- Deterministic: ids are UUID-shaped from sha256(spec id + name); positions from DAG depth; encoding/json sorted maps.
- Untrusted text (prompts refs, rules, notes) only inside JSON strings (encoding/json); jsCode stubs embed rules via json.Marshal string literals.

## Edge-case checklist hits
empty edges; trigger-kind node present / absent; node named like the synthesized "Trigger" (impossible: ids lowercase); webhook trigger; manual; tz from intent; no tz anywhere (n8n instance default + note); unknown connector → HTTP Request; uses not mcp form (S34 rule) → unsupported; external_write → idempotency note; retry/rate_limit/egress → notes; llm without model; wait timeout 90m → 90 minutes, 2h → 2 hours, 36h → 36 hours, unparseable; human node; store; schema recursion depth; enum/format samples; rules with quotes/newlines/`*/`; write failure on 2nd file; asset JSON malformed/unknown kind entry at construction; output deterministic twice.

## Open questions
Q01 node type ids/typeVersions/credential types unverified; Q02 parameter shapes + settings.timezone; Q03 pin every non-trigger node; Q04 unsupported kinds list; Q05 no `every` conversion.
