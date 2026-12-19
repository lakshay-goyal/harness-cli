package design_test

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/apperrors/researcherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/apperrors/verifyerrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/testutil"
)

// errDesignTestCostFailure is a cost error that is neither "not projectable" nor "unknown model price".
var errDesignTestCostFailure = errors.New("pricing table exploded")

// permissiveSpecBuildChecker accepts every spec for tests that do not exercise L0-17.
type permissiveSpecBuildChecker struct{}

// CheckSpecForFramework returns no problems.
func (permissiveSpecBuildChecker) CheckSpecForFramework(string, *designmodels.WorkflowSpec, *intakemodels.IntentContract) ([]designmodels.SpecValidationProblem, error) {
	return nil, nil
}

// rejectingSpecBuildChecker refuses every spec with one L0-17 problem.
type rejectingSpecBuildChecker struct{}

// CheckSpecForFramework returns one problem.
func (rejectingSpecBuildChecker) CheckSpecForFramework(string, *designmodels.WorkflowSpec, *intakemodels.IntentContract) ([]designmodels.SpecValidationProblem, error) {
	return []designmodels.SpecValidationProblem{{Path: "nodes[0]", Message: "patch is not buildable"}}, nil
}

// designTestIndiaClock is testutil.FixedTime seen from a +05:30 zone (edge case E-13).
func designTestIndiaClock() time.Time {
	return testutil.FixedTime.In(time.FixedZone("IST", 5*3600+30*60))
}

// T05, T1 (R01, E01, E-01): a count other than 1 to 3 is ErrInvalidInput "variants" before the phase is touched.
func TestProposeVariantsRejectsCountsOutsideOneToThree(t *testing.T) {
	for _, count := range []int{0, 4, -1} {
		t.Run("ProposeVariants", func(t *testing.T) {
			harness := newDesignTestHarness(t)

			_, err := harness.newService().ProposeVariants(context.Background(), count)

			_ = requireInvalidInputField(t, err, "variants")
			if len(harness.callOrder) != 0 || len(harness.coreAdapter.requests) != 0 {
				t.Errorf("expected no phase or core call for count %d, got %q and %d requests", count, harness.callOrder, len(harness.coreAdapter.requests))
			}
		})
		t.Run("RunDesign", func(t *testing.T) {
			harness := newDesignTestHarness(t)
			prompter := &designScriptedPrompter{answer: designmodels.VariantLetterA}

			_, err := harness.newService().RunDesign(context.Background(), count, prompter)

			_ = requireInvalidInputField(t, err, "variants")
			if len(harness.callOrder) != 0 || len(prompter.questions) != 0 {
				t.Errorf("expected no phase call and no question for count %d, got %q", count, harness.callOrder)
			}
		})
	}
}

// T06 (R02, E02): the StartPhase error comes back unchanged, and nothing is loaded, run or written.
func TestProposeVariantsReturnsThePhaseErrorAndTouchesNothing(t *testing.T) {
	harness := newDesignTestHarness(t)
	requireNoError(t, harness.memoryStore.WriteFile("variants/c/variant.json", []byte("old")), "arrange")
	phaseError := sharederrors.NewErrPhaseOutOfOrder(string(sharedmodels.PhaseDesign), string(sharedmodels.PhaseResearch), string(sharedmodels.PhaseStatusPassed))
	harness.phaseService.startError = phaseError

	_, err := harness.newService().ProposeVariants(context.Background(), 3)

	if !errors.Is(err, phaseError) {
		t.Fatalf("expected the phase error unchanged, got %v", err)
	}
	requireExitCode(t, err, sharederrors.ExitCodeGateNotPassed)
	if harness.touches != 0 {
		t.Errorf("expected no write or delete, got %d", harness.touches)
	}
	if !harness.fileExists(t, "variants/c/variant.json") {
		t.Errorf("expected the old variant file to stay")
	}
	if len(harness.coreAdapter.requests) != 0 || len(harness.profileService.askedNames) != 0 {
		t.Errorf("expected no core call and no profile load")
	}
	if len(harness.phaseService.startedPhases) != 1 || harness.phaseService.startedPhases[0] != sharedmodels.PhaseDesign {
		t.Errorf("expected StartPhase(design) once, got %v", harness.phaseService.startedPhases)
	}
	designRequireNotBlocked(t, harness.phaseService)
}

// T07 (R03, R25, E04): missing reference and gaps are left out of the first call; the fill call gets an empty adopted gap list.
func TestProposeVariantsTreatsMissingReferenceAndGapsAsNoneRecorded(t *testing.T) {
	harness := newDesignTestHarness(t)

	_, err := harness.newService().ProposeVariants(context.Background(), 2)

	requireNoError(t, err, "ProposeVariants")
	contextRequests := harness.coreAdapter.requestsWithKey("context")
	if len(contextRequests) != 1 {
		t.Fatalf("expected one base run, got %d", len(contextRequests))
	}
	if strings.Contains(contextRequests[0].Prompt, "reference_workflow") || strings.Contains(contextRequests[0].Prompt, "<data name=\"gaps\">") {
		t.Errorf("the first call must not send reference or gaps")
	}
	fillPrompt := harness.coreAdapter.requestsWithKey(designmodels.VariantLetterA)[0].Prompt
	if !strings.Contains(fillPrompt, "<data name=\"gaps\">\n[]\n</data>") {
		t.Errorf("expected the fill prompt to hold no adopted gaps, got:\n%s", fillPrompt)
	}
	if strings.Contains(fillPrompt, "reference_workflow") {
		t.Errorf("the fill prompt must not send the reference workflow")
	}
}

