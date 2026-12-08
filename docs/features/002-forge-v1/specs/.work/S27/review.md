# S27 review (fresh context)

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F1 | minor | Q01 | Q01 asked for the idempotency-log rows to be added to 06-contracts §2. They are already there (`idempotency.jsonl`, `sim/<run-id>/idempotency.jsonl`; writer S27, readers S35/S44/S51). | Q01 now records this as settled. |
| F2 | minor | Q09 | Q09 left the hash form open (bare hex or `sha256:`). The form is settled feature-wide as bare lowercase hex. | Q09 now records this as settled. `inputs_hash` and `spec_hash` were already bare hex. |
| F3 | minor | R12 / D03 | Every 4xx releases the key, including 409. Some APIs answer 409 when a request with the same key is still in progress, so a later run could repeat the effect while the first request is still running. | Left as is. S26 never retries 409, and Q04 records the rule. Revisit if a connector uses 409 for in-flight keys. |
| F4 | minor | D18 / Q02 | Approval read-modify-write and the idempotency log have no cross-process lock. A TS timeout write and a Go `forge approve` could still race. | Left as is. S51 R28 holds the run lock when it decides, and Q02 already hands single-live-run enforcement to S51. |

Checked and found consistent: 06-contracts §2 paths (`sim/<run-id>/ledger.jsonl`, `runs/<run-id>/trace.jsonl`, `run.json`, `approvals/<run-id>.json`, idempotency logs) and §7 module rows (S27 adds `schema_version` and `effects` to `LedgerEntry` without renaming anything); S51's reading of the approvals file (`timed_out`, `decided_by` "cli"/"autonomy"/"timeout", `ApprovalFile` schema 1, re-read and change only `pending`); hashes are bare hex. S27 imports no S26 module (R37, T48), so the same wave is safe. Simulate mode has no connector code path (05 §8.4). Messages leave out bodies and tool text. Ids are checked before any path is built. Fails closed: `unresolved` on unsafe replay, a timeout counts as not approved. T50 goes to S45 (`wave_05`), as the settled handover says. §5 matches the Owns cell. Dependency S02 is in wave 0. S27 does not define a `ledger:` assert format (assert syntax belongs to S39), so the "S39 must ignore `ledger:` asserts" flag is not S27's to act on. No CROSS-SPEC lines and no REFINEMENTS flag beyond Q09 (resolved).

VERDICT: pass
