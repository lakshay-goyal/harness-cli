# S14 self-review (spec-reviewer list + 05/06/08)
| id | sev | section | problem | fix |
|---|---|---|---|---|
| F01 | major | §4.5 | email checklist item with `: ` decoded as a map (yaml.v3 strict decode in scratchpad) | quoted; all three blocks now decode with KnownFields(true) and pass §4.3 checks |
| F02 | major | §2 | ErrLoadingRecipes had no requirement | added to R03; T07 cites R03 |
| F03 | minor | §4.5 | `<title>` tripped check_spec | reworded |
| F04 | minor | §7 | R01 not in test plan | T05 covers R01 |
| F05 | minor | §3 | log content decision unsourced | D19 (05-architecture §8.3) |
| F06 | ok | §5 | only Owns files + built note; no app.go/root_command.go; wiring listed in §8 for S20 | — |
| F07 | ok | 06-contracts | Recipe/RecipeSlot/RecipeRepository/RecipeService/ForgeLock/LockedItem names kept; only additions | — |
| F08 | ok | S25 | leverage ≤ 89 keeps PRD §8 base order; intent_field `canary_runs` is in S25 §4.4 | — |
| F09 | ok | matcher | the three PRD §12 requests each score 4 for their own recipe and 0 for the others (worked by hand) | — |
VERDICT: pass
