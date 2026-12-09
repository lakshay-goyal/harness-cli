# S60 · Recipe promotion: test manifest

Written by `feature-tdd` on 2026-12-09. Run:
`go test ./internal/apperrors/... ./internal/repositories/... ./internal/services/... ./internal/mappers/... ./internal/cli/... -run 'Promot|Proposal|ClaimSignature|NormalizeClaim|NextMinor|ProjectEvidence'`

Red proof: each of the five packages fails to build, and every compile error is an undefined S60 contract symbol
(`models.RecipeProposal`, `models.Proposal*`, `models.RecipePromotionResult`, `repositories.ProposalRepository`,
`NewProposalRepository`, `NewProjectEvidenceRepository`, `RenderProposalDiff`, `NewRecipePromotionService`,
`PromoteRecipesRequest`, `NormalizeClaimText`, `ClaimSignature`, `ProposalTargetFor`, `NextMinorVersion`,
`CompareRecipeVersions`, `ToRecipePromotionDTO`, `newRecipesPromoteCommand`, the `apperrors` promotion errors).
`go test -gcflags=-e` shows no other kind of error. No row is green-before.

Rows T38 and T39 (e2e) are handed to wire-wave-7 (S61, `tests/e2e/wave_07_e2e_test.go`) as the spec says; they are not written here.

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R21, R22 | TestRecipePromotionErrorsKeepExitCodesAndCauses | internal/apperrors/recipe_promotion_errors_test.go | red: compile (undefined: apperrors.NewErrPromotionSourceNotProject, NewErrLoadingPromotionEvidence …) |
| T02 | R05 | TestNormalizeClaimTextKeepsLettersAndDigitsOnly | internal/services/recipe_promotion_service_rules_test.go | red: compile (undefined: NormalizeClaimText) |
| T03 | R05 | TestClaimSignatureIsSameForTextsThatDifferOnlyInCaseAndPunctuation | internal/services/recipe_promotion_service_rules_test.go | red: compile (undefined: ClaimSignature) |
| T04 | R08 | TestProposalTargetForMapsFacetsToRecipeSections | internal/services/recipe_promotion_service_rules_test.go | red: compile (undefined: ProposalTargetFor, models.ProposalTarget*) |
| T05 | R12 | TestNextMinorVersionAndCompareUseIntegerParts | internal/services/recipe_promotion_service_rules_test.go | red: compile (undefined: NextMinorVersion, CompareRecipeVersions) |
| T06 | R22 | TestSaveAndListRecipeProposalsRoundTrip | internal/repositories/proposal_repository_test.go | red: compile (undefined: models.RecipeProposal, NewProposalRepository) |
| T07 | R22 | TestListRecipeProposalsRejectsBrokenFiles | internal/repositories/proposal_repository_test.go | red: compile (undefined: NewProposalRepository, apperrors.ErrRecipeProposalInvalid) |
| T08 | R22 | TestListRecipeProposalsReturnsEmptyListWhenFolderIsMissing | internal/repositories/proposal_repository_test.go | red: compile (undefined: NewProposalRepository) |
| T09 | R16 | TestSaveApprovedRecipeWritesAFileTheRecipeLibraryCanRead | internal/repositories/proposal_repository_test.go | red: compile (undefined: NewProposalRepository) |
| T10 | R21 | TestProposalRepositoryReturnsStorageErrorsRaw | internal/repositories/proposal_repository_test.go | red: compile (undefined: NewProposalRepository) |
| T11 | R02, R04 | TestFindProjectEvidenceReadsClaimsAndPins | internal/repositories/proposal_repository_evidence_test.go | red: compile (undefined: NewProjectEvidenceRepository) |
| T12 | R03 | TestFindProjectEvidenceReturnsCorruptClaimsErrorRaw | internal/repositories/proposal_repository_evidence_test.go | red: compile (undefined: NewProjectEvidenceRepository) |
| T13 | R23 | TestDetectProposalsRejectsBadMinimumRunsAndBlankFrom | internal/services/recipe_promotion_service_test.go | red: compile (undefined: NewRecipePromotionService, PromoteRecipesRequest) |
| T14 | R01, R07, R11, R12 | TestDetectProposalsCreatesAProposalForAClaimVerifiedInThreeProjects | internal/services/recipe_promotion_service_test.go | red: compile (undefined: NewRecipePromotionService) |
| T15 | R01 | TestDetectProposalsScansARepeatedDirectoryOnce | internal/services/recipe_promotion_service_test.go | red: compile (undefined: NewRecipePromotionService) |
| T16 | R05, R06 | TestDetectProposalsCountsOnlyVerifiedFreshClaimsOncePerProject | internal/services/recipe_promotion_service_test.go | red: compile (undefined: NewRecipePromotionService) |
| T17 | R02 | TestDetectProposalsReturnsNotProjectForAFolderWithoutState | internal/services/recipe_promotion_service_test.go | red: compile (undefined: apperrors.ErrPromotionSourceNotProject) |
| T18 | R03 | TestDetectProposalsWrapsEvidenceErrorsAndWritesNothing | internal/services/recipe_promotion_service_test.go | red: compile (undefined: apperrors.ErrLoadingPromotionEvidence) |
| T19 | R04 | TestDetectProposalsSkipsProjectsWithoutExactlyOnePinnedRecipe | internal/services/recipe_promotion_service_test.go | red: compile (undefined: NewRecipePromotionService) |
| T20 | R09, R10 | TestDetectProposalsDropsKnownRejectedLongAndAngledClaims | internal/services/recipe_promotion_service_test.go | red: compile (undefined: NewRecipePromotionService) |
| T21 | R08, R11 | TestDetectProposalsCapsAdditionsAtTwentyAndReportsDeferred | internal/services/recipe_promotion_service_test.go | red: compile (undefined: MaxProposalAdditions) |
| T22 | R13 | TestDetectProposalsHoldsBackRecipesWithPendingOrUnshippedApprovedProposals | internal/services/recipe_promotion_service_test.go | red: compile (undefined: NewRecipePromotionService) |
| T23 | R12 | TestDetectProposalsTargetsTheVersionAfterEveryExistingProposal | internal/services/recipe_promotion_service_test.go | red: compile (undefined: NewRecipePromotionService) |
| T24 | R14 | TestDetectProposalsMarksPendingProposalsWithAnOldBaseHashStale | internal/services/recipe_promotion_service_test.go | red: compile (undefined: NewRecipePromotionService) |
| T25 | R24 | TestDetectProposalsStopsWhenTheContextIsCancelled | internal/services/recipe_promotion_service_test.go | red: compile (undefined: NewRecipePromotionService) |
| T26 | R15, R16 | TestReviewProposalsApproveWritesTheNewRecipeVersionThenMarksApproved | internal/services/recipe_promotion_service_review_test.go | red: compile (undefined: repositories.ProposalRepository, NewRecipePromotionService) |
| T27 | R17 | TestReviewProposalsRejectSavesTheReason | internal/services/recipe_promotion_service_review_test.go | red: compile (undefined: DefaultRejectReason) |
| T28 | R18 | TestReviewProposalsLaterLeavesEveryFileUnchanged | internal/services/recipe_promotion_service_review_test.go | red: compile (undefined: NewRecipePromotionService) |
| T29 | R19 | TestReviewProposalsMarksProposalsForAChangedRecipeStaleWithoutAsking | internal/services/recipe_promotion_service_review_test.go | red: compile (undefined: NewRecipePromotionService) |
| T30 | R20 | TestReviewProposalsReturnsPrompterErrorAndKeepsEarlierDecisions | internal/services/recipe_promotion_service_review_test.go | red: compile (undefined: NewRecipePromotionService) |
| T31 | R21 | TestReviewProposalsLeavesProposalPendingWhenRecipeSaveFails | internal/services/recipe_promotion_service_review_test.go | red: compile (undefined: apperrors.ErrSavingRecipeProposal) |
| T32 | R27 | TestPromoteRecipesNeverWritesOutsideTheProposalsFolder | internal/services/recipe_promotion_service_review_test.go | red: compile (undefined: NewRecipePromotionService) |
| T33 | R28 | TestRecipePromotionLogsStatusChangesWithoutClaimText | internal/services/recipe_promotion_service_review_test.go | red: compile (undefined: NewRecipePromotionService) |
| T34 | R25 | TestToRecipePromotionDTOWritesEmptyListsAsArrays | internal/mappers/recipe_promotion_mapper_test.go | red: compile (undefined: ToRecipePromotionDTO) |
| T35 | R25, R26 | TestRecipesPromoteCommandUsesTheAnswerFileAndPrintsTheSummary | internal/cli/recipes_promote_command_test.go | red: compile (undefined: newRecipesPromoteCommand) |
| T36 | R25 | TestRecipesPromoteCommandPrintsJSONOnlyOnStdout | internal/cli/recipes_promote_command_test.go | red: compile (undefined: newRecipesPromoteCommand) |
| T37 | R23, R20 | TestRecipesPromoteCommandExitsWithTheServiceErrorCode | internal/cli/recipes_promote_command_test.go | red: compile (undefined: newRecipesPromoteCommand) |
| T40 | R01 (E01) | TestDetectProposalsWithOnlyTheCurrentProjectFindsNothing | internal/services/recipe_promotion_service_test.go | red: compile (undefined: NewRecipePromotionService) |
| T41 | R25 (E01, E55, E56) | TestRecipesPromoteCommandPrintsSingularPluralAndPendingLines | internal/cli/recipes_promote_command_test.go | red: compile (undefined: newRecipesPromoteCommand) |
| T42 | R02 (E04) | TestDetectProposalsReturnsNotProjectWhenTheCurrentProjectIsNotInitialised | internal/services/recipe_promotion_service_test.go | red: compile (undefined: apperrors.ErrPromotionSourceNotProject) |
| T43 | R23 (E10) | TestDetectProposalsAcceptsTheMinimumRunLimits | internal/services/recipe_promotion_service_test.go | red: compile (undefined: MinimumRunsLowerLimit) |
| T45 | R03 (E15) | TestFindProjectEvidenceReturnsAnErrorForACorruptLock | internal/repositories/proposal_repository_evidence_test.go | red: compile (undefined: NewProjectEvidenceRepository) |
| T46 | R03 (E15) | TestDetectProposalsReturnsAnEvidenceErrorForACorruptLock | internal/services/recipe_promotion_service_test.go | red: compile (undefined: apperrors.ErrLoadingPromotionEvidence) |
| T47 | R22 (E22, E49, E60, E61) | TestSaveAndListRecipeProposalsKeepSpecialCharacters | internal/repositories/proposal_repository_test.go | red: compile (undefined: NewProposalRepository) |
| T48 | R10 (E20, E23) | TestDetectProposalsMeasuresTheLengthCapInCharactersAfterCollapsingWhitespace | internal/services/recipe_promotion_service_test.go | red: compile (undefined: NewRecipePromotionService) |
| T49 | R07 (E25, E26, E66) | TestDetectProposalsTakesTextFromTheFirstProjectAndCapsDistinctURLs | internal/services/recipe_promotion_service_test.go | red: compile (undefined: NewRecipePromotionService) |
| T50 | R09 (E30, D10) | TestDetectProposalsKeepsRejectedSignaturesPerRecipe | internal/services/recipe_promotion_service_test.go | red: compile (undefined: NewRecipePromotionService) |
| T51 | R13 (E35) | TestDetectProposalsIsIdempotent | internal/services/recipe_promotion_service_test.go | red: compile (undefined: NewRecipePromotionService) |
| T52 | R15 | TestReviewProposalsAsksInRecipeThenVersionOrder | internal/services/recipe_promotion_service_review_test.go | red: compile (undefined: NewRecipePromotionService) |
| T53 | R15 (E36, E37) | TestReviewProposalsDoesNotAskAboutDecidedProposals | internal/services/recipe_promotion_service_review_test.go | red: compile (undefined: NewRecipePromotionService) |
| T54 | R17, R20 (E51) | TestReviewProposalsKeepsTheProposalPendingWhenTheReasonQuestionFails | internal/services/recipe_promotion_service_review_test.go | red: compile (undefined: NewRecipePromotionService) |
| T55 | R22 (E40) | TestListRecipeProposalsIgnoresOtherFilesAndFolders | internal/repositories/proposal_repository_test.go | red: compile (undefined: NewProposalRepository) |
| T56 | R16 (E47) | TestRenderProposalDiffListsChecklistThenKnownLimits | internal/repositories/proposal_repository_test.go | red: compile (undefined: RenderProposalDiff) |
| T57 | R24 (E59) | TestReviewProposalsStopsWhenTheContextIsCancelled | internal/services/recipe_promotion_service_review_test.go | red: compile (undefined: NewRecipePromotionService) |
| T58 | R22 (E21) | TestPromotionStopsOnABrokenProposalFile | internal/services/recipe_promotion_service_review_test.go | red: compile (undefined: apperrors.ErrRecipeProposalInvalid) |
| T59 | R25 (E10, E58) | TestRecipesPromoteCommandRejectsUsageErrorsBeforeCallingTheService | internal/cli/recipes_promote_command_test.go | red: compile (undefined: newRecipesPromoteCommand) |
| T60 | R26 (E52) | TestRecipesPromoteCommandFailsBeforeTheServiceWhenTheAnswerFileIsMissing | internal/cli/recipes_promote_command_test.go | red: compile (undefined: newRecipesPromoteCommand) |
| T61 | R22 (E41) | TestListRecipeProposalsSortsByVersionAsIntegers | internal/repositories/proposal_repository_test.go | red: compile (undefined: NewProposalRepository) |
| T62 | R12 (E60, E61) | TestDetectProposalsWritesTimesInUTCWithoutSubSeconds | internal/services/recipe_promotion_service_test.go | red: compile (undefined: NewRecipePromotionService) |

