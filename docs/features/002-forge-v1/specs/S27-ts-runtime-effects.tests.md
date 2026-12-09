# S27 test manifest

All rows are TypeScript `node:test` tests in `internal/assets/typescript/runtime/`, run by `make test-runtime` (`node --test` in that folder, Node >= 22.18). A test file that imports a missing module fails to load as a whole; that is the TypeScript form of "red: compile". Each test carries its row id in a comment above it (`// T07 · R18`).

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R01 | appendJsonLine writes one fsynced line and creates folders | internal/assets/typescript/runtime/ledger.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T02 | R01 | appendJsonLine reports a write failure without a partial line | internal/assets/typescript/runtime/ledger.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T03 | R02 | readJsonLines skips a torn last line and rejects a corrupt middle line | internal/assets/typescript/runtime/ledger.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T04 | R03 | writeJsonFileAtomically replaces the file and leaves no temp file | internal/assets/typescript/runtime/ledger.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T05 | R04 | run and node ids are checked before any path is built | internal/assets/typescript/runtime/ledger.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T06 | R05 | an invalid now value stops the write | internal/assets/typescript/runtime/ledger.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T07 | R18 | appendLedger stores a versioned entry and readLedger returns it | internal/assets/typescript/runtime/ledger.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T08 | R19 | simulationLedgerPath follows the contracts layout | internal/assets/typescript/runtime/ledger.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T09 | R06 | begin records intent durably before returning | internal/assets/typescript/runtime/idempotency_store.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T10 | R07 | commit records the outcome and requires begin | internal/assets/typescript/runtime/idempotency_store.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T11 | R08 | lookup returns the latest state and survives a restart | internal/assets/typescript/runtime/idempotency_store.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T12 | R09 | performOnce skips an effect that was already committed | internal/assets/typescript/runtime/idempotency_store.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T13 | R10 | performOnce begins runs and commits a new effect | internal/assets/typescript/runtime/idempotency_store.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T14 | R11 | performOnce refuses to replay an unsafe effect after a crash | internal/assets/typescript/runtime/idempotency_store.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T15 | R11 | performOnce replays a safe effect after a crash | internal/assets/typescript/runtime/idempotency_store.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T16 | R12 | a refused request releases the key so a retry can run | internal/assets/typescript/runtime/idempotency_store.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T17 | R12 | an ambiguous failure keeps the key begun so an unsafe retry cannot double post | internal/assets/typescript/runtime/idempotency_store.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T18 | R13 | invalid keys replay policies outcomes and files are refused | internal/assets/typescript/runtime/idempotency_store.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T19 | R11, R15 | a process killed after the effect leaves one ledger entry and replays only when safe | internal/assets/typescript/runtime/idempotency_store_crash.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T20 | R25 | the fixture client returns results in order and records calls | internal/assets/typescript/runtime/connector_client.test.ts | red: load (ERR_MODULE_NOT_FOUND ./connector_client.ts) |
| T21 | R25 | a repeat fixture is never used up | internal/assets/typescript/runtime/connector_client.test.ts | red: load (ERR_MODULE_NOT_FOUND ./connector_client.ts) |
| T22 | R26 | fixture failures become connector call errors | internal/assets/typescript/runtime/connector_client.test.ts | red: load (ERR_MODULE_NOT_FOUND ./connector_client.ts) |
| T23 | R27 | the fixture client fails closed on missing or mismatched fixtures | internal/assets/typescript/runtime/connector_client.test.ts | red: load (ERR_MODULE_NOT_FOUND ./connector_client.ts) |
| T24 | R28 | the MCP client loads the SDK in live mode and calls tools by name | internal/assets/typescript/runtime/connector_client.test.ts | red: load (ERR_MODULE_NOT_FOUND ./connector_client.ts) |
| T25 | R29 | the MCP client refuses to start outside live mode or without a command | internal/assets/typescript/runtime/connector_client.test.ts | red: load (ERR_MODULE_NOT_FOUND ./connector_client.ts) |
| T26 | R29 | a missing MCP package gives an install hint | internal/assets/typescript/runtime/connector_client.test.ts | red: load (ERR_MODULE_NOT_FOUND ./connector_client.ts) |
| T27 | R30 | MCP tool errors and bad inputs fail without leaking tool text | internal/assets/typescript/runtime/connector_client.test.ts | red: load (ERR_MODULE_NOT_FOUND ./connector_client.ts) |
| T28 | R14 | the effect gate refuses unknown modes and missing parts | internal/assets/typescript/runtime/effect_gate.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T29 | R15 | simulate mode captures the write in the ledger and never calls the connector | internal/assets/typescript/runtime/effect_gate.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T30 | R16 | live mode calls the connector once with the idempotency key | internal/assets/typescript/runtime/effect_gate.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T31 | R16 | live mode rethrows connector errors unchanged | internal/assets/typescript/runtime/effect_gate.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T32 | R17 | the gate refuses reads and invalid requests | internal/assets/typescript/runtime/effect_gate.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T33 | R15, R12 | a simulated double run with a fault after the effect leaves one ledger entry | internal/assets/typescript/runtime/effect_gate.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T34 | R15 | a simulation and a live run keep separate idempotency logs | internal/assets/typescript/runtime/effect_gate.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T35 | R20 | a span records start time latency hash and result | internal/assets/typescript/runtime/tracing.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T36 | R21 | inputs hash ignores key order | internal/assets/typescript/runtime/tracing.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T37 | R22 | large or unserializable outputs are replaced by a marker | internal/assets/typescript/runtime/tracing.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T38 | R22 | invalid cost or status is refused | internal/assets/typescript/runtime/tracing.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T39 | R23 | spans append to the run trace and read back | internal/assets/typescript/runtime/tracing.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T40 | R24 | the run record is written atomically and read back | internal/assets/typescript/runtime/tracing.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T41 | R31 | requesting approval writes one pending entry | internal/assets/typescript/runtime/approvals.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T42 | R31 | requesting approval twice keeps the first entry | internal/assets/typescript/runtime/approvals.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T43 | R32 | a pending approval times out at its deadline | internal/assets/typescript/runtime/approvals.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T44 | R33 | only an approved entry lets the node go on | internal/assets/typescript/runtime/approvals.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T45 | R34 | a decision changes only a pending entry | internal/assets/typescript/runtime/approvals.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T46 | R35 | invalid approval requests and files are refused | internal/assets/typescript/runtime/approvals.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T47 | R36 | approvalFilePath follows the contracts layout | internal/assets/typescript/runtime/approvals.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T48 | R37 | effect modules never import the core runtime modules or npm packages statically | internal/assets/typescript/runtime/effect_gate_boundaries.test.ts | red: assertion (ENOENT reading each of the six modules; they do not exist) |
| T49 | R38 | every effect module loads under type stripping | internal/assets/typescript/runtime/effect_gate_boundaries.test.ts | red: assertion (ENOENT reading each of the six modules; they do not exist) |
| T50 | R15, R31 | a simulated run of a compiled workflow writes the ledger and no live call | tests/e2e/wave_05_e2e_test.go (S45) | not written here: e2e row handed to wire-wave-5 (S45) by spec section 7 |
| T51 | R02 | readJsonLines returns no records for an empty or torn-only file and rejects a blank middle line | internal/assets/typescript/runtime/ledger.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T52 | R01, R02 | appendJsonLine after a torn last line drops the torn text so the file stays readable | internal/assets/typescript/runtime/ledger.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T53 | R01 | a short write leaves no partial line | internal/assets/typescript/runtime/ledger.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T54 | R01, R06 | a failed fsync makes begin fail and leaves the key absent in the store | internal/assets/typescript/runtime/idempotency_store.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T55 | R13 | the key limit counts UTF-8 bytes not characters | internal/assets/typescript/runtime/idempotency_store.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T56 | R02 | long lines CRLF lines and unicode records read back | internal/assets/typescript/runtime/ledger.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T57 | R03 | an atomic write that fails before the rename keeps the old file and leaves no temp file | internal/assets/typescript/runtime/ledger.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T58 | R19, R23, R24, R36 | every path helper joins the state directory as given and checks the run id | internal/assets/typescript/runtime/effect_gate_boundaries.test.ts | red: ERR_MODULE_NOT_FOUND ./ledger.ts (dynamic import inside the test) |
| T59 | R02 (§4.1 readJsonFile) | readJsonFile refuses empty truncated and non-object files | internal/assets/typescript/runtime/ledger.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T60 | R13, D08 | the idempotency store refuses a record with an unknown schema_version | internal/assets/typescript/runtime/idempotency_store.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T61 | R23, R24, D08 | trace and run record readers refuse an unknown schema_version | internal/assets/typescript/runtime/tracing.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T62 | R04 | begin and performOnce check run and node ids before writing | internal/assets/typescript/runtime/idempotency_store.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T63 | R05 | an invalid now stops the idempotency store before the effect | internal/assets/typescript/runtime/idempotency_store.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T64 | R05 | an invalid now stops the simulate gate before the ledger is written | internal/assets/typescript/runtime/effect_gate.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T65 | R05 | an invalid now stops startSpan and finishSpan | internal/assets/typescript/runtime/tracing.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T66 | R05 | an invalid now stops every approvals write | internal/assets/typescript/runtime/approvals.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T67 | R31, R35 | huge or non-number timeouts are refused | internal/assets/typescript/runtime/approvals.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T68 | R10, D01 | a second performOnce for a key that is still in flight is refused | internal/assets/typescript/runtime/idempotency_store.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T69 | R12 | only an integer status from 400 to 499 releases the key and the thrown value is rethrown as is | internal/assets/typescript/runtime/idempotency_store.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T70 | R10, D01 | a failed commit after the effect keeps the key begun and reports the write failure | internal/assets/typescript/runtime/idempotency_store.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T71 | R12 | a failed release write still rethrows the connector error | internal/assets/typescript/runtime/idempotency_store.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T72 | R13 | an undefined outcome is stored without an outcome and a throwing toJSON is refused | internal/assets/typescript/runtime/idempotency_store.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T73 | R08, R12 | a refusal then an ambiguous failure leaves the latest record begun | internal/assets/typescript/runtime/idempotency_store.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T74 | R17 | an undefined payload is refused and a unicode payload round-trips into the ledger | internal/assets/typescript/runtime/effect_gate.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T75 | R15 | a ledger write failure in simulate mode throws and captures nothing | internal/assets/typescript/runtime/effect_gate.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T76 | R15 (§4.3) | a throwing simulateResult rethrows its error and writes no ledger line | internal/assets/typescript/runtime/effect_gate.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T77 | R27 | malformed fixture files are refused as invalid_fixture | internal/assets/typescript/runtime/connector_client.test.ts | red: load (ERR_MODULE_NOT_FOUND ./connector_client.ts) |
| T78 | R25, R27 | fixture inputs match by canonical JSON unknown operations are exhausted and recorded calls are copies | internal/assets/typescript/runtime/connector_client.test.ts | red: load (ERR_MODULE_NOT_FOUND ./connector_client.ts) |
| T79 | R28 | an MCP connect failure closes the client and a callTool failure is rethrown unchanged | internal/assets/typescript/runtime/connector_client.test.ts | red: load (ERR_MODULE_NOT_FOUND ./connector_client.ts) |
| T80 | R21 (§4.1 canonicalJson) | canonicalJson sorts keys at every level and follows JSON rules for odd values | internal/assets/typescript/runtime/ledger.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T81 | R22 | the output size limit counts UTF-8 bytes at the boundary | internal/assets/typescript/runtime/tracing.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T82 | R04, R22, R24 | spans and run records with bad ids or fields are refused | internal/assets/typescript/runtime/tracing.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T83 | R34, R35 | approval run ids decisions and deciders are checked | internal/assets/typescript/runtime/approvals.test.ts | red: load (ERR_MODULE_NOT_FOUND ./ledger.ts) |
| T84 | §4 closing note | every runtime error class has a fixed code and messages do not leak payloads | internal/assets/typescript/runtime/effect_gate_boundaries.test.ts | red: ERR_MODULE_NOT_FOUND ./ledger.ts (dynamic import inside the test) |

