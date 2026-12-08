# S29 review (fresh-context, stage 6)

Checked against: 05 §3/§6/§8; 08-workflow S29 row (Owns, deps S03 S04 S07 S08 S14 S19 S24 S25, wave 4); §4 of S03, S04, S07, S08, S14, S19, S24, S25 (grep); REFINEMENTS ## S29 (no REVIEW FLAG); CROSS-SPEC.md (one line for S29, from S36: applied as F10).

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F01 | major | R14, D02, §4.2, T14, §6 | S25 D04 says S29 marks pre-filled states `Confidence: low` so they are confirmed; S29 applied prefills as final, high-confidence answers. Cross-spec contradiction, and an unconfirmed model guess could become a user-stated slot (PRD §8 "low-confidence"). | R14 now lowers the confidence of unconfirmed prefills in later rounds and sets `Default`/`Recommended` to the pre-filled value (Enter keeps it); `unconfirmedPrefills` added to `intakeProgress`; D02, T14 and new E15a updated. |
| F02 | major | R25 vs R07/R17 | R25 said every cancellation returns `ErrIntakeCancelled`, but R07/T07 return S24's `ErrPolicyCheckCancelled` unchanged; two rules for one case. | R25 now says an error a dependency already returned is returned unchanged. |
| F03 | major | R21, T22 | `ApplyVerdictToIntent` returns `(PolicyApplication, error)` (S24 §4); the error path was unspecified and untested. | R21: error returned unchanged, nothing saved; T22 adds the error case. |
| F04 | major | R06, T06 | "IF BlockPhase fails THEN log and still return the refusal" had no test. | T06 adds a store wrapper that fails `AppendFile` for `audit.jsonl`. |
| F05 | minor | R33 | `IntentHash` returns `(string, error)` (S04); error not named. | R33: returned unchanged, nothing written (no test: S04 cannot make a valid intent unhashable). |
| F06 | minor | §4.5, §4.10 | `CoreAdapter.Run` needs a sink; `Event.Data` is `json.RawMessage`. | Named `Run(callContext, request, dependencies.EventSink)`; event data is `json.Marshal(...)`, `CurrentEventSchemaVersion`. |
| F07 | minor | R02 | `cli.NewTerminalPrompter` is called from inside package `cli` (no qualifier in code). | Left; wording only. |
| F08 | minor | §4.2 step 3 | A malformed existing `intent.yaml` is replaced silently by the next intake. | Left; it is the user's own unsigned draft and the final write is atomic; worth a Warn log at build time. |
| F09 | minor | §4.2 | The synthetic `canary_runs` slot has `Leverage: 99`, while S14 notes recipe leverage is 0–89. It is not a recipe from S14, so no S14 check runs on it. | Left. |
| F10 | major | R17, E07, T19 | CROSS-SPEC (from S36 Q03): S19's closed-input error must reach stderr unchanged so it names `--answers <file>`; R25's cancellation rule could have replaced it with `ErrIntakeCancelled`. | R17 now names `ErrPromptInputClosed` as returned unchanged, never wrapped, even when the context is also done; E07 updated; T19 adds that case (with and without a cancelled context). |

Checks that hold: typed errors only in `internal/apperrors/intake_errors.go`; no goroutines; services log, commands print DTOs; §5 files all inside the Owns cell (docs/built is implicit); all names used from S03/S04/S07/S08/S14/S19/S24/S25 exist with the same signatures (`Prompter.Ask(question)`, `ClassifyRequest(ctx, goal) (PolicyVerdict, error)`, `IntentRepository.FindIntent/IntentExists/StorageLocation`, `GateRecord{Gate, Decision, DecidedBy, Note}`, `RecipeSlot` fields, `NamedSource{Name, Value}`); no dependency in wave 4; gate note hash is bare hex; untrusted text goes into `<forge_data>` as JSON (05 §8.2); policy failure fails closed.

`check_spec.sh`: ok after fixes.

VERDICT: pass