// The first call carries no full spec schema; Go expands the chosen blocks into a schema-complete skeleton for the second call.
func TestProposeVariantsGivesTheArchitectTheSpecSchema(t *testing.T) {
	harness := newDesignTestHarness(t)

	_, err := harness.newService().ProposeVariants(context.Background(), 2)

	requireNoError(t, err, "ProposeVariants")
	contextRequests := harness.coreAdapter.requestsWithKey("context")
	if len(contextRequests) != 1 {
		t.Fatalf("expected one base run, got %d", len(contextRequests))
	}
	if strings.Contains(contextRequests[0].Prompt, "spec_schema") {
		t.Errorf("the first call must not send the spec schema")
	}
	if !bytes.Equal(contextRequests[0].OutputSchemaJSON, assets.DesignBlocksSchemaJSON) {
		t.Errorf("the first call must use the block plan schema")
	}
	fillPrompt := harness.coreAdapter.requestsWithKey(designmodels.VariantLetterA)[0].Prompt
	if !strings.Contains(fillPrompt, `<data name="spec_skeleton">`) || !strings.Contains(fillPrompt, `"ReadNewsOut"`) || !strings.Contains(fillPrompt, `"type":"object"`) {
		t.Errorf("expected the Go skeleton with schemas in the fill prompt:\n%s", fillPrompt)
	}
}

// T08 (R03, R17, E03, E05): typed intent and claims errors pass through and block the phase with their code.
func TestProposeVariantsPassesTypedLoadErrorsThroughAndBlocksThePhase(t *testing.T) {
	testCases := []struct {
		name         string
		path         string
		content      string
		deleteFile   bool
		exitCode     int
		errorCode    string
		expectedType string
	}{
		{name: "intent missing", path: "intent.yaml", deleteFile: true, exitCode: sharederrors.ExitCodeNotFound, errorCode: "intent_not_found"},
		{name: "intent malformed", path: "intent.yaml", content: "goal: [unclosed\n", exitCode: sharederrors.ExitCodeInvalidInput, errorCode: "intent_malformed"},
		{name: "claims corrupt", path: "runs/current/work/research/claims.jsonl", content: "not json\n", exitCode: sharederrors.ExitCodeInternalError, errorCode: "research_file_corrupt"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newDesignTestHarness(t)
			if testCase.deleteFile {
				requireNoError(t, harness.memoryStore.DeleteFile(testCase.path), "arrange")
			} else {
				requireNoError(t, harness.memoryStore.WriteFile(testCase.path, []byte(testCase.content)), "arrange")
			}

			_, err := harness.newService().ProposeVariants(context.Background(), 3)

			assertExitCodeAndErrorCode(t, err, testCase.exitCode, testCase.errorCode)
			designRequireBlockedBeforeRunWithCode(t, harness.phaseService, testCase.errorCode)
			if len(harness.coreAdapter.requests) != 0 {
				t.Errorf("expected no core call, got %d", len(harness.coreAdapter.requests))
			}
		})
	}
}

// T09 (R04, E06, E-11): profile and system prompt errors come back unchanged and block the phase.
func TestProposeVariantsReturnsProfileErrorsUnchanged(t *testing.T) {
	profileError := sharederrors.NewErrInvalidProfile(sharedmodels.ProfileArchitect, "override", []string{"model is blank"})
	promptError := sharederrors.NewErrLoadingSystemPrompt(sharedmodels.ProfileArchitect, "architect.md", fs.ErrNotExist)
	testCases := []struct {
		name      string
		arrange   func(profileService *designFakeProfileService)
		expected  error
		exitCode  int
		errorCode string
	}{
		{name: "invalid override", arrange: func(profileService *designFakeProfileService) { profileService.getProfileError = profileError },
			expected: profileError, exitCode: sharederrors.ExitCodeInvalidInput, errorCode: "invalid_profile"},
		{name: "system prompt missing", arrange: func(profileService *designFakeProfileService) { profileService.systemPromptError = promptError },
			expected: promptError, exitCode: sharederrors.ExitCodeInternalError, errorCode: "loading_system_prompt"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newDesignTestHarness(t)
			testCase.arrange(harness.profileService)

			_, err := harness.newService().ProposeVariants(context.Background(), 3)

			if !errors.Is(err, testCase.expected) {
				t.Fatalf("expected the profile error unchanged, got %v", err)
			}
			assertExitCodeAndErrorCode(t, err, testCase.exitCode, testCase.errorCode)
			if len(harness.profileService.askedNames) != 1 || harness.profileService.askedNames[0] != sharedmodels.ProfileArchitect {
				t.Errorf("expected the architect profile to be asked for, got %q", harness.profileService.askedNames)
			}
			if len(harness.coreAdapter.requests) != 0 {
				t.Errorf("expected no core call")
			}
			designRequireBlockedBeforeRunWithCode(t, harness.phaseService, testCase.errorCode)
		})
	}
}

// T10 (R05, E07, E-12): a failing or short random source is ErrDesignInternal "run_id" (exit 1) before any agent call.
func TestProposeVariantsFailsWithDesignInternalWhenTheRandomSourceFails(t *testing.T) {
	testCases := []struct {
		name   string
		source func() *designTestHarness
	}{
		{name: "read error"},
		{name: "short read"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newDesignTestHarness(t)
			harness.randomSource = designFailingRandomSource{}
			if testCase.name == "short read" {
				harness.randomSource = bytes.NewReader([]byte{0xa1, 0xb2})
			}

			_, err := harness.newService().ProposeVariants(context.Background(), 3)

			var internalError *designerrors.ErrDesignInternal
			if !errors.As(err, &internalError) {
				t.Fatalf("expected ErrDesignInternal, got %v", err)
			}
			if internalError.Reason != "run_id" {
				t.Errorf("expected reason run_id, got %q", internalError.Reason)
			}
			assertExitCodeAndErrorCode(t, err, sharederrors.ExitCodeInternalError, "design_internal")
			if len(harness.coreAdapter.requests) != 0 {
				t.Errorf("expected no core call")
			}
			designRequireBlockedBeforeRunWithCode(t, harness.phaseService, "design_internal")
		})
	}
}

