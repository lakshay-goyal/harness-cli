# S31 review (fresh-context, stage 6)

Checked against: 05 §3/§6/§8; 08-workflow S31 row (Owns, deps S06 S09 S16 S18, wave 4); 06-contracts §2 `research/pages/<sha256>.txt`, `claims.jsonl` and §6 `text.extract`; §4 of S06 (claim status/confidence consts, `ResearchRepository`), S07 (`JudgeAdapter`, `JudgeRequest`, `JudgeResult`), S09 (`Client.Call/Capabilities`, transcript set §4.6), S16 (`Capability`, `announced_methods`, R27/T24 replay); REFINEMENTS ## S31 (REVIEW notes on -32602 and the missing transcript); CROSS-SPEC.md (no line for S31).

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F01 | major | T34, T35, §8 | Both e2e rows were handed to wire-wave-4, but no command calls `VerifyClaims` until S69 adds `forge research` (§4.12 says so). The wiring spec cannot run them against the real binary. | Rows now say "handed to S69", and the §8 wiring line says so. **cross-spec: S69 must add T34/T35 (Python and no-Python quote verification) to its research e2e.** |
| F02 | major | §8, S09 transcript 06 | S09's `06_capability_not_supported.json` sends `text.extract` and expects -32001. S16 R27/T24 replays every transcript whose capabilities are announced and expects 01–08 to pass. Once S31 makes the Python host announce `text.extract`, transcript 06 gets a real answer or -32603, and S16 T24 fails. §8 wrongly said the replay is unaffected. | §8 corrected. **cross-spec: S09 must make transcript 06 call a method no host announces (for example `test.not_a_capability`); the Go-side R09/E26 test can keep `text.extract` against a host without it.** |
| F03 | major | R23, R26, T29 | Error paths without a test: `ErrLoadingPageCache` (cache read fails) and `ErrSavingResearch` (`ReplaceClaims` fails). T29 covered only the cache write. | T29 is now a table that also covers a cache read failure and a claims-file write failure with every page already cached; it also covers R23. |
| F04 | minor | R10 | On a cache hit the `Extractor` of `SourceCheck` is unknown (the cache keeps text only). | Left; at build time record `cache` or leave it empty, and say which in `built/`. |
| F05 | minor | REFINEMENTS REVIEW | A capability cannot return -32602 (S16 R09 gives -32603). | Stays open as Q05; Go falls back either way, so behaviour is safe. |
| F06 | minor | REFINEMENTS REVIEW | There is no `text.extract` conformance transcript. | Stays out of scope (S09 owns the folder); T32/T33 test the Python handler directly. |

Checks that hold: no goroutines and no mutex (D09). The stdlib HTTP client lives in `internal/adapters`. Adapters never log, and the service logs no page text, quotes or full URLs. Typed errors live only in `internal/apperrors/quote_verifier_errors.go`. The page-cache key is bare lowercase hex. SSRF guard sits in `Dialer.Control`, with no proxy. Fetched and claim text appear only inside `MaterialsJSON`; the rubric is a fixed asset; the judge can only lower a found quote, and it never sees a researcher session (05 §8.2, §8.5). Infra failure aborts with exit 9, never a pass. §5 stays inside the Owns cell, including the S16 test expectation that the orchestrator granted. No dependency is in wave 4. All S06/S07/S09/S16 names match.

`check_spec.sh`: ok after fixes.

VERDICT: pass
