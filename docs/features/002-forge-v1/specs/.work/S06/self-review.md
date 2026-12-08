# S06 self-review (spec-reviewer list + 05/06/08)

| id | severity | section | problem | fix |
|---|---|---|---|---|
| F01 | minor | §4.2 | sentence about decoding was garbled | rewritten: decode into the model; fractional/`null` handling spelled out |
| F02 | minor | §4.4/§6 | reason `not valid JSON` was wrong for `[]`/`7` (valid JSON, wrong shape) | reason renamed `cannot decode: <cause>` everywhere |
| F03 | minor | R15 | a nil guard in a repository can read as validation | kept as Q01 with a safe default (no panic, no `null` file); it is a programming-error guard, not a user-input shape rule |
| F04 | ok | §5 | every file is inside the Owns cell; error tests placed in `research_repository_errors_test.go` (Q03) | — |
| F05 | ok | §4 | names match 06-contracts §5 S06 exactly; only additions (tags, SchemaVersion on Claim/ReferenceWorkflow, constants, errors) | — |
| F06 | ok | deps | relies only on S02 `AppendFile` (06-contracts §5 S02) and on S02 keeping `MemoryFileStore` complete | — |
| F07 | ok | §7 | every R01–R19 has a row; every error path (append/write/read failure, corrupt, version, nil) has a row; no e2e (no command) | — |

VERDICT: pass (no block or major). check_spec re-run after fixes: ok.
