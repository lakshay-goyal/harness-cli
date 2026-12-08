# S13 self-review (spec-reviewer list + 05/06/08)
| id | sev | section | problem | fix |
|---|---|---|---|---|
| F01 | major | §4 rules | prefix rules 1–7 matched inside words (`task-force-…` hit rule 2) | added `\b`; E09 row; verified with go run (scratchpad) |
| F02 | minor | §4 | `\|` in table cells could be copied literally | note added under the table |
| F03 | minor | §4 | awkward comment on FindLiteralSecrets | reworded |
| F04 | ok | §5 | only Owns files + built note; no hot spots | — |
| F05 | ok | D02 | logger→services import; services never imports logger (checked import graph) | recorded as D02 |
| F06 | ok | §3 | every decision has a source; marker/brace/command limits are Q01–Q04 | — |
| F07 | ok | §7 | every R01–R17 has a row; e2e handed to S20 (wire-wave-2) | — |
| F08 | ok | 06-contracts | names kept (ParseSecretReference, SecretScanner, NewRedactingHandler, RedactText); only additions | — |
Regex check: all 12 patterns compile in Go RE2; examples behave as §4 says.
VERDICT: pass (after F01–F03 fixes; check_spec ok re-run)