## New rows (not in spec section 7)

The edge-case finder numbered its cases E01–E43, which clash with the spec's section 6 ids. Here they are named EC01–EC43.

| row | edge case | source |
|---|---|---|
| T51 | EC01: empty file, torn-only file, blank middle line | R02 |
| T52 | EC02: torn tail followed by a new append | R01, R02, §4.1 |
| T53 | EC03: short write (disk full) | R01, §4.1 |
| T54 | EC04: write ok, fsync fails; Map not updated | R01, R06, §4.2 |
| T55 | EC05: key limit in UTF-8 bytes (multibyte at 1024) | R13 |
| T56 | EC05: CRLF lines, a 1 MB line, unicode round-trip | R02 |
| T57 | EC06: atomic write fails at the temp write or the fsync | R03 |
| T58 | EC07: state directory relative, absolute, spaces, unicode, `..` | R19, R23, R24, R36, D10 |
| T59 | EC09: readJsonFile empty, truncated, valid-but-not-object | §4.1 |
| T60 | EC10: idempotency log with an unknown schema_version | D08 |
| T61 | EC10: trace and run.json with an unknown schema_version | D08 |
| T62 | EC11: invalid run/node id on IdempotencyContext and PerformOnceRequest | R04 |
| T63 | EC12: invalid now in begin and performOnce | R05 |
| T64 | EC12: invalid now in the simulate gate | R05 |
| T65 | EC12: invalid now in startSpan and finishSpan | R05 |
| T66 | EC12: invalid now in requestApproval, checkApproval, decideApproval | R05 |
| T67 | EC14: timeout Infinity, string, NaN, negative, > MAX_SAFE_INTEGER, Date overflow | R31, R35 |
| T68 | EC17: two performOnce calls for one key in flight in one process | R10, D01, research note #1 ("refuse a second in-flight attempt") |
| T69 | EC20: status 399/400/499/500, "429", 429.5, NaN, thrown null/string/undefined | R12 |
| T70 | EC21: effect ok, commit append fails | R10, D01 |
| T71 | EC22: released append fails after a 4xx | R12 |
| T72 | EC23: undefined outcome, throwing toJSON | R13 |
| T73 | EC26: 429 then 503 on one unsafe key | R08, R12 |
| T74 | EC28: undefined payload; unicode payload round-trip | R17 |
| T75 | EC29: ledger append fails in simulate mode | R15 |
| T76 | EC30: simulateResult throws | §4.3 |
| T77 | EC32: fixture file shape errors | R27 |
| T78 | EC33: canonical input match, unknown operation, call aliasing | R25, R27 |
| T79 | EC34: MCP connect rejects; callTool rejects | R28 |
| T80 | EC35: canonicalJson `__proto__`, -0, NaN, Infinity, undefined, unicode keys, TypeError cases | R21, §4.1 |
| T81 | EC36: span output at exactly 65536 bytes, 65537, multibyte; error_code as given | R22, §4.4 |
| T82 | EC37: span and run record bad ids, blank version, unknown mode, finished before started | R04, R22, R24 |
| T83 | EC39: approvals run_id mismatch, bad decision, blank decided_by | R34, R35, §4.6 |
| T84 | EC42: every error class's fixed `code`; messages do not leak payloads | §4 closing note |

