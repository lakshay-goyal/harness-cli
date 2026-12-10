# S82 built: Recipe library expansion

Content-only spec. No Go code changed.

## What was built
Seven new embedded recipes, so the library holds ten (sorted by id): `connectors/gmail`, `connectors/google-sheets`,
`email/cold-outreach`, `email/lead-follow-up`, `finance/invoice-reminders`, `jobs/job-search`,
`reporting/weekly-report`, `sales/lead-enrichment`, `social/x-posting`, `support/ticket-triage`.

## Files (asset layer)
`internal/assets/recipes/<domain>/<name>/RECIPE.md` for each new id. `internal/assets/recipe_assets.go` already embeds
the whole `recipes` folder, so no code change was needed.

## Rules
Every file follows S14 content rules plus R04 to R07: no base slot ids, no platform digits, only real recipe ids
named, unique keywords. Platform limits are written as "re-verify at run time".

## Keywords
Each recipe's full keyword list is in its front matter. Matching is S14 R10: the score is the sum of the word counts of
the keywords found in the request; the highest score wins and a tie gives no match.

| recipe | sample request | score |
|---|---|---|
| `sales/lead-enrichment` | Enrich new leads with company data from my sheet | 3 (`enrich` 1, `company data` 2) |
| `finance/invoice-reminders` | Remind clients about overdue invoices every week | 3 (`invoices` 1, `overdue invoices` 2) |
| `reporting/weekly-report` | Send me a weekly report of new signups every Monday | 3 (`report` 1, `weekly report` 2) |
| `support/ticket-triage` | Triage incoming support tickets and route them to the right team | 3 (`triage` 1, `support tickets` 2) |
| `email/cold-outreach` | Start cold outreach to new prospects with a personalised first email | 5 (`cold outreach` 2, `prospects` 1, `first email` 2) |
| `connectors/gmail` | Label and archive newsletters in my Gmail inbox | 1 (`gmail`) |
| `connectors/google-sheets` | Add a row to my Google Sheet whenever a form comes in | 2 (`google sheet` 2) |
| `email/lead-follow-up` | Send follow-up emails to leads in my sheet 3 days after first contact. | 4 (`follow up` 2, `emails` 1, `leads` 1) |
| `social/x-posting` | Post my content calendar to X three times a day. | 4 (`post` 1, `content calendar` 2, `x` 1) |
| `jobs/job-search` | Build me a job-searching agent that applies for me. | 4 (`job searching` 2, `job` 1, `applies` 1) |

Known limit (E11, Q03): matching counts words, so a two-word keyword beats a one-word one. `Enrich new leads from Google
Sheets` goes to `connectors/google-sheets` (`google sheets` 2) over `sales/lead-enrichment` (`enrich` 1). A pinned test
(T10) keeps this behaviour visible.

## Deviation from spec text
`support/ticket-triage` first `known_limits` line now also says the tool limits and rules are re-verified at run time.
The spec text had no such wording, which its own test T05 requires. The entry count stays three.

## Renamed S14 tests
Spec §7 T12 to T14 updated three S14 tests for ten recipes and gave them new names. No test was deleted. The S14 spec
and its test manifest still name the old tests until their owners update them.

| S14 row | old name | S82 row | new name |
|---|---|---|---|
| T05 | `TestEmbeddedRecipesPassEveryContentRule` | T02 | `TestEmbeddedRecipesPassEveryContentRule` (unchanged) |
| T08 | `TestListRecipesReturnsSummariesWithoutBodies` | T12 | `TestListRecipesReturnsTenSummariesWithoutBodies` |
| T25 | `TestRecipesListPrintsTableSortedByID` | T13 | `TestRecipesListPrintsTenRowsSortedByID` |
| T26 | `TestRecipesListJSONPrintsRecipeListDTO` | T14 | `TestRecipesListJSONPrintsTenRecipes` |

## Try it
`forge recipes list` prints ten rows; `forge recipes show support/ticket-triage` prints the detail block.
