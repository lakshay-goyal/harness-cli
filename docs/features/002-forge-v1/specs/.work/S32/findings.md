# S32 findings
- internal/services/project_service.go:31-49 service struct + NewXxx(deps, logger, currentTime func() time.Time); :59-62 log and return typed error.
- internal/models/project_state.go: plain structs with json tags (copy for SpecReview).
- internal/testutil/testutil.go:14 FixedTime 2026-11-28 09:00 UTC, :17 FixedClock, :22 DiscardLogger.
- S05 §4 (specs/S05-workflow-spec.md:261-267) SpecService GetSpec/SpecHash; WorkflowSpec has json tags (:90); SpecTestdata(t,name), NewMemoryStoreWithSpec testutil helpers.
- S07 §4.8 ErrCoreUpstream{Message} exit 9; ctx cancellation returned raw ("calling phase service maps it"). NewScriptedJudgeAdapter(path) matches rubric_contains / materials_contains.
- S08 §4 ProfileService.GetProfile (ErrProfileNotFound 3, ErrInvalidProfile 2, ErrLoadingProfile 1), ProfileSpecReviewer const; spec_reviewer row S08:251.
- S12 LintReport exists but is not a dependency of S32's row; lint stays separate (PRD 344: both run).
- No apperrors file owned → reuse ErrCoreUpstream (9), S05/S08 errors, ErrInvalidInput; raw ctx errors.
- Assets package internal/assets exists by S02/S08 (embed files).