// T11 (R05, E08): every file of a, b and c from an earlier run is deleted before the first agent call.
func TestProposeVariantsDeletesFilesOfEveryOldVariant(t *testing.T) {
	harness := newDesignTestHarness(t)
	oldPaths := []string{"variants/a/variant.json", "variants/b/score.json"}
	for _, fileName := range designVariantFileNames() {
		oldPaths = append(oldPaths, "variants/c/"+fileName)
	}
	for _, path := range oldPaths {
		requireNoError(t, harness.memoryStore.WriteFile(path, []byte("old")), "arrange")
	}
	harness.coreAdapter.probeStore = harness.memoryStore
	harness.coreAdapter.probePaths = oldPaths

	variants, err := harness.newService().ProposeVariants(context.Background(), 2)

	requireNoError(t, err, "ProposeVariants")
	for _, path := range oldPaths {
		if harness.coreAdapter.existedAtFirst[path] {
			t.Errorf("expected %s to be deleted before the first agent call", path)
		}
	}
	for _, fileName := range designVariantFileNames() {
		if harness.fileExists(t, "variants/c/"+fileName) {
			t.Errorf("expected variants/c/%s to be gone", fileName)
		}
	}
	if len(variants) != 2 {
		t.Fatalf("expected 2 variants, got %d", len(variants))
	}
	for _, letter := range []string{designmodels.VariantLetterA, designmodels.VariantLetterB} {
		record, err := harness.variantRepository().FindVariantRecord(letter)
		if err != nil || record.DesignRunID != designTestRunID {
			t.Errorf("expected a fresh record for %s, got %+v (%v)", letter, record, err)
		}
	}
}

// T12 (R06, E09, E-17): a base run that does not complete or has a blank session is ErrDesignAgentStopped, with no fork.
func TestProposeVariantsStopsWhenTheBaseRunDoesNotComplete(t *testing.T) {
	testCases := []struct {
		name               string
		reply              designCoreReply
		expectedStopReason string
	}{
		{name: "max turns", reply: designCoreReply{stopReason: "max_turns"}, expectedStopReason: "max_turns"},
		{name: "blank session", reply: designCoreReply{sessionID: "  "}, expectedStopReason: "completed"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newDesignTestHarness(t)
			harness.coreAdapter.replies["context"] = []designCoreReply{testCase.reply}

			_, err := harness.newService().ProposeVariants(context.Background(), 3)

			var stoppedError *designerrors.ErrDesignAgentStopped
			if !errors.As(err, &stoppedError) {
				t.Fatalf("expected ErrDesignAgentStopped, got %v", err)
			}
			if stoppedError.Stage != "design context" || stoppedError.StopReason != testCase.expectedStopReason {
				t.Errorf("expected stage \"design context\" and stop reason %q, got %+v", testCase.expectedStopReason, stoppedError)
			}
			assertExitCodeAndErrorCode(t, err, sharederrors.ExitCodeDependencyUnavailable, "design_agent_stopped")
			if len(harness.coreAdapter.forkedFrom) != 0 {
				t.Errorf("expected no fork, got %v", harness.coreAdapter.forkedFrom)
			}
			designRequireBlockedWithCode(t, harness.phaseService, "design_agent_stopped")
		})
	}
}

// T13 (R06, R07, R08, E-61): one fresh base run, then per letter a fresh proposal run passing only the saved result.
func TestProposeVariantsStartsFreshPerVariantInLetterOrder(t *testing.T) {
	harness := newDesignTestHarness(t)
	profile := harness.profileService.profile

	_, err := harness.newService().ProposeVariants(context.Background(), 3)

	requireNoError(t, err, "ProposeVariants")
	expectedOrder := []string{"run context", "run a", "run b", "run c"}
	if strings.Join(harness.coreAdapter.callOrder, "|") != strings.Join(expectedOrder, "|") {
		t.Fatalf("expected call order %q, got %q", expectedOrder, harness.coreAdapter.callOrder)
	}
	baseRequest := harness.coreAdapter.requests[0]
	if baseRequest.RunID != designTestRunID || !bytes.Equal(baseRequest.OutputSchemaJSON, assets.DesignBlocksSchemaJSON) || baseRequest.ResumeSessionID != "" {
		t.Errorf("unexpected base request: run id %q, schema %d bytes, resume %q", baseRequest.RunID, len(baseRequest.OutputSchemaJSON), baseRequest.ResumeSessionID)
	}
	if len(harness.coreAdapter.forkedFrom) != 0 {
		t.Errorf("expected fresh sessions and no fork, got %v", harness.coreAdapter.forkedFrom)
	}
	for index, letter := range []string{"a", "b", "c"} {
		request := harness.coreAdapter.requests[index+1]
		if request.RunID != designTestRunID+"-"+letter || request.ResumeSessionID != "" {
			t.Errorf("variant %s: expected fresh run id %s-%s, got %q and %q", letter, designTestRunID, letter, request.RunID, request.ResumeSessionID)
		}
		if !strings.Contains(request.Prompt, `<data name="spec_skeleton">`) {
			t.Errorf("variant %s: expected the saved skeleton passed to the fresh session", letter)
		}
		if !bytes.Equal(request.OutputSchemaJSON, assets.VariantProposalSchemaJSON) {
			t.Errorf("variant %s: expected the proposal schema asset as output schema", letter)
		}
		expectedFirstLine := shared.ProductLine("typescript") + "\n" + assets.FrameworkPage("typescript") + "variant: " + letter + " · style: " + designTestStyleOf(letter)
		_, afterCard, hasCard := strings.Cut(request.Prompt, "\n\n")
		if !hasCard || !strings.HasPrefix(request.Prompt, "TASK: plan_design:") || !strings.HasPrefix(afterCard, expectedFirstLine+"\n") {
			t.Errorf("variant %s: expected the task card then %q, got %q", letter, expectedFirstLine, request.Prompt)
		}
		if !strings.Contains(request.Prompt, `<data name="spec_skeleton">`) {
			t.Errorf("variant %s: expected the Go-built skeleton in the fill prompt", letter)
		}
	}
	for _, request := range harness.coreAdapter.requests {
		if request.ProfileName != sharedmodels.ProfileArchitect || request.Model != profile.Model || request.SystemPrompt != designTestSystemPrompt {
			t.Errorf("expected the architect profile, model and prompt, got %q %q %q", request.ProfileName, request.Model, request.SystemPrompt)
		}
		if len(request.AllowedTools) != 0 || strings.Join(request.WriteAllowlist, ",") != strings.Join(profile.WriteAllowlist, ",") {
			t.Errorf("expected no tools and the profile's allowlist, got %v and %v", request.AllowedTools, request.WriteAllowlist)
		}
		if request.MaxTurns != 5 || request.TokenBudget != profile.TokenBudget {
			t.Errorf("expected 5 max turns (3 rounds + 2) and the profile's budget, got %d and %d", request.MaxTurns, request.TokenBudget)
		}
		if request.ToolBudget == nil {
			t.Errorf("expected a tool budget on the design request")
		}
		if request.WorkingDirectory != designTestWorkingDirectory {
			t.Errorf("expected the working directory %q unchanged, got %q", designTestWorkingDirectory, request.WorkingDirectory)
		}
	}
}

