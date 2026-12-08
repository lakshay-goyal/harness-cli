# S12 review (fresh context)

Checked against 05 §3/§6/§8, 06-contracts §1/§3/§5 S12, 08-workflow S12 row (wave 2, deps S04/S05/S06 all wave 1),
REFINEMENTS S12, and the §4 names of S04 (`FindIntent`, `*IntentDecodeError`), S05 (`SpecRepository.FindSpec/SpecExists`,
`*SpecDecodeError`, `NodeOutput.Schema`, `JSONSchemaSubset`, `NodeKindMap`, `SpecTrigger.Type`, W21 pattern,
`SpecTestdata`, `NewMemoryStoreWithSpec`, `UnreadableSpecFileStore`) and S06 (`ResearchRepository.FindClaims`,
`ErrResearchFileCorrupt`). All names and signatures match. §5 stays inside Owns (+ D16 errors file, built note).
No REVIEW FLAG is listed for S12.

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F01 | major | §4 LintSpec step 3, R05 | S05's `SpecExists` returns `(bool, error)`; the spec only handled `false`, so the error had no path and no test (could be ignored or read as "not found"). | Step 3 now logs and classifies the error through `classifyLintLoadError` (R06); R05 says an existence-check failure is a load failure; T16 proves exit 1, not 3. |
| F02 | minor | §4 rule messages | `<input>` in L0-02 messages is not marked as passed through `DisplayName` in the table, though R19 requires it. | Left: R19 is the binding rule and T01/E26 test quoting. |
| F03 | minor | R04/R05, text header | The user's `--file` value is printed raw in `Lint <path>:` and in `ErrLintSpecNotFound`; a path with ESC bytes reaches the terminal. It is user input, not fetched text, so §8.2 does not strictly apply. | Left; the implementer may reuse `DisplayName` for the path. |
| F04 | minor | T17 | R06 says load failures are logged; no row asserts the log line. | Left; logging is not a user-visible contract. |
| F05 | major | R04, D11, §4 constructor, ErrInvalidInput message, §7 header, T30, §8 wiring, Q07 | CROSS-SPEC (wiring writer, F-S12-1): the spec put `spec.yaml` and `--file` relative to the project folder (`ProjectFileStore`). 06-contracts §2 lists `spec.yaml` and `variants/*/spec.yaml` under `.forge/` (`FORGE_DIR`), and S05's example shows `/work/.forge/spec.yaml`. | Rebased on `FORGE_DIR`. All three repositories share the `.forge` store, the message reads `must stay inside the .forge folder`, T30 copies to `<tmp>/.forge/spec.yaml`, and the S20 wiring note now says all three repositories use `.forge`. |

VERDICT: pass
