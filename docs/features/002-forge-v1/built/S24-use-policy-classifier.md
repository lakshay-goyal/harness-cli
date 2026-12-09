# S24 use-policy-classifier: what was built

No command is added. S24 adds one service, `UsePolicyService`, that S29's `forge intake` calls before it asks any
question. Exit code 8 (`ExitCodePolicyRefused`), 9 and 10 already existed (S02). Nothing is written to disk: the service is stateless.

## Files by layer
- `internal/models/policy.go`: decision, category, domain and decided-by constants, `PolicyForcedAutonomyRegulated` (`L1`),
  `CurrentUsePolicyRulesSchemaVersion` (1), `PolicyVerdict`, `PolicyApplication`, and the rule-file structs
  (`UsePolicyRuleSet`, `PolicyRefusalCategory`, `PolicyRule`, `RegulatedDomainRule`).
- `internal/apperrors/policy_errors.go`: `ErrRequestRefused` (exit 8), `ErrPolicyClassifierFailed` (exit 9),
  `ErrPolicyCheckCancelled` (exit 10), `ErrPolicyRulesInvalid` (exit 1), `ErrRegulatedAutonomyTooHigh` (exit 8).
- `internal/assets/policy/use_policy.json`: the rule file (3 refusal categories, 7 rules, 3 regulated domains, version `1.0.0`).
- `internal/assets/policy/use_policy_verdict.schema.json`: the strict classifier output schema.
- `internal/assets/policy_assets.go`: `UsePolicyRulesJSON`, `UsePolicyVerdictSchemaJSON`.
- `internal/services/use_policy_service.go`: `UsePolicyService`, `UsePolicySettings`, `NewUsePolicyService`, the three
  feature functions (`ClassifyRequest`, `ApplyVerdictToIntent`, `CheckIntentAutonomy`), then their helpers in call
  order: rule loading, `normalizePolicyText`, matching, the classifier call (run id, prompts, tag neutralising,
  60 s limit, answer parsing, reason sanitising) and `combineVerdict`.
- `internal/services/use_policy_service_guards.go`: `guardGoalNotBlank`, `guardIntentGiven`, `guardVerdictCanBeApplied`,
  `guardRegulatedAutonomy`, `guardClassifierAnswerIsConsistent` (§4.5 table) and `checkUsePolicyRules` (§4.3 checks).
  Spec §5 listed `use_policy_rules.go`, `use_policy_classifier.go` and `use_policy_guards.go`; they are merged into these two
  files (D39, "Features read like a story"). Every §4 name and signature is kept.

## Rules
- `ClassifyRequest` order: blank goal (exit 2) → caller already cancelled (exit 10) → load and check the rule file (exit 1)
  → refusal rules (a match is final, no core call, exit 8) → regulated-domain rules → one classifier call → combine.
- A goal is blank when nothing is left after removing white space, control and format characters.
- Matching uses a normalised copy: lower case; white space becomes a space; other control and format characters
  (zero-width, escape) are dropped; every other non-letter, non-digit becomes a space; padded with spaces so phrases
  match whole words. Known limits, the classifier being the backstop: no homoglyph folding (`fоllowers` with a Cyrillic `о`),
  decomposed accents split a word (`cafe◌́` gives `cafe`), and rules ignore negation (`never buy followers` is refused).
- Broad phrases flag on purpose: `patient` flags health even for "remind each patient of their appointment". The flag
  only caps autonomy at L1; nothing is refused.
- The classifier: helper model, profile `interviewer`, no tools, empty write allowlist, 1 turn, 2000 tokens, the embedded
  schema, the settings' working directory, run id `run-<UTC yyyymmddThhmmss>-<6 hex>`, 60 s limit.
- The goal goes into the prompt only inside one `<user_goal>` block. Tags inside it (ASCII, any case) become
  `[tag removed]` in one pass; invalid UTF-8 becomes U+FFFD.
- Only `StructuredOutputJSON` is read (never `FinalText`), strictly: unknown fields, extra data, wrong types and answers
  that break the §4.5 consistency table are `malformed_output`; empty or `null` is `empty_output`; a stop reason other
  than `completed` is `stop_reason:<value>`; an adapter error is `core_error`; a `DeadlineExceeded` with the caller live is
  `timeout`. All are exit 9 with a zero verdict (fail closed).
- If the caller's context is done after the call, the result is exit 10, even when an answer came back.
- Classifier reasons are cleaned before use: invisible characters removed, blank ones dropped, at most 3, each at most 300 runes.
  Alternatives always come from the rule file.
- Combination: a refusal from either layer wins; then a rule-flagged domain (first in file order, `decided_by: rules`);
  then a classifier-flagged domain; then allow.
- `ApplyVerdictToIntent`: nil intent → exit 2; refuse → exit 8, intent unchanged; allow → unchanged; a regulated verdict
  needs category `regulated_domain` and a domain of health, finance or legal (else `invalid_verdict`, exit 9). It sets
  `RegulatedDomain`, keeps `L0`/`L1`, and lowers anything else (exact string compare, so `l1` and ` L1` too) to `L1`.
- `CheckIntentAutonomy`: nil intent → exit 2; a non-empty `RegulatedDomain` (even white space) with autonomy other than
  `L0`/`L1` → `ErrRegulatedAutonomyTooHigh`, exit 8.
- Logs: Info with decision, category, regulated domain, decided-by and rule ids; Error with the failure. The goal is never logged.

## How to try it
`go test ./internal/services/ -run 'UsePolicy|ClassifyRequest|ApplyVerdict|CheckIntentAutonomy|NormalizePolicy|MatchRefusal|MatchRegulated|LoadUsePolicy|Classifier|RequestRefused|EmbeddedVerdict|NewPolicyRunID'`

Wiring is handed to S28 (wire-wave-3): build `services.NewUsePolicyService(coreAdapter, eventLogService,
services.UsePolicySettings{RulesJSON: assets.UsePolicyRulesJSON, VerdictSchemaJSON: assets.UsePolicyVerdictSchemaJSON,
HelperModel: <core config helper model>, WorkingDirectory: <absolute project directory>}, logger, time.Now)` and expose it
as `App.UsePolicyService`. The e2e rows T28 and T29 are handed to S36 (wire-wave-4), which needs S29's `forge intake`.