// T14 (R07, E10): a proposal core error comes back unchanged and blocks the phase; no later variant runs.
func TestProposeVariantsReturnsCoreErrorsUnchanged(t *testing.T) {
	harness := newDesignTestHarness(t)
	coreError := sharederrors.NewErrCoreUpstream("model refused")
	harness.coreAdapter.replies[designmodels.VariantLetterA] = []designCoreReply{{err: coreError}}

	_, err := harness.newService().ProposeVariants(context.Background(), 3)

	if !errors.Is(err, coreError) {
		t.Fatalf("expected the core error unchanged, got %v", err)
	}
	requireExitCode(t, err, sharederrors.ExitCodeDependencyUnavailable)
	if len(harness.coreAdapter.requestsWithKey("b")) != 0 {
		t.Errorf("expected no proposal run for b")
	}
	designRequireBlockedWithCode(t, harness.phaseService, "core_upstream_error")
}

// T19 (R11, R15, R16): every variant has its five files and a full record; one audit entry; the phase stays running.
func TestProposeVariantsSavesEveryFileOfEachVariant(t *testing.T) {
	harness := newDesignTestHarness(t)

	variants, err := harness.newService().ProposeVariants(context.Background(), 3)

	requireNoError(t, err, "ProposeVariants")
	if len(variants) != 3 {
		t.Fatalf("expected 3 variants, got %d", len(variants))
	}
	for index, letter := range []string{"a", "b", "c"} {
		for _, fileName := range designVariantFileNames() {
			if !harness.fileExists(t, "variants/"+letter+"/"+fileName) {
				t.Errorf("expected variants/%s/%s", letter, fileName)
			}
		}
		record, err := harness.variantRepository().FindVariantRecord(letter)
		requireNoError(t, err, "FindVariantRecord")
		specPath := "variants/" + letter + "/spec.yaml"
		expectedHash := harness.specHashAt(t, specPath)
		if record.SchemaVersion != designmodels.CurrentVariantRecordSchemaVersion || record.Letter != letter || record.Style != designTestStyleOf(letter) {
			t.Errorf("unexpected record header %+v", record)
		}
		if record.DesignRunID != designTestRunID || record.SpecPath != specPath || record.SpecHash != expectedHash || len(record.SpecHash) != 64 {
			t.Errorf("unexpected record run, path or hash %+v (want hash %s)", record, expectedHash)
		}
		if record.SessionID != designTestBaseSessionID || record.Attempts != 1 {
			t.Errorf("unexpected session or attempts %q %d", record.SessionID, record.Attempts)
		}
		if !strings.Contains(record.Title, designTestTitleMarker) || len(record.Tradeoffs) != 1 {
			t.Errorf("expected the proposal's title and trade-offs, got %q %v", record.Title, record.Tradeoffs)
		}
		if record.CostProjection == nil || record.CostUnknownReason != "" || !record.CreatedAt.Equal(testutil.FixedTime) {
			t.Errorf("unexpected cost or time %+v", record)
		}
		variant := variants[index]
		if variant.Record.Letter != letter || variant.Spec == nil || variant.Spec.ID != designTestSpecID(letter) {
			t.Errorf("expected variant %s in letter order, got %+v", letter, variant.Record)
		}
		if !variant.Lint.Passed || variant.Review.SpecHash != expectedHash || variant.Score.SpecID != designTestSpecID(letter) {
			t.Errorf("unexpected lint, review or score of %s", letter)
		}
	}
	entries := harness.phaseService.auditEntries
	if len(entries) != 1 || entries[0].Kind != "design_variants_proposed" || entries[0].Subject != designTestRunID || entries[0].Detail != "a,b,c" || entries[0].By != "forge" {
		t.Errorf("expected one design_variants_proposed audit entry, got %+v", entries)
	}
	if len(harness.phaseService.completedPhases) != 0 || len(harness.phaseService.gates) != 0 {
		t.Errorf("expected the phase to stay running with no gate")
	}
	designRequireNotBlocked(t, harness.phaseService)
}

