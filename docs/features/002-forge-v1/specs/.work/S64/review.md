# S64 review (fresh-context, stage 6)

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F01 | major | D10, §4.1, §4.2, §5, Q02 | D21: outcome types must live in `internal/models/adopt.go`. `AdoptOutcome.Verify *VerifyOutcome` (a services type) could not move to models as written. | New §4.1a `models/adopt.go` with `AdoptFinding`, `AdoptPrompt`, `AdoptedWorkflow`, `AdoptOutcome`; `Verify` replaced by `VerifyVerdict` + `ReportPath` copied from the S54 outcome (all the command printed); signatures and the command struct now use `models.*`; §5 row 1a; Q02 resolved. |
| F02 | major | R13, §4.3 row 6 | CROSS-SPEC (R11): S57 row 6 sets `promptType: define`; without it n8n reads `chatInput` and ignores `text`. The reverse read `text` always. | R13 reads `text` only when `promptType` is `define` and it is not blank; otherwise a placeholder prompt file, assumption `spec.nodes.<id>.prompt` and a finding (E40). E29 now uses a W07 cron example, since a chain without text no longer fails. |
| F03 | major | new R26, D11, §4.2 | CROSS-SPEC (R11): n8n parameter strings that start with `=` are expressions (S57 §4.5 refuses them for cron/model) but were copied into `model`, `cron`, `uses` and so on. Untrusted text became spec values (05 §8.1, §8.2). | R26 + D11: such a value counts as absent (default/assumed path) with an expression finding; one helper `n8nLiteral`; E41, E42; T08, T11 extended, new T11a. |
| F04 | minor | R09 | "has field `cronExpression`" did not match S57's shape `{field: cronExpression, expression}`. | Reworded to `field: cronExpression` and its `expression`. |
| F05 | minor | §4.3 row 4 | The row lists n8n type suffixes (googleSheets, twitter) while `uses` takes the catalog connector key (`google_sheets`, `x`). | Left as is: "connector key" is exact; builder takes keys from the S57 catalog. |
| F06 | minor | Q06 | The service reads the source and writes `prompts/` through FileStores, not a repository (go-layers: services do repository calls). | Left open: Owns has no repository file and D21 extended only models; same precedent as S51 `ProjectFileStore`. Possible later D-entry. |
| F07 | minor | D10 | The `--json` output struct lives in the command file, not `dtos/` + mapper. | Not changed: no dtos/mappers in Owns. |

S57 cross-check (S57 §4.3/§4.4 as of this review): catalog keys and types, row 1 cron shape, rows 2/3 triggers, row 6 chain + `lmChatAnthropic`, rows 8/9 wait vs human `resume: webhook`, row 10 data table all match the S64 reverse rows. Rows 12–15 are S64's extra core nodes (D01). Also checked: S13 `RedactText`/`NewSecretScanner`, S04 `Assumption`/`CheckIntent`, S05 `CheckSpec` and W07, S54 `TopLayer: L0` partial run (no phase calls), S57 `ErrN8nNodeTypesInvalid`, `N8nNodeTypesJSON`. No goroutines; errors only in `apperrors`. check_spec: ok.

VERDICT: pass
