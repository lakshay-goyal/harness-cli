# S77 self-review (against .claude/agents/spec-reviewer.md and 05/06/08)

| id | severity | section | problem | fix / status |
|---|---|---|---|---|
| F01 | major | §5 | Adding `project/src/probe.ts` changes S34 goldens (`internal/services/testdata/golden/typescript/**`), which are outside the Owns cell. | Not silently taken: §5 note + Q04 (regenerate with `-update`, no hand edits, no wave-12 overlap). Escalated in the final report. |
| F02 | major | §4.9 | Changing `newDeployCommand`'s parameter type would break S53's registration until S85 merges (05 §3.3). | Fixed in draft: S51 signature kept; `newDeployCommandWithProbe` added (D11, R27). |
| F03 | major | §4.4 | `UpdateRecord` and the S63 status list are not owned, so neither can get a field or a constant. | `UpdateStatusProbing` lives in `live_probe.go`; the probe record links back with `trigger_detail` (D14). |
| F04 | minor | §3 D21 | Source was a vague spec name. | Fixed: cites internal/apperrors/validation_errors.go:6,12. |
| F05 | minor | §2 R26 | Probe-failure output is unclear when the probe failed with no record (infra error). | Fixed: "print the probe block (when a record came back)". |
| F06 | minor | §3 D18 | Wrong line citation. | Fixed: S34:236-240, :515. |
| F07 | check | §2/§7 | Every R01–R32 appears in §7, and every error path (E01–E30) has a row. | ok (check_spec ok). |
| F08 | check | 05 §8 | Fail closed (D05, R16), untrusted text as data (R07: messages never read; D09 patterns), secrets as names (R14, R32), no live writes (R01, R02, R05), judges unaffected. | ok |
| F09 | check | 06 | Exit codes only from §3; new file `probes/<run-id>.json`, new command and flag are additions; nothing renamed. | ok |
| F10 | check | 08 | Every §5 row is in the Owns cell (plus the implicit errors file, the `*.test.ts` files and built/ notes), except the F01 consequence. | ok, F01 open |
| F11 | check | invented decisions | Retry policy, timeout, update scope when only write nodes change, run lock, connectors source, tool_error, guard order all went to §9 Q01–Q08. | ok |

Verdict after fixes: no open block; F01 is a recorded open question for the orchestrator (Q04).