// T20 (R15, E21): when review fails on b, b has no score.json and no variant.json.
func TestProposeVariantsWritesVariantRecordLast(t *testing.T) {
	harness := newDesignTestHarness(t)
	reviewError := verifyerrors.NewErrNoJudgeAvailable("codex is not installed", "no core judge")
	harness.reviewService.errorsByPath["variants/b/spec.yaml"] = reviewError

	_, err := harness.newService().ProposeVariants(context.Background(), 3)

	if !errors.Is(err, reviewError) {
		t.Fatalf("expected the review error, got %v", err)
	}
	for _, path := range []string{"variants/b/spec.yaml", "variants/b/lint.json", "variants/a/variant.json"} {
		if !harness.fileExists(t, path) {
			t.Errorf("expected %s to be saved", path)
		}
	}
	for _, path := range []string{"variants/b/review.json", "variants/b/score.json", "variants/b/variant.json"} {
		if harness.fileExists(t, path) {
			t.Errorf("expected %s not to be written", path)
		}
	}
}

// T21 (R12, E19, E-32): a wrapped ErrLintFailed keeps the failed report and the run goes on.
func TestProposeVariantsKeepsAFailedLintReportAndContinues(t *testing.T) {
	harness := newDesignTestHarness(t)
	harness.lintService.errorCountByPath["variants/b/spec.yaml"] = 2
	harness.lintService.wrapLintFailed = true

	variants, err := harness.newService().ProposeVariants(context.Background(), 3)

	requireNoError(t, err, "ProposeVariants")
	lint, err := harness.variantRepository().FindVariantLint(designmodels.VariantLetterB)
	requireNoError(t, err, "FindVariantLint")
	if lint.Passed || lint.ErrorCount != 2 || len(lint.Report.Findings) != 2 {
		t.Errorf("expected a failed lint with 2 errors, got %+v", lint)
	}
	if len(variants) != 3 || variants[1].Lint.Passed || !variants[0].Lint.Passed {
		t.Errorf("expected b failed and a passed in the returned variants")
	}
	if !harness.fileExists(t, "variants/c/variant.json") {
		t.Errorf("expected c to be proposed after b failed lint")
	}
}

// A variant that fails lint gets one repair in its own session: the architect sees each lint error and returns a
// corrected proposal, which is saved and linted again.
func TestProposeVariantsRepairsLintErrorsOnceInTheSameSession(t *testing.T) {
	harness := newDesignTestHarness(t)
	harness.lintService.errorCountByPath["variants/a/spec.yaml"] = 1
	harness.lintService.passesOnRelint = true

	_, err := harness.newService().ProposeVariants(context.Background(), 2)

	requireNoError(t, err, "ProposeVariants")
	proposalRequests := harness.coreAdapter.requestsWithKey("a")
	repairRequests := harness.coreAdapter.requestsWithKey("a-repair")
	if len(proposalRequests) != 1 || len(repairRequests) != 1 {
		t.Fatalf("expected one proposal and one lint repair for a, got %d and %d", len(proposalRequests), len(repairRequests))
	}
	if repairRequests[0].ResumeSessionID != proposalRequests[0].ResumeSessionID {
		t.Errorf("expected the lint repair to resume the proposal's session %q, got %q", proposalRequests[0].ResumeSessionID, repairRequests[0].ResumeSessionID)
	}
	if !strings.Contains(repairRequests[0].Prompt, `"L0-03 nodes[4]: missing idempotency key"`) {
		t.Errorf("expected the lint error in the repair prompt:\n%s", repairRequests[0].Prompt)
	}
	lint, err := harness.variantRepository().FindVariantLint(designmodels.VariantLetterA)
	requireNoError(t, err, "FindVariantLint")
	record, err := harness.variantRepository().FindVariantRecord(designmodels.VariantLetterA)
	requireNoError(t, err, "FindVariantRecord")
	if !lint.Passed || record.Attempts != 2 {
		t.Errorf("expected the repaired variant to pass lint after 2 attempts, got passed=%v attempts=%d", lint.Passed, record.Attempts)
	}
	if len(harness.coreAdapter.requestsWithKey("b-repair")) != 0 {
		t.Errorf("expected no repair for b, which passed lint")
	}
}

// When the lint repair returns a proposal that fails the proposal checks, the first proposal and its failed lint
// are kept, and the design run goes on.
func TestProposeVariantsKeepsTheFirstProposalWhenTheLintRepairIsInvalid(t *testing.T) {
	harness := newDesignTestHarness(t)
	harness.lintService.errorCountByPath["variants/a/spec.yaml"] = 1
	harness.coreAdapter.replies["a-repair"] = []designCoreReply{{structuredOutput: "{}"}}

	variants, err := harness.newService().ProposeVariants(context.Background(), 2)

	requireNoError(t, err, "ProposeVariants")
	lint, err := harness.variantRepository().FindVariantLint(designmodels.VariantLetterA)
	requireNoError(t, err, "FindVariantLint")
	record, err := harness.variantRepository().FindVariantRecord(designmodels.VariantLetterA)
	requireNoError(t, err, "FindVariantRecord")
	if lint.Passed || lint.ErrorCount != 1 || record.Attempts != 1 {
		t.Errorf("expected the first proposal's failed lint and 1 attempt, got passed=%v errors=%d attempts=%d", lint.Passed, lint.ErrorCount, record.Attempts)
	}
	if len(variants) != 2 || !harness.fileExists(t, "variants/b/variant.json") {
		t.Errorf("expected the run to go on and propose b")
	}
}

