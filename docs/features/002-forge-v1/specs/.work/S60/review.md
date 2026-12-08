# S60 review (fresh-context reviewer, 2026-11-28)

Checked against: S14 §4 (Recipe incl. `ContentHash` bare hex and `Body`/`ContentHash` `yaml:"-"`, ForgeLock.Recipes, LockedItem, NewLockRepository/LockExists/FindLock, RecipeService), S06 §4 (Claim fields `Claim`, `Level`, `Facet`, `Sources[].URL`, `Status`, `Stale`; FindClaims; ErrResearchFileCorrupt), S02 decodeYAMLStrict/encodeYAML (repositories), S19 prompter rules (R15 terminal cleaning), decisions D16/D20, 05 §8, 08-workflow Owns (+ D20 extension for DTO/mapper). CROSS-SPEC.md line 9 is aimed at S60.

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F1 | major | §4.1 BaseHash, §4.5 example | (CROSS-SPEC) `BaseHash` was documented as `"sha256:<hex>"` and the example used the prefix. S14 `ContentHash` is now 64 lowercase hex with no prefix, so the R14/R19 comparison `BaseHash == ContentHash` would always fail and every pending proposal would turn stale. | The comment now says bare hex and the example drops the prefix. R22 and §4.2 gain the reason `base_hash must be 64 lowercase hex characters`, so a prefixed hash fails loudly instead of quietly going stale. T07 rows are added for a prefixed hash and a short hash. |
| F2 | minor | R05, R07 | The text said "claim text" and "source URLs" without naming the S06 fields. | Clarified as `Claim.Claim` and `Claim.Sources[].URL`. |
| F3 | minor | §4.1 | `PromoteRecipesRequest` lives in `services`, and its shape check is a service guard. The layer rule puts input structs and `Validate()` in `internal/requests`. | Not changed: Owns has no `requests` file, and R23 is tested. The closeout can move it if the team wants the strict layer. |
| F4 | minor | R15 / §4.5 | The question's `Why` holds the file location, a `\n` and diff lines. S19 R15 replaces control characters, newlines included, with spaces in the terminal, so the diff shows as one line. | Not changed, since the text stays safe. The proposal file holds the readable diff, and the `Why` names that file. |
| F5 | minor | R10 | Claim text with control characters is not dropped. It can reach the proposal and the approved `RECIPE.md` through YAML encoding, which is safe but unreadable. | Not changed. Suggest R10 also drops text with control characters (builder's choice, add an E-row). |

Cross-spec names match S06/S14 signatures. The library, `forge.lock` and the scanned projects are never written (R27/T32). Approval needs an explicit `approve`, and the default is `later` (fail closed). Claim text is never logged. §5 stays within Owns, the D20 extension and the D16 errors file. The wave dependencies (S06, S14) are earlier waves.

VERDICT: pass
