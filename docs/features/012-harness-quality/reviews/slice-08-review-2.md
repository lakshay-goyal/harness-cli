# Slice 8, second review (13fbded7)

By the same code-reviewer as round 1, read only. Verdict: 0 blockers, 0 majors, 5 minors. F01 and F07 are closed.
4,144 cases (296 changes to two specs without a target, checked by the spec rules and all six targets) were compared
between c70692c and 13fbded7: nothing that was refused at c70692c is accepted now.

| id | severity | path:line | what happens | smallest fix |
|---|---|---|---|---|
| R01 | minor | `compile-target/definitions/definitions.go:207`, `internal/services/design/spec_service_guards.go:409` | An old spec with a node id over 100 characters built at c70692c for typescript, python, crewai and langgraph; now it is an error | A warning for an older spec, in both places |
| R02 | minor | `compile-target/compile_service.go:138`, `internal/services/verify/verify_service.go:240`, `internal/services/monitor/update_service_guards.go:271` | A warning is not always shown: build says nothing, verify shows no text, update drops it. An ignored `on_fail` text goes unreported | Return the warnings in `CompileResult`, print them in build, add them to the update result |
| R03 | minor | `internal/cli/designcommands/design_command.go:165` | `forge design --answers file` picks without a question, so the rename line is shown nowhere | Hide the line only when the terminal asked |
| R04 | minor | `compile-target/compile_service.go:228` | `explainMissedRefusal` counts warnings, so the "Forge bug" text can be lost | Count only problems that are not warnings, and one test |
| R05 | minor | `compile-target/README.md:44-48` | The exception for specs without a target is missing | One sentence |

Open question of the reviewer: adopt never sets a target in the spec. Does signing an adopted project, which gives the
contract a target, then fail `CheckSpecTarget`?

Not checked: `make verify`, the rest of the e2e package, race tests, `tsc` on an old project, running a generated project
with a free-text `on_fail` beyond `--check`, F02 to F06 again.