// T22 (R12, R13, E20, E21): other lint errors and review errors come back unchanged and block the phase.
func TestProposeVariantsReturnsOtherLintAndReviewErrorsUnchanged(t *testing.T) {
	lintError := designerrors.NewErrLintRulesMisconfigured("no rules")
	reviewError := verifyerrors.NewErrNoJudgeAvailable("codex is not installed", "no core judge")
	testCases := []struct {
		name      string
		arrange   func(harness *designTestHarness)
		expected  error
		exitCode  int
		errorCode string
	}{
		{name: "lint misconfigured", arrange: func(harness *designTestHarness) { harness.lintService.errorsByPath["variants/a/spec.yaml"] = lintError },
			expected: lintError, exitCode: sharederrors.ExitCodeInternalError, errorCode: "lint_rules_misconfigured"},
		{name: "no judge", arrange: func(harness *designTestHarness) {
			harness.reviewService.errorsByPath["variants/a/spec.yaml"] = reviewError
		},
			expected: reviewError, exitCode: sharederrors.ExitCodeDependencyUnavailable, errorCode: "no_judge_available"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newDesignTestHarness(t)
			testCase.arrange(harness)

			_, err := harness.newService().ProposeVariants(context.Background(), 3)

			if !errors.Is(err, testCase.expected) {
				t.Fatalf("expected the error unchanged, got %v", err)
			}
			assertExitCodeAndErrorCode(t, err, testCase.exitCode, testCase.errorCode)
			designRequireBlockedWithCode(t, harness.phaseService, testCase.errorCode)
			if harness.fileExists(t, "variants/a/variant.json") {
				t.Errorf("expected no variant.json for a")
			}
		})
	}
}

// T23 (R14, E22): a cost that cannot be projected is saved as unknown and scoring gets nil.
func TestProposeVariantsRecordsUnknownCostAndScoresWithNil(t *testing.T) {
	testCases := []struct {
		name    string
		costErr error
	}{
		{name: "not projectable", costErr: sharederrors.NewErrCostNotProjectable("the trigger is a webhook", nil)},
		{name: "unknown model price", costErr: sharederrors.NewErrUnknownModelPrice("mystery-model", "draft", []string{"claude-opus-5-5"})},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newDesignTestHarness(t)
			harness.costService.errorsBySpecID[designTestSpecID(designmodels.VariantLetterB)] = testCase.costErr

			variants, err := harness.newService().ProposeVariants(context.Background(), 3)

			requireNoError(t, err, "ProposeVariants")
			record, err := harness.variantRepository().FindVariantRecord(designmodels.VariantLetterB)
			requireNoError(t, err, "FindVariantRecord")
			if record.CostProjection != nil || record.CostUnknownReason != testCase.costErr.Error() {
				t.Errorf("expected a null projection and the reason %q, got %+v and %q", testCase.costErr.Error(), record.CostProjection, record.CostUnknownReason)
			}
			if harness.scoringService.seenCosts[designTestSpecID(designmodels.VariantLetterB)] != nil {
				t.Errorf("expected scoring to get a nil cost for b")
			}
			if harness.scoringService.seenCosts[designTestSpecID(designmodels.VariantLetterA)] == nil {
				t.Errorf("expected scoring to get a's cost")
			}
			if variants[1].Score.CostKnown || variants[1].Record.CostProjection != nil {
				t.Errorf("expected b's cost to be unknown in the returned variants")
			}
		})
	}
}

// T24 (R17, E23): a failed write of lint.json is ErrSavingVariant naming the file, and the phase is blocked.
func TestProposeVariantsMapsSaveFailuresToSavingVariant(t *testing.T) {
	harness := newDesignTestHarness(t)
	harness.fileStore.writeFailures["variants/a/lint.json"] = -1

	_, err := harness.newService().ProposeVariants(context.Background(), 3)

	var savingError *designerrors.ErrSavingVariant
	if !errors.As(err, &savingError) {
		t.Fatalf("expected ErrSavingVariant, got %v", err)
	}
	if savingError.Letter != designmodels.VariantLetterA || savingError.Path != "variants/a/lint.json" || !errors.Is(err, testutil.ErrDiskFull) {
		t.Errorf("expected letter a, path variants/a/lint.json and the disk error, got %+v", savingError)
	}
	assertExitCodeAndErrorCode(t, err, sharederrors.ExitCodeInternalError, "variant_save_failed")
	designRequireBlockedWithCode(t, harness.phaseService, "variant_save_failed")
}

// T25 (R17, E24, E25): a failing BlockPhase is logged and the original error is returned; a cancel blocks with "internal".
func TestProposeVariantsReturnsTheOriginalErrorWhenBlockPhaseFails(t *testing.T) {
	t.Run("block phase fails", func(t *testing.T) {
		harness := newDesignTestHarness(t)
		coreError := sharederrors.NewErrCoreUpstream("model refused")
		harness.coreAdapter.replies[designmodels.VariantLetterA] = []designCoreReply{{err: coreError}}
		harness.phaseService.blockError = testutil.ErrDiskFull

		_, err := harness.newService().ProposeVariants(context.Background(), 3)

		if !errors.Is(err, coreError) || errors.Is(err, testutil.ErrDiskFull) {
			t.Fatalf("expected only the original core error, got %v", err)
		}
		foundBlockLog := false
		for _, record := range designLogRecords(t, harness.logBuffer) {
			level, _ := record["level"].(string)
			message, _ := record["msg"].(string)
			if (level == "ERROR" || level == "WARN") && strings.Contains(strings.ToLower(message), "block") {
				foundBlockLog = true
			}
		}
		if !foundBlockLog {
			t.Errorf("expected the BlockPhase failure to be logged, got %s", harness.logBuffer.String())
		}
	})

	t.Run("context cancelled during the second proposal", func(t *testing.T) {
		harness := newDesignTestHarness(t)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		harness.coreAdapter.replies["b"] = []designCoreReply{{cancel: cancel}}

		_, err := harness.newService().ProposeVariants(ctx, 3)

		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
		designRequireBlockedWithCode(t, harness.phaseService, "internal")
		if harness.fileExists(t, "variants/b/variant.json") {
			t.Errorf("expected no record for b")
		}
	})
}

