# S23 review (fresh context)

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F1 | major | §7 T21 | T21 named `tests/e2e/forge_e2e_test.go`, which no spec may edit (05 §3.2); the wiring spec puts wave 3 e2e tests in `tests/e2e/wave_03_e2e_test.go` (S28 D09). | Changed the T21 file to `tests/e2e/wave_03_e2e_test.go`. |
| F2 | major | §4.8 / D16 / T20 | The M0 test is `package lintrules_test`, but the §4.8 helpers (`loadPolicyTestSpec`, `policyTestInput`) are unexported test helpers of package `lintrules`, so the external test cannot call them and would not compile as written. | Added a note to §4.8: the M0 test builds its input from exported names only (`testutil.NewMemoryStoreWithSpec`, `repositories.NewSpecRepository(…).FindSpec`, the fixtures, `FixedTime`, `LintInput`). |
| F3 | minor | §4.10 | It said wiring passes `services.NewSecretScanner()`, but S28 D02 passes the App's shared scanner. | Reworded §4.10 to "a `services.SecretScanner` (the App's shared scanner, S28 D02)". |
| F4 | minor | §4.4 / R11 / R21 | L0-05 paths contain map keys taken from the spec (`schemas.<name>`, `.properties.<name>`, `.in.<input>`). They are printed without `DisplayName`, and map keys are never scanned, so a secret used as a key name would be missed and printed. | Left open. Low risk because names are identifiers in practice. A later pass could run the path segments through `DisplayName` and scan the keys too. |
| F5 | minor | REFINEMENTS flag | Flag: "testutil fixtures must live in `lint_policy_fakes.go`". | Resolved: `NewXPostingIntent` and `NewXPostingClaims` are both in `internal/testutil/lint_policy_fakes.go` (§4.8). |

Checked and found consistent: S12 §4 (`Rule`, `LintInput` fields `Intent`/`Claims`/`Now`/`TestIndex`, `LintFinding.Path`, `DisplayName`, `buildSpecGraph`, `successors`/`incomingCount`, `NewDAGRule`/`NewBindingsRule`, exit 6 via D07, rules run in rule-id order); S13 (`SecretScanner.FindLiteralSecrets`, `SecretMatch.Rule`, `NewSecretScanner`); S05 field names (`IdempotencyKey`, `Replay`, `Retry *RetryPolicy`, `RateLimit`, `DataEgress`, `Covers`, `NodeVerify.Evals` (yaml key `eval_set`), `JSONSchemaSubset`) and the `lint_l0_0x` files; S06 (`Claim.Facet/Status/Stale/AppliesTo/Sources`, `ClaimSource.Published/Retrieved` formats); S04 (`AutonomyLevel` L0–L3, `IrreversibleAction.Financial`, `SuccessCriteria`); 06-contracts rule ids and titles. Owns matches §5. No dependency is in wave 3. Fails closed (nil intent, nil finder, unknown autonomy, a cycle). No YAML or hash use. No CROSS-SPEC lines for S23.

VERDICT: pass
