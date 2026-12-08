# S50 self-review (against .claude/agents/spec-reviewer.md and 05/06/08)

| id | severity | section | problem | fix |
|---|---|---|---|---|
| F01 | major | §6 E01 / R09 | E01 contradicted itself about the attention section for a blocked report with no items | R09 + rule under §6: non-passing verdict with empty list gets the `Verdict <word>: <meaning>` item — fixed |
| F02 | major | §4.2 / §4.5 | blank option meant "not given", so `--file ""` could not fail R19 | added ReportFileGiven / OutputFileGiven set from Flags().Changed — fixed |
| F03 | minor | §1 | `<title>` literal trips check_spec | written as "the title element" |
| F04 | minor | header | uses S13 RedactText and S02 ProjectFileStore beyond "Depends on: S21" | both earlier-wave 06-contracts entries; cited in D07/D08 |
| F05 | minor | §3 D10 | service writes through FileStore (no repository in Owns) | sourced precedent S34; recorded |

Checked: every R in §7; every error path has a row; only Owns files in §5 (+ built doc); no same-wave dependency;
no FuncMap, no trusted content types, no script; fail closed (unknown/error_infra/missing mandatory prominent);
e2e rows handed to wire-wave-6 (S53). check_spec re-run: ok.