// T27 (R26, E-62): the log has the run id and count but no prompt, proposal, claim, intent or spec text.
func TestProposeVariantsNeverLogsPromptOrProposalText(t *testing.T) {
	harness := newDesignTestHarness(t)

	_, err := harness.newService().ProposeVariants(context.Background(), 3)

	requireNoError(t, err, "ProposeVariants")
	logText := harness.logBuffer.String()
	forbiddenTexts := []string{
		designTestTitleMarker, designTestSummaryMarker, designTestTradeoffMarker, "SYSTEMPROMPTMARKER",
		"The X API limits", testutil.NewXPostingIntent().Goal, "mcp:x/create_post", "Read the intent and research below",
	}
	for _, forbidden := range forbiddenTexts {
		if strings.Contains(logText, forbidden) {
			t.Errorf("expected the log never to contain %q:\n%s", forbidden, logText)
		}
	}
	foundProposedLine := false
	for _, record := range designLogRecords(t, harness.logBuffer) {
		if record["msg"] != "design variants proposed" {
			continue
		}
		foundProposedLine = true
		if !strings.Contains(logText, designTestRunID) {
			t.Errorf("expected the run id in the log line")
		}
		foundCount := false
		for _, value := range record {
			if value == float64(3) {
				foundCount = true
			}
		}
		if !foundCount {
			t.Errorf("expected the count 3 in %v", record)
		}
	}
	if !foundProposedLine {
		t.Errorf("expected the line \"design variants proposed\", got %s", logText)
	}
}

// T51 (R03, edge cases E-06, E-07): corrupt research files pass through; unreadable ones are ErrLoadingDesignInput naming the file.
func TestProposeVariantsReportsCorruptOrUnreadableResearchFiles(t *testing.T) {
	testCases := []struct {
		name         string
		path         string
		corrupt      bool
		exitCode     int
		errorCode    string
		expectedFile string
	}{
		{name: "reference corrupt", path: "runs/current/work/research/reference.json", corrupt: true, exitCode: sharederrors.ExitCodeInternalError, errorCode: "research_file_corrupt"},
		{name: "gaps corrupt", path: "runs/current/work/research/gaps.json", corrupt: true, exitCode: sharederrors.ExitCodeInternalError, errorCode: "research_file_corrupt"},
		{name: "reference unreadable", path: "runs/current/work/research/reference.json", exitCode: sharederrors.ExitCodeInternalError, errorCode: "design_input_load_failed", expectedFile: "runs/current/work/research/reference.json"},
		{name: "gaps unreadable", path: "runs/current/work/research/gaps.json", exitCode: sharederrors.ExitCodeInternalError, errorCode: "design_input_load_failed", expectedFile: "runs/current/work/research/gaps.json"},
		{name: "claims unreadable", path: "runs/current/work/research/claims.jsonl", exitCode: sharederrors.ExitCodeInternalError, errorCode: "design_input_load_failed", expectedFile: "runs/current/work/research/claims.jsonl"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newDesignTestHarness(t)
			if testCase.corrupt {
				requireNoError(t, harness.memoryStore.WriteFile(testCase.path, []byte("not json")), "arrange")
			} else {
				harness.fileStore.readErrors[testCase.path] = fs.ErrPermission
			}

			_, err := harness.newService().ProposeVariants(context.Background(), 3)

			assertExitCodeAndErrorCode(t, err, testCase.exitCode, testCase.errorCode)
			if testCase.corrupt {
				var corruptError *researcherrors.ErrResearchFileCorrupt
				if !errors.As(err, &corruptError) {
					t.Errorf("expected the research error unchanged, got %v", err)
				}
			} else {
				var loadingError *designerrors.ErrLoadingDesignInput
				if !errors.As(err, &loadingError) || loadingError.File != testCase.expectedFile || !errors.Is(err, fs.ErrPermission) {
					t.Errorf("expected ErrLoadingDesignInput naming %s, got %v", testCase.expectedFile, err)
				}
			}
			if len(harness.coreAdapter.requests) != 0 {
				t.Errorf("expected no core call")
			}
			designRequireBlockedBeforeRunWithCode(t, harness.phaseService, testCase.errorCode)
		})
	}
}

// T53 (R05, §4.3, edge case E-13): a clock in another zone still gives a UTC run id and UTC created_at.
func TestProposeVariantsUsesUTCForTheRunIdentifierAndCreatedAt(t *testing.T) {
	harness := newDesignTestHarness(t)
	harness.clock = designTestIndiaClock

	_, err := harness.newService().ProposeVariants(context.Background(), 2)

	requireNoError(t, err, "ProposeVariants")
	if harness.coreAdapter.requests[0].RunID != designTestRunID {
		t.Errorf("expected run id %s, got %s", designTestRunID, harness.coreAdapter.requests[0].RunID)
	}
	data, err := harness.memoryStore.ReadFile("variants/a/variant.json")
	requireNoError(t, err, "read variant.json")
	if !strings.Contains(string(data), `"created_at": "2026-11-28T09:00:00Z"`) {
		t.Errorf("expected created_at in UTC, got %s", data)
	}
}

