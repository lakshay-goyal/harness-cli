# S58 review (fresh-context reviewer, 2026-11-28)

Checked against: S34 §4 (CompileTarget, CompileResult, ErrCompileSpecUnsupported/ErrRenderingTemplate/ErrWritingCompiledProject fields, outputPathFor, renderedFile, schemaToJSONSchema, tz reason text), S05 §4 (SpecNode tools/step_cap/covers/in/replay/effects, trigger types), S07 §4 (Event fields, stop reasons, payload names), S15 D20 pins, S04 `testutil.NewJobSearchIntent`, 06-contracts §2/§8 (runs/<run-id>/, run id form), 05 §8 safety, 08-workflow Owns. No CROSS-SPEC.md line targets S58.

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F1 | minor | §4.6 tool_guard | The SDK passes the tool use id to a hook callback as its second argument (`(input, toolUseID, {signal})`). `preToolUseHook` reads `tool_use_id` from the input only. | Not changed. Builder note: when `input.tool_use_id` is missing, read the id from the second argument. T26 can use the fake SDK to pass both. |
| F2 | minor | R23 / D06 | `data_egress` is enforced for `WebFetch` only. A `WebSearch` query, or an MCP tool input, can still carry data to a host that is not listed. | Not changed. Recorded as a limit for §9 at build time. The PRD gives egress no exact semantics for search queries. |
| F3 | minor | §4.6 connectors | `connectors.json` entries carry only `command` and `args`, and `env` is never set. An MCP connector that needs a token (for example `JOB_FEED_TOKEN`) depends on environment inheritance, which differs between SDK versions. | Not changed. S34 owns the `connectors.json` format. Suggest a later `env` map of `$NAME` references only, never values. |
| F4 | minor | 06-contracts §2 | `runs/<run-id>/agent_run.json` and `agent_events.jsonl` are not in the contracts file table. | Closeout: add a row (writer: the compiled agent-sdk project; reader: none yet, S41 Q01 later). |

Cross-spec names all match: S34 signatures; S07 `Event{at, run_id, type, data, schema_version}`, the five stop reasons and the payload field names; S15's pinned versions; the `-update` flag through `flag.Lookup` (D18), consistent with S57 D16. The hash is bare hex (`spec_hash` 64 hex, version `spec-<12 hex>`). §5 stays inside Owns plus the built doc. It reuses S34's errors and adds no error file. Safety holds: the agent is deny by default (`dontAsk`, allowlist and hook), inputs go in a fenced data block, secrets are names and values are redacted, and nothing runs live at compile time.

## Human decisions applied
| item | section | change |
|---|---|---|
| Q05 / D26 | header, §1 | Adds eval mode: `NewAgentSDKEvalRunner` produces agent eval runs for S54. Depends on S07 and S27 too. Source cited as `03-answers.json Q04/Q05, decisions D25/D26`. |
| Q05 / D26 | §2 R31–R38 (Go) | Constructor and dependency checks; request shape checks (`ErrAgentEvalInvalid`, exit 2); a node-only eval definition (trigger `manual`, no R02–R04/R09/R11); a throwaway sandbox (render, prompt, `eval_case.json`, empty `workspace/`, linked `node_modules`); one `node src/main.ts --eval-case` run through S34 `NodeRunner`; outcome checks from the final sandbox state (`output_schema`, `effects`); events appended through S07 in S54 §4.4's order with `OutcomeCheckPayload{Assertion, Passed, Message}`; judges isolated (no judge text, no `judge/` or `evals/` reads). |
| Q05 / D26 | §2 R39–R40 (TS), R20 | `--eval-case` mode with fixture MCP servers (S27 fixture rules), `cwd` set to the workspace, and a sandbox path guard on file tools. R20 notes the eval-mode `cwd` and `mcpServers`. |
| Q05 / D26 | §3 D03, D20–D23 | D03: one new error file with three errors on the existing exit codes 1, 2 and 9. D20: plain-parameter method set, so neither S54 nor S58 imports the other. D21: no live writes. D22: only the outcome checks S58 can prove. D23: events are appended only after a complete run. |
| Q05 / D26 | §4.3, §4.6, new §4.9 | Two more generated files (16 files, 15 templated). Usage text extended. §4.9 has the Go runner, helpers, errors table, an event example and the TS exports. |
| Q05 / D26 | §5, §6, §7 | Rows 5b, 5c and 6b. E42–E56. T39–T46 cover R31–R40 and their error paths. |
| Q05 / D26 | §8, §9 | §8: S61 wires the runner into S54 with a compile-time check; S54 picks the cases and S41 scores them. New Q08 (no authored outcome checks; a write-effects node with no schema stays `unknown`) and Q09 (which `node_modules` folder the sandbox links). |

`check_spec.sh` → ok.

VERDICT: pass
