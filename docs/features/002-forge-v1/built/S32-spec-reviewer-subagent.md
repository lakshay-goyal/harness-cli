# S32 · Spec reviewer subagent: what was built

No command. A service that S38 (`forge design`) will call for each variant.

## Files by layer
- model: `internal/models/spec_review.go` (`SpecReview`, `SpecReviewFinding`, constants)
- errors: `internal/apperrors/spec_review_errors.go` (`ErrSpecReviewVerdictInvalid`, exit 9)
- assets: `internal/assets/spec_review_assets.go`, `rubrics/spec_review.md`, `schemas/spec_review.schema.json`
- service: `internal/services/spec_review_service.go` (`ReviewSpec` reads top to bottom),
  `spec_review_service_guards.go` (`ParseSpecReviewVerdict`, path and spec guards, error classifiers)

## Rules
- Blank path is `ErrInvalidInput` (`spec_path`). Spec and profile errors return unchanged; the judge is not called.
- The reviewer gets only the spec (path, hash, node ids, spec JSON) through `JudgeAdapter`, never a session.
- A verdict must be exactly the strict shape; an invalid one is retried once with the same request, then
  `ErrSpecReviewVerdictInvalid`. A judge error is never retried: context and typed errors pass through, others become `ErrCoreUpstream`.
- Verdict is `fix` when any finding is `block` or `major`, otherwise `pass`, computed by code. Findings are ordered block, major, minor and numbered F1...
- Logs hold counts only, never spec or finding text.

## Data on disk
None. S38 saves the record as `variants/<x>/review.json`. Wiring into `app.go` is left to wire-wave-4.

## Try it
`go test ./internal/services/ -run 'SpecReview|ReviewSpec'`