// T54 (R05, R16, edge case E-14): a second run replaces every variant file and adds a second audit entry.
func TestProposeVariantsTwiceReplacesTheVariantsAndAuditsBothRuns(t *testing.T) {
	harness := newDesignTestHarness(t)
	_, firstError := harness.newService().ProposeVariants(context.Background(), 3)
	requireNoError(t, firstError, "first ProposeVariants")
	harness.randomSource = bytes.NewReader([]byte{0xd4, 0xe5, 0xf6})

	_, secondError := harness.newService().ProposeVariants(context.Background(), 2)

	requireNoError(t, secondError, "second ProposeVariants")
	secondRunID := "run-20261128T090000-d4e5f6"
	record, err := harness.variantRepository().FindVariantRecord(designmodels.VariantLetterA)
	requireNoError(t, err, "FindVariantRecord")
	if record.DesignRunID != secondRunID {
		t.Errorf("expected a's record from the second run, got %q", record.DesignRunID)
	}
	if harness.fileExists(t, "variants/c/variant.json") || harness.fileExists(t, "variants/c/spec.yaml") {
		t.Errorf("expected c from the first run to be deleted")
	}
	entries := harness.phaseService.auditEntries
	if len(entries) != 2 || entries[0].Subject != designTestRunID || entries[0].Detail != "a,b,c" || entries[1].Subject != secondRunID || entries[1].Detail != "a,b" {
		t.Errorf("expected one audit entry per run, got %+v", entries)
	}
}

// T55 (R05, §4.8, edge case E-16): a failed delete of an old variant is ErrSavingVariant, before any agent call.
func TestProposeVariantsMapsADeleteFailureToSavingVariant(t *testing.T) {
	harness := newDesignTestHarness(t)
	harness.fileStore.deleteError = testutil.ErrDiskFull

	_, err := harness.newService().ProposeVariants(context.Background(), 3)

	var savingError *designerrors.ErrSavingVariant
	if !errors.As(err, &savingError) || !errors.Is(err, testutil.ErrDiskFull) {
		t.Fatalf("expected ErrSavingVariant with the disk error, got %v", err)
	}
	assertExitCodeAndErrorCode(t, err, sharederrors.ExitCodeInternalError, "variant_save_failed")
	if len(harness.coreAdapter.requests) != 0 {
		t.Errorf("expected no core call")
	}
	designRequireBlockedWithCode(t, harness.phaseService, "variant_save_failed")
}

// T56 (R07, S09 step 5): every design call starts fresh, never resumes a whole earlier conversation.
func TestProposeVariantsStartsEveryDesignCallFresh(t *testing.T) {
	harness := newDesignTestHarness(t)

	_, err := harness.newService().ProposeVariants(context.Background(), 3)

	requireNoError(t, err, "ProposeVariants")
	if len(harness.coreAdapter.requests) != 4 {
		t.Fatalf("expected one plan call and three variant calls, got %d", len(harness.coreAdapter.requests))
	}
	for _, request := range harness.coreAdapter.requests {
		if request.ResumeSessionID != "" {
			t.Errorf("expected a fresh session, got resume %q for %s", request.ResumeSessionID, request.RunID)
		}
	}
	if len(harness.coreAdapter.forkedFrom) != 0 {
		t.Errorf("expected no fork, got %v", harness.coreAdapter.forkedFrom)
	}
}

// T58 (R14, edge case E-35): any other cost error comes back unchanged and blocks the phase with "internal".
func TestProposeVariantsReturnsOtherCostErrorsUnchanged(t *testing.T) {
	harness := newDesignTestHarness(t)
	harness.costService.errorsBySpecID[designTestSpecID(designmodels.VariantLetterA)] = errDesignTestCostFailure

	_, err := harness.newService().ProposeVariants(context.Background(), 3)

	if !errors.Is(err, errDesignTestCostFailure) {
		t.Fatalf("expected the cost error unchanged, got %v", err)
	}
	requireExitCode(t, err, sharederrors.ExitCodeInternalError)
	designRequireBlockedWithCode(t, harness.phaseService, "internal")
	if harness.fileExists(t, "variants/a/score.json") || harness.fileExists(t, "variants/a/variant.json") {
		t.Errorf("expected no score.json or variant.json for a")
	}
}

// T59 (R23, §4.8, edge case E-36): a failed write of any one of the five files is ErrSavingVariant naming it.
func TestProposeVariantsMapsAWriteFailureOfEveryVariantFile(t *testing.T) {
	for _, fileName := range designVariantFileNames() {
		t.Run(fileName, func(t *testing.T) {
			harness := newDesignTestHarness(t)
			path := "variants/a/" + fileName
			harness.fileStore.writeFailures[path] = -1

			_, err := harness.newService().ProposeVariants(context.Background(), 3)

			var savingError *designerrors.ErrSavingVariant
			if !errors.As(err, &savingError) {
				t.Fatalf("expected ErrSavingVariant, got %v", err)
			}
			if savingError.Path != path || savingError.Letter != designmodels.VariantLetterA {
				t.Errorf("expected path %s and letter a, got %+v", path, savingError)
			}
			assertExitCodeAndErrorCode(t, err, sharederrors.ExitCodeInternalError, "variant_save_failed")
			designRequireBlockedWithCode(t, harness.phaseService, "variant_save_failed")
			if harness.fileExists(t, "variants/a/variant.json") {
				t.Errorf("expected no variant.json after a failed write")
			}
		})
	}
}

// T62 (R12, edge case E-33): ErrLintFailed with an empty report still saves a failed lint.json and the run goes on.
func TestProposeVariantsKeepsAFailedLintWithAnEmptyReport(t *testing.T) {
	harness := newDesignTestHarness(t)
	harness.lintService.errorCountByPath["variants/b/spec.yaml"] = 2
	harness.lintService.emptyReportOnFailure = true

	variants, err := harness.newService().ProposeVariants(context.Background(), 3)

	requireNoError(t, err, "ProposeVariants")
	lint, err := harness.variantRepository().FindVariantLint(designmodels.VariantLetterB)
	requireNoError(t, err, "FindVariantLint")
	if lint.Passed {
		t.Errorf("expected lint.json of b to be failed, got %+v", lint)
	}
	if len(variants) != 3 || variants[1].Lint.Passed || !harness.fileExists(t, "variants/c/variant.json") {
		t.Errorf("expected b not pickable and c still proposed")
	}
}
