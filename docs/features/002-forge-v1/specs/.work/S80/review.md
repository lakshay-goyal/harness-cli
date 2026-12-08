# S80 review (fresh-context reviewer, 2026-12-09)

Read: S80 §1–§9, GAP-BRIEF S80, REQ-SAFE08, D27–D36 (D31 for the repository), 08-workflow S80 row, CROSS-SPEC wave-12 lines for S80; grepped S38 (`DesignService` :278, R18, R20, D08, D13, `DesignResultDTO`/`PickResultDTO`, `pickQuestionIdentifier`), S19 `Prompter`, S05 `DataEgress`, S23 `egressReason`, S69 R12 (pipeline calls `RunDesign`), S03 R11.
Names and signatures match; deps are earlier waves. S38 compatibility: `DisclosingDesignService` embeds `DesignService` unchanged, S38 constructors kept (R24, T36), `newDiffCommand` and S69 take the decorator as a plain `DesignService`. S38 R20 rejects any letter other than `a|b|c` before reading, so R15 step 1 cannot bypass the guard.

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F01 | major | R15, R12, R13, D06, E08 | Stale record after a failed pick. The record is written before the inner pick and left in place when the pick fails. No reader is misled (R17 compares with `spec.yaml`), but the record of the spec that is really picked is destroyed: after `a` is picked and the design phase completes, `forge design pick b` fails in S38 (gate needs a running phase, S03 R11) yet overwrites the record with `b`; `forge design data-handling` then says stale (exit 4) and tells the user to pick again, which cannot succeed. REQ-SAFE08 requires the record to stay with the picked variant. | R15 now loads the previous record (step 4) and restores it, or deletes the new one when there was none, when the inner pick fails (step 7); a failed restore is logged and still fails closed through R17. R12/R13 apply the same restore on the `RunDesign` path. D06 explains why, and that a record matching `spec.yaml` after S38 saved the spec but failed to complete is accurate (the gate in `state.json` says whether the pick finished). Repository gains `DeleteDataHandling` (D31 owns the file). E08 rewritten, E23/E24 added; T03, T20, T23 extended. |
| F02 | major | R17, T14 | Error paths missing: record load failure (I/O) and `spec.yaml` malformed or unhashable had no stated result and no test. | R17 now returns `ErrLoadingDataHandling` (exit 1) and S05 errors unchanged; E25 added; T14 covers both. |
| F03 | minor | §4.3, §5 row 3, Q01 | Repository marked "outside Owns (Q01)", but D31 approved it. | Marked "Owns by D31"; Q01 recorded as resolved. |
| F04 | minor | R10, §4.4 | The pick-question wrapper now holds the previous record for restore; file split did not say so. | §4.4 file split notes it and the shared `restorePreviousRecord`. |
| F05 | minor | Q04, REQ-SAFE08 card | The card mentions "whether the target keeps data local"; the summary never names a target (D08) because none is chosen at design time. | Not changed: sourced in D08 and open as Q04 for the RFC. |

Fail closed: an undeclared flow (no non-blank `data_egress` host) blocks both the CLI pick and the interactive pick (R14, exit 6), behind L0-09 and S38 D08; an option that cannot be described stops the question (R11); a stale or unreadable record is never shown as current (R17). Untrusted text: control characters replaced in terminal text and DTOs (R20); prompts and rules never read (R07); logs carry no node ids or hosts (R19).

Cross-spec: none beyond what is already in CROSS-SPEC for S85 (build repository, summary service, `NewDisclosingDesignService`; register `newDisclosedDesignCommand` instead of `newDesignCommand`; e2e T37–T39; 06-contracts §2 `.forge/data_handling.json`). S85 should note the repository now also deletes (no wiring change).

check_spec.sh: ok

VERDICT: pass
