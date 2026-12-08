# S65 self-review (spec-reviewer list + 05/06/08)
| id | severity | section | problem | fix |
|---|---|---|---|---|
| F01 | major | §2 R24, §6 E03 | A bare Cobra NoArgs error maps to exit 1 (execute.go:48 → ExitCodeFor), not 2. | Fixed: Args check returns ErrInvalidInput field `arguments` (D16, S56 E32 pattern). |
| F02 | minor | §7 T22 | e2e relied on AllowLoopbackForTests, which the real binary may not expose. | Fixed: seed S31's page cache instead. |
| F03 | minor | §3 | Every decision has a source (PRD §, contracts, dependency spec, research #). Unsourced choices are Q01–Q06. | none |
| F04 | minor | §5 | Only Owns files + implicit errors file + built/ doc; no hot spot touched; S51/S63 untouched (decorator + audit contract). | none |
| F05 | minor | §4 | Depends on S03 ListAudit, S05 GetSpec, S08, S21 FindLatestReport, S51 DeployService — all earlier waves, names grepped from their §4. | listed in report |
| F06 | minor | scope | Deploy re-check runs agent calls during deploy (cost/time); accepted per PRD §16 "re-check on deploy". | noted as risk |
VERDICT: pass (no open block/major). check_spec re-run: ok.
