# S58 cases (summary; full tables live in the spec §2, §6, §7)
EARS: R01–R30 in the spec. Sources: S34 §4 (CompileTarget, errors, path mapping, stubs, goldens), S05 §4.1 (agent fields),
research R1–R3 (dontAsk + allowedTools + PreToolUse hook; maxTurns = step_cap + 1; mcp__server__tool; outputFormat).
Edge checklist applied: empty tools / duplicate tools / Bash / mcp grammar with "__" or dots; zero or two agent nodes;
other kinds; extra edges; bindings to non-trigger; unmappable fields; schema missing / not object; prompt with fences,
quotes, `<%`, unicode; recompile keeps prompt stub; write fails on 3rd file; template collision; *.test.ts skipped;
schedule trigger without tz; determinism; node missing (Go node tests skip = NOT RUN); TS: SDK not installed,
connectors.json missing or lacking a connector, step cap reached by parallel calls, tool outside list, WebFetch host
outside data_egress, timeout, structured output missing, error subtypes, secret value in tool input, bad --run-id, unknown flag.
Open questions (safe defaults): Q01 multi-node agent roots → refuse; Q02 blank model → SDK default (omit);
Q03 blank timeout → no timer; Q04 no per-run USD cap (maxBudgetUsd) ; Q05 compile-time `--check` for agent-sdk not run
by S34's CompileService → Go node test covers it; Q06 dots in connector names refused; Q07 schemaToJSONSchema signature.