## Edge-case decisions (cases not in section 7)

- EC01 empty file, torn-only file, blank middle line: new row T51 (blank middle line is `corrupt_line`).
- EC02 torn tail then append: new row T52. Decision: `appendJsonLine` cuts the torn bytes after the last `\n` before it appends.
- EC03 short write: new row T53. Decision: a failed append cuts the file back to its size before the append, so no partial line remains.
- EC04 fsync fails: new row T54 (begin throws `write_failed`; the store's Map still says `absent`).
- EC05 multibyte keys at the limit: new row T55. CRLF, a 1 MB line and unicode: new row T56. A whitespace-only key in the store is out of scope: R13 defines the key by its byte length only, and the gate already refuses a blank key (R17, T32).
- EC06 temp write or fsync failure: new row T57. A rename failure is covered by T04. A `.tmp` name collision is out of scope (pid plus random hex). A `.tmp` left by a kill is out of scope: readers never list folders, and S02 `ListFiles` hides `*.tmp`.
- EC07 unusual state directories: new row T58 (all six path helpers).
- EC08 parent is a file: covered by T02 and T75. An unreadable file on read is out of scope: §4.1 defines no read-failure reason, so the raw fs error passes through. Adding `read_failed` needs a spec change.
- EC09 empty, truncated or non-object JSON file: new row T59. For the approvals file it falls out of `readJsonFile`.
- EC10 schema_version on every reader: the ledger is T07, approvals T46, the fixture T23. The idempotency log is new row T60. Trace and run.json are new row T61.
- EC11 ids: traversal, case and slash are covered by T05. Ids on IdempotencyContext and PerformOnceRequest are new row T62. Ids on EffectRequest were added to T32 (R17 makes them `invalid_request`). A `run_id` that differs from the run in the path is out of scope for the ledger and the idempotency log: those functions take a path, not a run, and S34 builds the paths. For approvals it is new row T83.
- EC12 invalid now in every caller: new rows T63, T64, T65, T66. `appendLedger` takes no `now`, so T06 tests `readNow`, `newRunId`, and an `at` that is not a time.
- EC13 TZ is not UTC: covered by T05 (`newRunId` runs with TZ=America/Los_Angeles). A Date out of range is already an invalid Date (NaN), so it is covered by the invalid-now rows. The overflow from adding a timeout is in T67.
- EC14 timeout overflow and non-numbers: new row T67.
- EC15 clock backwards: covered by T35. Fractional milliseconds are out of scope, because Date readings are whole milliseconds.
- EC16 repeat performOnce and repeat begin: covered by T12 and T10.
- EC17 in-flight second call: new row T68.
- EC18 two processes on one file, and EC41 the timeout-versus-decision race: out of scope. Q02 and D18 accept them (no lock; S51 runs one live run at a time).
- EC19 a stale Map inside a long-lived store: out of scope. §4.2 says the store reads the file once, and Q02 says one writer per file.
- EC20 status boundaries and non-Error throws: new row T69.
- EC21 commit append fails: new row T70.
- EC22 released append fails: new row T71.
- EC23 outcome shapes: new row T72 (undefined, throwing toJSON). BigInt and circular are in T18. A function or NaN outcome follows JSON.stringify and is out of scope.
- EC24 replay missing or null: added to T18. An effect that is not a function is out of scope (the TypeScript signature).
- EC25 crash between begun and effect, or after it: covered by T14, T15, T19.
- EC26 a 429 then a 503: new row T73.
- EC27 non-string gate modes: added to T28 (undefined, null, 42).
- EC28 undefined payload and unicode payload: new row T74. A blank field is covered by T32.
- EC29 ledger write fails in simulate mode: new row T75.
- EC30 simulateResult throws: new row T76. A simulateResult that returns a non-JSON value is out of scope, because the result is returned in memory and never stored.
- EC31 a simulate gate given a connector: covered by T29. A blank `connector.name` gives `connector_mismatch` (T32), because a blank request connector is `invalid_request`. A call to `perform` after the connector closed is out of scope (S34 owns the connector lifecycle).
- EC32 fixture shape errors: new row T77.
- EC33 canonical input match, unknown operation, aliasing: new row T78.
- EC34 connect and callTool failures: new row T79. A non-array `args` or a blank tool name is out of scope (S05 spec validation and the TypeScript types).
- EC35 canonicalJson odd keys and values: new row T80. `hashInputs` uses the same canonicalJson, so `hashInputs(undefined)` throws TypeError too.
- EC36 the span size boundary and multibyte output: new row T81. Checking what text `error_code` holds is out of scope here: `finishSpan` stores the code its caller passes, and S34 passes the error's `code` or `name`. T35 and T81 check that it is stored as given.
- EC37 span and run record validation: new row T82. A `latency_ms` that is not an integer cannot happen, because `finishSpan` computes it (T35).
- EC38 approval before and at the deadline: covered by T43.
- EC39 approvals run_id mismatch, bad decision, blank decided_by: new row T83.
- EC40 deciding a timed-out, approved or missing entry: covered by T45.
- EC42 error codes and leaks: new row T84. The tool-text leak is covered by T27.
- EC43 Node missing or too old: covered by T49 (it skips on Node older than 22.18) and the `run_or_not_run.sh` NOT RUN line. Temporary folders are removed in `after` hooks.

## Status

No row is green-before. The six runtime modules do not exist yet, so seven test files fail to load (ERR_MODULE_NOT_FOUND), and every test in `effect_gate_boundaries.test.ts` fails (ENOENT when it reads the modules, ERR_MODULE_NOT_FOUND on its dynamic imports). `make test-runtime` prints `typescript-runtime: FAILED`.

The tests were checked against a throwaway reference implementation kept only in the session scratchpad (never in the repo). All 284 test cases passed there, so every row can be satisfied. `.claude/scripts/check_changed_paths.sh tests-only feature/002-forge-v1` prints `ok`.