## Edge cases of the edge-case finder and what became of them

| edge case | decision |
|---|---|
| E01 | new row T40 (service) and T41 (singular/plural text) |
| E02 | covered by T15, extended with `dir/` and `x/../dir` |
| E03 | covered by T17 |
| E04 | new row T42 (current project without state.json: exit 3) |
| E05 | decision: the state.json check is existence only; T11 pins that a corrupt state.json is accepted |
| E06 | blank `--from` covered by T13; a file or missing path gives E03 (T17 shape, exit 3) |
| E07 | out of scope: `filepath.Abs` failing cannot be triggered without a seam |
| E08 | new: T35 (spaces and non-ASCII `--from` unchanged) |
| E09 | out of scope: relative `FORGE_DIR` is S61's job (settings must be absolute) |
| E10 | new rows T43 (limits 2 and 1000) and T59 (`--min-runs abc`, `2.5` are usage errors, non-zero exit) |
| E11 | covered by T13 (minimum 0 and negative give exit 2) |
| E12 | covered by T40 and E01 |
| E13 | new in T11 (missing and empty claims file mean no claims) |
| E14 | extended T18 (corrupt claims in the current project) |
| E15 | new rows T45 (repository) and T46 (service) |
| E16 | covered by T10 (raw storage errors) |
| E17 | covered by T03 and T16 (different punctuation, same signature) |
| E18 | extended T02 and T20 (empty and punctuation-only text are never candidates) |
| E19 | decision: no NFC/NFD normalization; only `unicode.ToLower` as the spec says. No test |
| E20 | new row T48 (500 and 501 characters, multi-byte, collapsed whitespace) |
| E21 | out of scope: memory use is bounded by the claims file and has no behaviour to assert |
| E22 | new row T47 (YAML specials, `---`, quotes round-trip) |
| E23 | decision: the saved `Text` is the whitespace-collapsed form, so the diff stays one line. Tested in T48 |
| E24 | covered by T04 (unknown and empty facet map to checklist) |
| E25 | new row T49 (first project in scan order wins) |
| E26 | new row T49 (duplicate and blank URLs, cap 5) |
| E27 | covered by T21 |
| E28 | extended T21 (exactly 20 candidates gives deferred 0) |
| E29 | covered by T20 (rejected signature from an older proposal) |
| E30 | new row T50 (rejected signatures are per recipe) |
| E31 | extended T22 (all candidates dropped while a pending proposal exists: no hold back) |
| E32 | extended T22: decision, the pending reason wins over the approved one |
| E33 | extended T22 (approved at the library version does not hold back) |
| E34 | covered by T23 and T05 |
| E35 | new row T51 (second run, file bytes identical) |
| E36 | new row T53 (decided proposals are not asked again) |
| E37 | extended T24 (not marked stale twice) and T53 |
| E38 | extended T18 and T25 (no stale mark written when the scan fails or is cancelled) |
| E39 | out of scope: `ProposalRepository` lists per recipe id, so a proposal of a vanished recipe cannot be found; R19 is tested through the changed base hash in T29 |
| E40 | new rows T55 (stray files and sub-folders ignored) and T58 (broken file blocks detect and review) |
| E41 | new row T61 (integer order) |
| E42 | out of scope: id equals path (T07) is the only rule; the id is built by the service from library ids |
| E43 | extended T07 (uppercase hash); a bad `signature` is not validated by R22, decision: not checked |
| E44 | decision: `decided_at` is not validated on load |
| E45 | covered by T09 and T26 |
| E46 | covered by T29 (base hash check) |
| E47 | covered by T31 (retry rewrites the same recipe bytes) and T56 |
| E48 | covered by T10 and T31 |
| E49 | extended T27 (reason with quotes, `#`, `---`, newline) and T47 |
| E50 | out of scope: S19's answer file prompter validates the choice; tested in S19 |
| E51 | new row T54 |
| E52 | new row T60 (missing answer file) |
| E53 | covered by T35 (question ids hold slashes) |
| E54 | covered by T36 and T37 |
| E55 | covered by T34 and T36 |
| E56 | new row T41 |
| E57 | extended T36 (`--json` with `--answers`) |
| E58 | new row T59 |
| E59 | new row T57 (review side) and T25 |
| E60 | new row T62 (UTC) |
| E61 | new row T62 and T47 (seconds only) |
| E62 | covered by T32 |
| E63 | covered by T33 and T20 |
| E64 | decision: settings must be absolute (S61); no test |
| E65 | handled: every new package-level name is prefixed `recipePromotion`, `proposalRepository`, `proposalEvidence` |
| E66 | extended T49 (project pinned to an older version still counts) |
| E67 | extended T19 (no lock: skipped with `forge.lock is missing`) |
| E68 | decision: a skipped project still counts in `ProjectsScanned`; asserted in T19 |
