# S10 brief · cron-schedule

## Task row (08-workflow.md:33)
| S10 | cron-schedule | REQ-C11 | S02 | 1 | standard | `int/cron/**`, `int/assets/conformance/cron_cases.json`, `int/assets/conformance_assets.go` |

Later users: S22 cost projection (CountFireTimes over 30 days in owner tz), S26 TS cron.ts (passes cron_cases.json),
S44 simulation, S51 local-cron/launchd deploy, S58 n8n (trigger → Schedule).

## REQ card (02-requirements.md:67)
REQ-C11 · §10.1 L0-02, §6 · Shared cron/schedule semantics (timezone, DST, month edges) in Go and TS · Go cron package + shared conformance cases · S10, S26

## Spec notes (SPEC-NOTES.md:28)
internal/cron: 5-field cron (ranges, steps, lists, names), shorthands daily/weekday HH:MM, every N minutes|hours;
NextFireTimes/CountFireTimes in IANA zones with explicit DST rules (gap skipped/shifted, repeat fired once), month/leap edges;
internal/assets/conformance/cron_cases.json shared with S26 (define format).

## Contracts (06-contracts.md:252-258)
type Schedule struct { /* parsed */ }
func Parse(expression string) (Schedule, error)   // 5-field cron, plus "daily HH:MM", "weekday HH:MM", "every N minutes|hours"
func NextFireTimes(schedule Schedule, location *time.Location, from time.Time, until time.Time) []time.Time
func CountFireTimes(schedule Schedule, location *time.Location, from, until time.Time) int
// internal/assets/conformance_assets.go: var CronConformanceJSON []byte (shared with the TS runtime, S26)
06-contracts.md:412 cron.ts (S26) exports parseSchedule, nextFireTimes — passes cron_cases.json.
06-contracts.md:164-168 IntentContract.OwnerTimezone; IntentTrigger{Type, Every, Cron} (S04).
06-contracts.md §3: exit 2 ExitCodeInvalidInput for bad input shape.

## Architecture
05-architecture.md:32 internal/cron = pure functions: parse cron / shorthands, next fire times in a zone, count runs in a window; no I/O.
05-architecture.md:31 internal/assets = //go:embed files only, one <area>_assets.go per area.

## PRD
§7.1 (00-prd.md:178) `trigger: { type: schedule, every: "weekday 08:00" }`
§7.2 (00-prd.md:202) `trigger: { type: schedule, cron: "0 9,13,18 * * 1-5", tz: ${user.timezone} }`
§7.2 node kinds (00-prd.md:214) trigger: "Fires correctly under a fake clock, including timezone and DST edges"
§10.2 (00-prd.md:627) trigger: "fake-clock tests across timezone, DST change, and month boundaries."
§6/§5 (00-prd.md:125) projected run cost = LLM nodes × schedule.

## Decisions that apply
D07 TS runtime zero deps (S26 side). D04 parallel safety. No apperrors file owned -> errors live in internal/cron.
