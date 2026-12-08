# S37 cases

## EARS (become spec §2)
- WHEN `forge gaps` runs and no `research/gaps.json` exists, or `--refresh` is given, THE SYSTEM SHALL run the researcher once with only verified claims and the reference-and-gaps schema, then save reference.json, gaps.json (all pending) and brief.md. (PRD §9.3, §8 phase 1)
- THE SYSTEM SHALL drop every citation of a claim that is not `verified` (or unknown), drop steps and gaps left with no citation, and assign gap ids G1… in order. (PRD §8 phase 1 "only verified claims")
- IF there are zero verified claims THEN exit 7 `ErrNoVerifiedClaims`, block the research phase, call no agent.
- IF the run fails / stops early / returns no structured output / returns invalid output / every step is dropped THEN exit 1 (or the inner exit code), save nothing.
- WHEN gaps exist and `forge gaps` runs without `--refresh`, show the saved table (no agent call).
- WHEN `forge gaps decide` runs, ask each pending gap (must → should → could), save after each, require a reason on reject, offer override on a rejected must, audit the override.
- IF a must gap ends rejected without override THEN record gate rejected, block research, exit 7 `ErrMustGapRejected`.
- WHEN every gap is decided and no must is rejected without override THEN record gate `gaps_acknowledged` approved by user and complete research.
- IF answers are not one of the options, a must gap is deferred, or a reject reason is blank THEN exit 2 and keep earlier decisions.
- IF research already passed and nothing is left to ask THEN exit 4.
- THE SYSTEM SHALL escape untrusted text in brief.md and strip control characters from terminal output.
- THE SYSTEM SHALL add the run's cost to build cost.

## Edge cases (edge-case-finder checklist)
| id | case | source |
|---|---|---|
| E01 | zero verified claims / claims file missing | PRD §9.2, §8.1 fail closed |
| E02 | output cites unverified, rejected or unknown claim | PRD §8 phase 1 |
| E03 | every step dropped | fail closed |
| E04 | run stops `max_turns`, empty structured output, unknown JSON field | research #1 |
| E05 | prompt-injection text with `</verified_claims>` in a claim | 05-arch §8.2, research #3 |
| E06 | zero gaps | PRD §9.3 (nothing to decide) |
| E07 | answer with spaces/case; unknown answer; empty values | checklist "unknown values" |
| E08 | must gap deferred | Q01 |
| E09 | blank reject reason | PRD §9.3 "reason recorded" |
| E10 | must rejected, override no / yes | PRD §9.3 |
| E11 | decide re-run after block; after pass; after crash before gate | REQ-NF01, checklist "twice" |
| E12 | storage fails on save | checklist "failure halfway" |
| E13 | intake not passed (StartPhase refuses) | 06-contracts §5 S03 |
| E14 | inner typed error (exit 9) from the core adapter | exit_codes.go:16-27 |
| E15 | `|`, newline, `<script>`, ANSI escape in untrusted text | checklist "unicode / long input" |
| E16 | claim ids C2 vs C10 ordering | determinism |
| E17 | refresh resets decisions | 06-contracts §1 stale rule |
| E18 | prompter fails mid-way (EOF, answer file key missing) | S19 |

## Test plan (TDD order) — see spec §7 (T01–T34); every E has a row.

## Open questions (defaults used)
- Q01 can a must gap be deferred? → no (options adopt/reject only).
- Q02 may `single_source` claims shape the reference? → no, only `verified`.
- Q03 should `forge gaps` analyze when nothing is saved? → yes; `--refresh` re-analyzes.
- Q04 `QuestionOption` field names → `Value`, `Label`.
- Q05 who turns `AgentProfile.SystemPromptFile` into text → S08/S17; S37 passes `ProfileName`.
- Q06 no request struct is owned → no request; flags carry no free text beyond a path.
- Q07 exit code for zero verified claims → 7 (needs a human: re-run research).

## Corrections found while writing (2026-11-28)
- Build cost: S07 R19 — `EventLogService` adds the run's cost when `run_finished` is emitted to the sink. S37 passes the sink and does NOT call `AddBuildCost` (that would count twice).
- Q05 resolved: S08 `ProfileService.GetProfile("researcher")` + `GetSystemPrompt(profile)` (S08 §4, as S29 does).
- Intent read through S04 `IntentService.GetIntent()` (errors unchanged).
- Analysis runs with no tools (AllowedTools/WriteAllowlist empty): the reference may rest only on the given verified claims.
- gaps.json is written last (commit marker); reference.json and brief.md first.
- PRD §13 "? Adopt all 3?" → one bulk confirm question before the per-gap questions when 2+ gaps are pending.
- Stale claims (`Stale: true`) count as not verified (fail closed, Q08).
