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
Each recipe's keywords are in its front matter; every sample request of spec 4.3 matches its own recipe only.

## Deviation from spec text
`support/ticket-triage` first `known_limits` line now also says the tool limits and rules are re-verified at run time.
The spec text had no such wording, which its own test T05 requires. The entry count stays three.

## Try it
`forge recipes list` prints ten rows; `forge recipes show support/ticket-triage` prints the detail block.
