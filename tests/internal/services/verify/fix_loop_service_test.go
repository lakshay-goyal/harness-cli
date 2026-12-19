package verify_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	verify "harness_cli/internal/services/verify"
	"harness_cli/internal/types"

	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/apperrors/deployerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/apperrors/verifyerrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/deployrepositories"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/build"
	"harness_cli/internal/testutil"
)

// fixLoopAnswerProblemBlock is how BuildNodePrompt opens the answer_problem data block (S46 §4.5).
const fixLoopAnswerProblemBlock = `<forge-data name="answer_problem">`

// fixLoopDraftEvidence is the evidence of the standard draft failure with the given message.
func fixLoopDraftEvidence(message string) []sharedmodels.CheckFailure {
	return []sharedmodels.CheckFailure{{Assertion: fixLoopDraftAssertion, Message: message, NodeID: "draft"}}
}

// T10 (R01; §4.7): every nil dependency and every bad setting is ErrFixMisconfigured naming it.
func TestNewFixLoopServiceRejectsMissingDependencies(t *testing.T) {
	dependencyCases := []struct {
		name  string
		clear func(dependencies *types.FixLoopDependencies)
	}{
		{name: "VerifyService", clear: func(dependencies *types.FixLoopDependencies) { dependencies.VerifyService = nil }},
		{name: "PhaseService", clear: func(dependencies *types.FixLoopDependencies) { dependencies.PhaseService = nil }},
		{name: "SpecService", clear: func(dependencies *types.FixLoopDependencies) { dependencies.SpecService = nil }},
		{name: "IntentService", clear: func(dependencies *types.FixLoopDependencies) { dependencies.IntentService = nil }},
		{name: "ProfileService", clear: func(dependencies *types.FixLoopDependencies) { dependencies.ProfileService = nil }},
		{name: "CoreAdapter", clear: func(dependencies *types.FixLoopDependencies) { dependencies.CoreAdapter = nil }},
		{name: "EventSink", clear: func(dependencies *types.FixLoopDependencies) { dependencies.EventSink = nil }},
		{name: "ProjectFileStore", clear: func(dependencies *types.FixLoopDependencies) { dependencies.ProjectFileStore = nil }},
		{name: "BlockedReportRepository", clear: func(dependencies *types.FixLoopDependencies) { dependencies.BlockedReportRepository = nil }},
		{name: "DeploymentRepository", clear: func(dependencies *types.FixLoopDependencies) { dependencies.DeploymentRepository = nil }},
		{name: "Clock", clear: func(dependencies *types.FixLoopDependencies) { dependencies.Clock = nil }},
		{name: "RandomSource", clear: func(dependencies *types.FixLoopDependencies) { dependencies.RandomSource = nil }},
		{name: "Logger", clear: func(dependencies *types.FixLoopDependencies) { dependencies.Logger = nil }},
	}
	for _, testCase := range dependencyCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newFixLoopFixture(t)
			dependencies := fixture.dependencies()
			testCase.clear(&dependencies)

			service, err := verify.NewFixLoopService(dependencies, fixture.settings)

			var misconfigured *verifyerrors.ErrFixMisconfigured
			if !errors.As(err, &misconfigured) || misconfigured.Dependency != testCase.name {
				t.Fatalf("expected ErrFixMisconfigured naming %s, got %v", testCase.name, err)
			}
			if service != nil {
				t.Errorf("expected no service, got %v", service)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
				t.Errorf("expected exit 1, got %d", sharederrors.ExitCodeFor(err))
			}
		})
	}

	settingCases := []struct {
		name            string
		settings        types.FixLoopSettings
		expectedNameBit string
	}{
		{name: "relative project folder", settings: types.FixLoopSettings{Budget: types.FixBudget{MaxTries: 3, TokenBudget: 200000}, ProjectDirectory: "my-x-scheduler"}, expectedNameBit: "ProjectDirectory"},
		{name: "too many tries", settings: types.FixLoopSettings{Budget: types.FixBudget{MaxTries: 11, TokenBudget: 200000}, ProjectDirectory: fixLoopProjectDirectory}, expectedNameBit: "MaxTries"},
		{name: "negative tries", settings: types.FixLoopSettings{Budget: types.FixBudget{MaxTries: -1, TokenBudget: 200000}, ProjectDirectory: fixLoopProjectDirectory}, expectedNameBit: "MaxTries"},
		{name: "token budget too small", settings: types.FixLoopSettings{Budget: types.FixBudget{MaxTries: 3, TokenBudget: 999}, ProjectDirectory: fixLoopProjectDirectory}, expectedNameBit: "TokenBudget"},
	}
	for _, testCase := range settingCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newFixLoopFixture(t)

			_, err := verify.NewFixLoopService(fixture.dependencies(), testCase.settings)

			var misconfigured *verifyerrors.ErrFixMisconfigured
			if !errors.As(err, &misconfigured) || !strings.Contains(misconfigured.Dependency, testCase.expectedNameBit) {
				t.Errorf("expected ErrFixMisconfigured naming %s, got %v", testCase.expectedNameBit, err)
			}
		})
	}
}

// T11 (R01, R02; spec E01): a passing first run comes back as it is, with 0 tries used and no builder run.
func TestRunFixLoopReturnsAPassingRunWithoutCallingTheBuilder(t *testing.T) {
	fixture := newFixLoopFixture(t)
	passAnswer := fixLoopPassAnswer(fixLoopFirstReportPath, true)
	fixture.queueVerify(passAnswer)
	verifyRequest := requests.VerifyRequest{K: 5, ScopedNodeIDs: []string{"draft"}}

	outcome, err := fixture.run(verifyRequest, verify.UseConfiguredFixTries)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if !reflect.DeepEqual(outcome.Verify, passAnswer.outcome) {
		t.Errorf("expected the verify outcome unchanged, got %+v", outcome.Verify)
	}
	expectedOutcome := types.FixLoopOutcome{Verify: passAnswer.outcome, TriesUsed: 0, MaxTries: 3, TokensUsed: 0, TokenBudget: 200000}
	if !reflect.DeepEqual(outcome, expectedOutcome) {
		t.Errorf("expected %+v, got %+v", expectedOutcome, outcome)
	}
	if !reflect.DeepEqual(fixture.verifyService.requests, []requests.VerifyRequest{verifyRequest}) {
		t.Errorf("expected one verify run with the request unchanged, got %+v", fixture.verifyService.requests)
	}
	if len(fixture.coreAdapter.requests) != 0 {
		t.Errorf("expected no builder run, got %d", len(fixture.coreAdapter.requests))
	}
	fixture.expectNoBlockedReport()
}

// T12 (R03; spec E02, E29; edge case E37): a blocked verdict, a missing input, a phase-order error or any other
// error comes back unchanged with no builder run and no blocked report.
func TestRunFixLoopReturnsBlockedAndOtherErrorsUnchanged(t *testing.T) {
	blockedReport := fixLoopReport(verifymodels.VerdictBlocked, map[string]verifymodels.LayerResult{
		verifymodels.LayerL0: {Status: sharedmodels.CheckStatusPass, Rules: 14},
		verifymodels.LayerL1: {Status: sharedmodels.CheckStatusUnknown, Nodes: []verifymodels.NodeResult{
			{ID: "draft", Kind: designmodels.NodeKindLLM, Status: sharedmodels.CheckStatusFail, Failures: fixLoopDraftEvidence(fixLoopDraftMessage)},
			{ID: "guard", Kind: designmodels.NodeKindCheck, Status: sharedmodels.CheckStatusUnknown},
		}},
	})
	testCases := []struct {
		name   string
		answer fixLoopVerifyAnswer
	}{
		{name: "blocked verdict", answer: fixLoopVerifyAnswer{
			outcome: types.VerifyOutcome{Report: blockedReport, ReportPath: fixLoopFirstReportPath},
			err:     verifyerrors.NewErrVerificationBlocked(fixLoopFirstReportPath, []string{verifymodels.LayerL1}),
		}},
		{name: "input missing", answer: fixLoopVerifyAnswer{err: verifyerrors.NewErrVerifyInputMissing("intent.yaml")}},
		{name: "phase out of order", answer: fixLoopVerifyAnswer{err: sharederrors.NewErrPhaseOutOfOrder("verify", "build", "running")}},
		{name: "any other error", answer: fixLoopVerifyAnswer{err: errors.New("something else broke")}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newFixLoopFixture(t)
			fixture.queueVerify(testCase.answer)

			outcome, err := fixture.run(requests.VerifyRequest{}, verify.UseConfiguredFixTries)

			if !errors.Is(err, testCase.answer.err) {
				t.Fatalf("expected the verify error unchanged, got %v", err)
			}
			if !reflect.DeepEqual(outcome.Verify, testCase.answer.outcome) || outcome.Blocked != nil || outcome.BlockedReportPath != "" {
				t.Errorf("expected the verify outcome and no blocked report, got %+v", outcome)
			}
			if len(fixture.coreAdapter.requests) != 0 || len(fixture.verifyService.requests) != 1 {
				t.Errorf("expected 1 verify run and no builder run, got %d and %d", len(fixture.verifyService.requests), len(fixture.coreAdapter.requests))
			}
			if len(fixture.phaseService.auditEntries) != 0 {
				t.Errorf("expected no audit entry, got %+v", fixture.phaseService.auditEntries)
			}
			fixture.expectNoBlockedReport()
		})
	}
}

// T13 (R05; spec E03): with 0 tries a failing run is S54's ErrVerificationFailed (exit 6), whether the 0 comes from
// the request or from the settings.
func TestRunFixLoopWithZeroTriesBehavesLikeVerify(t *testing.T) {
	testCases := []struct {
		name            string
		requestTries    int
		configuredTries int
	}{
		{name: "request says 0", requestTries: 0, configuredTries: 3},
		{name: "settings say 0", requestTries: verify.UseConfiguredFixTries, configuredTries: 0},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newFixLoopFixture(t)
			fixture.settings.Budget.MaxTries = testCase.configuredTries
			failAnswer := fixLoopDraftFailAnswer(fixLoopFirstReportPath, fixLoopDraftMessage)
			fixture.queueVerify(failAnswer)

			outcome, err := fixture.run(requests.VerifyRequest{}, testCase.requestTries)

			if !errors.Is(err, failAnswer.err) || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeCheckFailed {
				t.Fatalf("expected ErrVerificationFailed unchanged (exit 6), got %v", err)
			}
			if !reflect.DeepEqual(outcome.Verify, failAnswer.outcome) || outcome.TriesUsed != 0 || outcome.MaxTries != 0 || outcome.Blocked != nil {
				t.Errorf("unexpected outcome %+v", outcome)
			}
			if len(fixture.coreAdapter.requests) != 0 {
				t.Errorf("expected no builder run, got %d", len(fixture.coreAdapter.requests))
			}
			fixture.expectNoBlockedReport()
		})
	}
}

// T14 (R09, R15, R17; spec E06): one try repairs draft. The builder request matches S46's, the prompt is
// BuildNodePrompt with the evidence, the body is written with the spec-hash marker, then verify re-runs L1 and the
// original request, whose outcome comes back.
func TestRunFixLoopRepairsAFailingNodeAndRerunsTheFailedLayerThenTheFullRequest(t *testing.T) {
	fixture := newFixLoopFixture(t)
	finalAnswer := fixLoopPassAnswer("reports/verify-2026-11-28T09-00-3.json", true)
	fixture.queueVerify(
		fixLoopDraftFailAnswer(fixLoopFirstReportPath, fixLoopDraftMessage),
		fixLoopPassAnswer("reports/verify-2026-11-28T09-00-2.json", false),
		finalAnswer,
	)
	fixture.queueBuilder(fixLoopDraftAnswer(t, "1"))
	spec := fixture.specService.spec

	outcome, err := fixture.run(requests.VerifyRequest{}, verify.UseConfiguredFixTries)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	expectedOutcome := types.FixLoopOutcome{Verify: finalAnswer.outcome, TriesUsed: 1, MaxTries: 3, TokensUsed: fixLoopTokensPerTry, TokenBudget: 200000}
	if !reflect.DeepEqual(outcome, expectedOutcome) {
		t.Errorf("expected %+v, got %+v", expectedOutcome, outcome)
	}
	expectedRequests := []requests.VerifyRequest{{}, {TopLayer: verifymodels.LayerL1}, {}}
	if !reflect.DeepEqual(fixture.verifyService.requests, expectedRequests) {
		t.Errorf("expected verify runs %+v, got %+v", expectedRequests, fixture.verifyService.requests)
	}
	if len(fixture.coreAdapter.requests) != 1 {
		t.Fatalf("expected one builder run, got %d", len(fixture.coreAdapter.requests))
	}
	expectedPrompt := build.BuildNodePrompt(types.NodePromptInput{
		Node: fixLoopSpecNode(t, spec, "draft"), Spec: spec, Intent: fixture.intentService.intent,
		CurrentBody: fixLoopStartBody, CurrentPrompt: fixLoopStartPrompt, EarlierFailures: fixLoopDraftEvidence(fixLoopDraftMessage),
		Repair: true,
	})
	expectedBuilderRequest := types.AgentRunRequest{
		RunID:              "run-20261128T090000-0a1b2c",
		ProfileName:        sharedmodels.ProfileBuilder,
		SystemPrompt:       fixLoopSystemPrompt,
		Prompt:             expectedPrompt,
		Model:              "claude-opus-5-5",
		AllowedTools:       []string{"Read"},
		WriteAllowlist:     []string{"prompts/draft.md", "src/nodes/draft/body.ts"},
		ReadAllowlist:      []string{"prompts/draft.md", "src/nodes/draft/body.ts"},
		MaxTurns:           8,
		TokenBudget:        200000,
		OutputSchemaJSON:   assets.NodeBodySchemaJSON,
		WorkingDirectory:   fixLoopProjectDirectory,
		ThinkingLevel:      "low",
		ThinkingTokenLimit: 4000,
	}
	expectedBuilderRequest.ToolBudget = fixture.coreAdapter.requests[0].ToolBudget
	if expectedBuilderRequest.ToolBudget == nil {
		t.Errorf("expected a tool budget on the repair request")
	}
	if !reflect.DeepEqual(fixture.coreAdapter.requests[0], expectedBuilderRequest) {
		t.Errorf("expected builder request\n%+v\ngot\n%+v", expectedBuilderRequest, fixture.coreAdapter.requests[0])
	}
	if fixture.coreAdapter.sinks[0] == nil {
		t.Fatalf("expected an event sink passed to the core")
	}
	before := len(fixture.eventSink.Events)
	if err := fixture.coreAdapter.sinks[0].Emit(types.Event{RunID: "run-marker", Type: "test_marker"}); err != nil || len(fixture.eventSink.Events) != before+1 {
		t.Errorf("expected the wrapped sink to forward events to the fixture sink: %v", err)
	}
	expectedBody := build.BuilderMarkerLine("draft", fixLoopSpecHash) + "\n" + fixLoopDraftBody("1")
	if fixture.projectFile("src/nodes/draft/body.ts") != expectedBody || fixture.projectFile("prompts/draft.md") != fixLoopFixedPrompt {
		t.Errorf("expected the marked body and the new prompt written, got %q and %q", fixture.projectFile("src/nodes/draft/body.ts"), fixture.projectFile("prompts/draft.md"))
	}
	if !reflect.DeepEqual(fixture.projectStore.writtenPaths, []string{"prompts/draft.md", "src/nodes/draft/body.ts"}) {
		t.Errorf("expected the prompt then the body written, got %v", fixture.projectStore.writtenPaths)
	}
	fixture.expectNoBlockedReport()
}

// Branch review B02: a canary or live deployment is never repaired in place; the failing report comes back with
// ErrDeployedWorkflowImmutable (exit 4) and no builder run or write. An undeployed workflow is repaired as usual.
func TestRunFixLoopNeverRepairsADeployedWorkflowInPlace(t *testing.T) {
	testCases := []struct {
		name            string
		status          string
		expectedRefused bool
	}{
		{name: "canary", status: deploymodels.DeploymentStatusCanary, expectedRefused: true},
		{name: "live", status: deploymodels.DeploymentStatusLive, expectedRefused: true},
		{name: "undeployed", status: deploymodels.DeploymentStatusUndeployed, expectedRefused: false},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newFixLoopFixture(t)
			deployment := &deploymodels.Deployment{SchemaVersion: 1, EntryID: "forge-0123456789ab", Status: testCase.status}
			if err := deployrepositories.NewDeploymentRepository(fixture.deployStore).SaveDeployment(deployment); err != nil {
				t.Fatal(err)
			}
			fixture.queueVerify(
				fixLoopDraftFailAnswer(fixLoopFirstReportPath, fixLoopDraftMessage),
				fixLoopPassAnswer("reports/verify-2026-11-28T09-00-2.json", false),
				fixLoopPassAnswer("reports/verify-2026-11-28T09-00-3.json", true),
			)
			fixture.queueBuilder(fixLoopDraftAnswer(t, "1"))

			_, err := fixture.run(requests.VerifyRequest{}, verify.UseConfiguredFixTries)

			var immutable *deployerrors.ErrDeployedWorkflowImmutable
			if errors.As(err, &immutable) != testCase.expectedRefused {
				t.Fatalf("expected refused %v, got %v", testCase.expectedRefused, err)
			}
			if !testCase.expectedRefused {
				return
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeConflict || !strings.Contains(err.Error(), "changing it is not available from the chat yet") {
				t.Errorf("expected exit 4 saying the chat cannot change it yet, got %d: %v", sharederrors.ExitCodeFor(err), err)
			}
			if len(fixture.coreAdapter.requests) != 0 || len(fixture.projectStore.writtenPaths) != 0 {
				t.Errorf("expected no builder run and no write, got %d runs and %v", len(fixture.coreAdapter.requests), fixture.projectStore.writtenPaths)
			}
		})
	}
}

// Branch review B02: an unreadable deployment.json fails closed with ErrLoadingDeployment and no builder run.
func TestRunFixLoopWithAnUnreadableDeploymentReturnsTheLoadError(t *testing.T) {
	fixture := newFixLoopFixture(t)
	fixture.deployStore = testutil.FailingFileStore{}
	fixture.queueVerify(fixLoopDraftFailAnswer(fixLoopFirstReportPath, fixLoopDraftMessage))

	_, err := fixture.run(requests.VerifyRequest{}, verify.UseConfiguredFixTries)

	var loadingError *deployerrors.ErrLoadingDeployment
	if !errors.As(err, &loadingError) || !errors.Is(err, testutil.ErrDiskFull) {
		t.Fatalf("expected ErrLoadingDeployment keeping disk full, got %v", err)
	}
	if len(fixture.coreAdapter.requests) != 0 {
		t.Errorf("expected no builder run, got %d", len(fixture.coreAdapter.requests))
	}
}

// T15 (R10, R16, R18, R19; spec E07; edge case E38): three still-failing tries end in a saved blocked report with
// every attempt, the summed tokens and the newest failure; spec, intent and profile are loaded once per loop.
func TestRunFixLoopWritesABlockedReportWhenTriesRunOut(t *testing.T) {
	fixture := newFixLoopFixture(t)
	lastAnswer := fixLoopDraftFailAnswer("reports/verify-2026-11-28T09-00-4.json", "got 301 characters")
	fixture.queueVerify(
		fixLoopDraftFailAnswer(fixLoopFirstReportPath, fixLoopDraftMessage),
		fixLoopDraftFailAnswer("reports/verify-2026-11-28T09-00-2.json", fixLoopDraftMessage),
		fixLoopDraftFailAnswer("reports/verify-2026-11-28T09-00-3.json", "got 305 characters"),
		lastAnswer,
	)
	fixture.queueBuilder(fixLoopDraftAnswer(t, "1"), fixLoopDraftAnswer(t, "2"), fixLoopDraftAnswer(t, "3"))

	outcome, err := fixture.run(requests.VerifyRequest{}, verify.UseConfiguredFixTries)

	budgetExhausted := fixLoopExpectBudgetExhausted(t, err, verifymodels.BlockedStopTriesExhausted)
	expectedError := verifyerrors.ErrFixBudgetExhausted{
		ReportPath: fixLoopBlockedPath, StopReason: verifymodels.BlockedStopTriesExhausted,
		NodeID: "draft", Layer: verifymodels.LayerL1, Assertion: fixLoopDraftAssertion, Attempts: 3,
	}
	if *budgetExhausted != expectedError {
		t.Errorf("expected %+v, got %+v", expectedError, *budgetExhausted)
	}
	if outcome.Blocked == nil || outcome.BlockedReportPath != fixLoopBlockedPath {
		t.Fatalf("expected the blocked report at %s, got %q", fixLoopBlockedPath, outcome.BlockedReportPath)
	}
	if !reflect.DeepEqual(outcome.Verify, lastAnswer.outcome) || outcome.TriesUsed != 3 || outcome.MaxTries != 3 || outcome.TokensUsed != 3*fixLoopTokensPerTry || outcome.TokenBudget != 200000 {
		t.Errorf("unexpected outcome counts %+v", outcome)
	}
	saved := fixture.savedBlockedReport(fixLoopBlockedPath)
	if !reflect.DeepEqual(saved, *outcome.Blocked) {
		t.Errorf("expected the saved report to equal the returned one\n%+v\n%+v", saved, *outcome.Blocked)
	}
	fixLoopExpectTriesExhaustedReport(t, saved)
	expectedRequests := []requests.VerifyRequest{{}, {TopLayer: verifymodels.LayerL1}, {TopLayer: verifymodels.LayerL1}, {TopLayer: verifymodels.LayerL1}}
	if !reflect.DeepEqual(fixture.verifyService.requests, expectedRequests) {
		t.Errorf("expected verify runs %+v, got %+v", expectedRequests, fixture.verifyService.requests)
	}
	if fixture.specService.getCalls != 1 || fixture.intentService.getCalls != 1 || fixture.profileService.profileCalls != 1 {
		t.Errorf("expected spec, intent and profile loaded once, got %d, %d and %d", fixture.specService.getCalls, fixture.intentService.getCalls, fixture.profileService.profileCalls)
	}
}

// fixLoopExpectTriesExhaustedReport checks the header, budget and attempts of the T15 blocked report.
func fixLoopExpectTriesExhaustedReport(t *testing.T, saved verifymodels.BlockedReport) {
	t.Helper()

	if saved.SchemaVersion != 1 || saved.Workflow != "x-scheduled-posts" || saved.SpecHash != fixLoopSpecHash || !saved.CreatedAt.Equal(testutil.FixedTime) {
		t.Errorf("unexpected header %+v", saved)
	}
	if saved.StopReason != verifymodels.BlockedStopTriesExhausted || saved.Reason != "3 of 3 tries used; node draft still fails L1" {
		t.Errorf("unexpected stop %q / %q", saved.StopReason, saved.Reason)
	}
	if saved.NodeID != "draft" || saved.Layer != verifymodels.LayerL1 || saved.Assertion != fixLoopDraftAssertion || saved.Message != "got 301 characters" {
		t.Errorf("expected the newest failure of draft, got %q %q %q %q", saved.NodeID, saved.Layer, saved.Assertion, saved.Message)
	}
	if saved.TriesUsed != 3 || saved.MaxTries != 3 || saved.TokensUsed != 3*fixLoopTokensPerTry || saved.TokenBudget != 200000 {
		t.Errorf("unexpected budget %d/%d tries, %d/%d tokens", saved.TriesUsed, saved.MaxTries, saved.TokensUsed, saved.TokenBudget)
	}
	if saved.LastVerifyReportPath != "reports/verify-2026-11-28T09-00-4.json" {
		t.Errorf("unexpected last verify report %q", saved.LastVerifyReportPath)
	}
	if !reflect.DeepEqual(fixLoopAttemptOutcomes(saved.Attempts), []string{"still_failing", "still_failing", "still_failing"}) {
		t.Fatalf("expected three still_failing attempts, got %v", fixLoopAttemptOutcomes(saved.Attempts))
	}
	if saved.Attempts[0].BodyHashBefore != verify.FixBodyHash(fixLoopStartBody, fixLoopStartPrompt) {
		t.Errorf("expected try 1 to start from the stub body's hash, got %q", saved.Attempts[0].BodyHashBefore)
	}
	for index, attempt := range saved.Attempts {
		version := fmt.Sprint(index + 1)
		expectedReportPath := fmt.Sprintf("reports/verify-2026-11-28T09-00-%d.json", index+2)
		if attempt.Number != index+1 || attempt.NodeID != "draft" || attempt.Layer != verifymodels.LayerL1 || attempt.Assertion != fixLoopDraftAssertion {
			t.Errorf("unexpected attempt %d header %+v", index+1, attempt)
		}
		if attempt.Tokens != fixLoopTokensPerTry || !strings.HasPrefix(attempt.RunID, "run-20261128T090000-") || len(attempt.RunID) != len("run-20261128T090000-0a1b2c") {
			t.Errorf("unexpected attempt %d tokens %d or run id %q", index+1, attempt.Tokens, attempt.RunID)
		}
		if attempt.BodyHashAfter != verify.FixBodyHash(fixLoopDraftBody(version), fixLoopFixedPrompt) || attempt.VerifyReportPath != expectedReportPath {
			t.Errorf("unexpected attempt %d hash %q or report %q", index+1, attempt.BodyHashAfter, attempt.VerifyReportPath)
		}
		if !reflect.DeepEqual(attempt.Diff.Files, []string{"prompts/draft.md", "src/nodes/draft/body.ts"}) || attempt.Diff.LinesAdded == 0 {
			t.Errorf("unexpected attempt %d diff %+v", index+1, attempt.Diff)
		}
	}
	if saved.Attempts[0].RunID == saved.Attempts[1].RunID {
		t.Errorf("expected a new run id per try, got %q twice", saved.Attempts[0].RunID)
	}
	for index := 1; index < len(saved.Attempts); index++ {
		if saved.Attempts[index].BodyHashBefore != saved.Attempts[index-1].BodyHashAfter {
			t.Errorf("expected try %d to start from try %d's body (marker dropped), got %q and %q", index+1, index,
				saved.Attempts[index].BodyHashBefore, saved.Attempts[index-1].BodyHashAfter)
		}
	}
}

// T16 (R18; spec E15): after a try that used 199500 of 200000 tokens, the loop stops before the next try.
func TestRunFixLoopStopsWhenTheTokenBudgetIsSpent(t *testing.T) {
	fixture := newFixLoopFixture(t)
	fixture.queueVerify(
		fixLoopDraftFailAnswer(fixLoopFirstReportPath, fixLoopDraftMessage),
		fixLoopDraftFailAnswer("reports/verify-2026-11-28T09-00-2.json", fixLoopDraftMessage),
	)
	expensiveAnswer := fixLoopDraftAnswer(t, "1")
	expensiveAnswer.inputTokens = 199000
	expensiveAnswer.outputTokens = 500
	fixture.queueBuilder(expensiveAnswer)

	outcome, err := fixture.run(requests.VerifyRequest{}, verify.UseConfiguredFixTries)

	_ = fixLoopExpectBudgetExhausted(t, err, verifymodels.BlockedStopTokenBudgetExhausted)
	if outcome.Blocked == nil {
		t.Fatalf("expected a blocked report")
	}
	if outcome.Blocked.Reason != "199500 of 200000 tokens used; node draft still fails L1" {
		t.Errorf("unexpected reason %q", outcome.Blocked.Reason)
	}
	if len(fixture.coreAdapter.requests) != 1 || len(outcome.Blocked.Attempts) != 1 || outcome.TokensUsed != 199500 {
		t.Fatalf("expected one try and 199500 tokens, got %d runs, %d attempts, %d tokens", len(fixture.coreAdapter.requests), len(outcome.Blocked.Attempts), outcome.TokensUsed)
	}
	if fixture.coreAdapter.requests[0].TokenBudget != 200000 {
		t.Errorf("expected the first try's budget to be 200000, got %d", fixture.coreAdapter.requests[0].TokenBudget)
	}
}

// T17 (R14; spec E08, E09): an answer equal to the starting body, or to an earlier try's body, is not written,
// verify is not re-run, and the loop stops with repeated_fix.
func TestRunFixLoopStopsOnARepeatedFix(t *testing.T) {
	t.Run("starting body", func(t *testing.T) {
		fixture := newFixLoopFixture(t)
		fixture.queueVerify(fixLoopDraftFailAnswer(fixLoopFirstReportPath, fixLoopDraftMessage))
		fixture.queueBuilder(fixLoopAnswer(t, "draft", fixLoopStartBody, fixLoopStartPrompt))

		outcome, err := fixture.run(requests.VerifyRequest{}, verify.UseConfiguredFixTries)

		_ = fixLoopExpectBudgetExhausted(t, err, verifymodels.BlockedStopRepeatedFix)
		expectedMessage := `verification is blocked: the builder repeated an earlier fix for node "draft" (report: ` + fixLoopBlockedPath + `)`
		if err.Error() != expectedMessage {
			t.Errorf("expected %q, got %q", expectedMessage, err.Error())
		}
		if outcome.Blocked == nil || outcome.Blocked.Reason != "the builder repeated an earlier body for node draft" {
			t.Fatalf("unexpected blocked report %+v", outcome.Blocked)
		}
		if !reflect.DeepEqual(fixLoopAttemptOutcomes(outcome.Blocked.Attempts), []string{"repeated_fix"}) || outcome.Blocked.Attempts[0].BodyHashAfter != "" {
			t.Errorf("expected one repeated_fix attempt with no hash after, got %+v", outcome.Blocked.Attempts)
		}
		if len(fixture.projectStore.writtenPaths) != 0 || len(fixture.verifyService.requests) != 1 {
			t.Errorf("expected nothing written and no re-run, got writes %v and %d verify runs", fixture.projectStore.writtenPaths, len(fixture.verifyService.requests))
		}
		if fixture.projectFile("src/nodes/draft/body.ts") != fixLoopStartBody {
			t.Errorf("expected the starting body kept")
		}
	})

	t.Run("earlier try's body", func(t *testing.T) {
		fixture := newFixLoopFixture(t)
		fixture.queueVerify(
			fixLoopDraftFailAnswer(fixLoopFirstReportPath, fixLoopDraftMessage),
			fixLoopDraftFailAnswer("reports/verify-2026-11-28T09-00-2.json", fixLoopDraftMessage),
		)
		fixture.queueBuilder(fixLoopDraftAnswer(t, "1"), fixLoopDraftAnswer(t, "1"))

		outcome, err := fixture.run(requests.VerifyRequest{}, verify.UseConfiguredFixTries)

		_ = fixLoopExpectBudgetExhausted(t, err, verifymodels.BlockedStopRepeatedFix)
		if outcome.Blocked == nil || !reflect.DeepEqual(fixLoopAttemptOutcomes(outcome.Blocked.Attempts), []string{"still_failing", "repeated_fix"}) {
			t.Fatalf("expected still_failing then repeated_fix, got %+v", outcome.Blocked)
		}
		if len(fixture.projectStore.writtenPaths) != 2 || len(fixture.verifyService.requests) != 2 {
			t.Errorf("expected only try 1 written and re-run, got writes %v and %d verify runs", fixture.projectStore.writtenPaths, len(fixture.verifyService.requests))
		}
	})
}

// T18 (R11; spec E14): an answer for the wrong node counts as invalid_answer, writes nothing, and the next prompt
// carries the problem and the earlier try's outcome.
func TestRunFixLoopCountsAnInvalidAnswerAndPassesTheProblemOn(t *testing.T) {
	fixture := newFixLoopFixture(t)
	fixture.queueVerify(
		fixLoopDraftFailAnswer(fixLoopFirstReportPath, fixLoopDraftMessage),
		fixLoopPassAnswer("reports/verify-2026-11-28T09-00-2.json", false),
		fixLoopPassAnswer("reports/verify-2026-11-28T09-00-3.json", true),
	)
	fixture.queueBuilder(fixLoopAnswer(t, "guard", fixLoopDraftBody("1"), fixLoopFixedPrompt), fixLoopDraftAnswer(t, "1"))
	spec := fixture.specService.spec
	problem := `node_id must be "draft", got "guard"`

	outcome, err := fixture.run(requests.VerifyRequest{}, verify.UseConfiguredFixTries)

	if err != nil {
		t.Fatalf("expected the second try to repair draft, got %v", err)
	}
	if outcome.TriesUsed != 2 || outcome.TokensUsed != 2*fixLoopTokensPerTry {
		t.Errorf("expected 2 tries and %d tokens, got %d and %d", 2*fixLoopTokensPerTry, outcome.TriesUsed, outcome.TokensUsed)
	}
	if len(fixture.coreAdapter.requests) != 2 {
		t.Fatalf("expected two builder runs, got %d", len(fixture.coreAdapter.requests))
	}
	expectedSecondPrompt := build.BuildNodePrompt(types.NodePromptInput{
		Node: fixLoopSpecNode(t, spec, "draft"), Spec: spec, Intent: fixture.intentService.intent,
		CurrentBody: fixLoopStartBody, CurrentPrompt: fixLoopStartPrompt,
		EarlierFailures: append(fixLoopDraftEvidence(fixLoopDraftMessage), sharedmodels.CheckFailure{Assertion: "earlier try 1", Message: "invalid_answer"}),
		AnswerProblem:   problem,
	})
	if fixture.coreAdapter.requests[1].Prompt != expectedSecondPrompt {
		t.Errorf("expected the second prompt\n%s\ngot\n%s", expectedSecondPrompt, fixture.coreAdapter.requests[1].Prompt)
	}
	if !strings.Contains(fixture.coreAdapter.requests[1].Prompt, fixLoopAnswerProblemBlock+problem) {
		t.Errorf("expected the answer problem quoted in the second prompt")
	}
	expectedRequests := []requests.VerifyRequest{{}, {TopLayer: verifymodels.LayerL1}, {}}
	if !reflect.DeepEqual(fixture.verifyService.requests, expectedRequests) {
		t.Errorf("expected no re-run after the invalid answer, got %+v", fixture.verifyService.requests)
	}
	if !reflect.DeepEqual(fixture.projectStore.writtenPaths, []string{"prompts/draft.md", "src/nodes/draft/body.ts"}) {
		t.Errorf("expected only the valid answer written, got %v", fixture.projectStore.writtenPaths)
	}
}

// T19 (R12; spec E13): a builder stop on max_turns or budget counts the try with its outcome and tokens and writes
// nothing.
func TestRunFixLoopCountsBuilderTurnAndBudgetStops(t *testing.T) {
	testCases := []struct {
		name            string
		stopReason      string
		expectedOutcome string
	}{
		{name: "max turns", stopReason: coreadapters.StopReasonMaxTurns, expectedOutcome: verifymodels.FixOutcomeBuilderTurnLimit},
		{name: "budget", stopReason: coreadapters.StopReasonBudget, expectedOutcome: verifymodels.FixOutcomeBuilderBudget},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newFixLoopFixture(t)
			fixture.queueVerify(fixLoopDraftFailAnswer(fixLoopFirstReportPath, fixLoopDraftMessage))
			fixture.queueBuilder(fixLoopCoreAnswer{stopReason: testCase.stopReason, inputTokens: 100, outputTokens: 50})

			outcome, err := fixture.run(requests.VerifyRequest{}, 1)

			_ = fixLoopExpectBudgetExhausted(t, err, verifymodels.BlockedStopTriesExhausted)
			if outcome.Blocked == nil || !reflect.DeepEqual(fixLoopAttemptOutcomes(outcome.Blocked.Attempts), []string{testCase.expectedOutcome}) {
				t.Fatalf("expected one %s attempt, got %+v", testCase.expectedOutcome, outcome.Blocked)
			}
			if outcome.Blocked.Attempts[0].Tokens != 150 || outcome.TokensUsed != 150 || outcome.Blocked.Attempts[0].BodyHashAfter != "" {
				t.Errorf("expected 150 tokens counted and nothing written, got %+v", outcome.Blocked.Attempts[0])
			}
			if len(fixture.projectStore.writtenPaths) != 0 || len(fixture.verifyService.requests) != 1 {
				t.Errorf("expected nothing written and no re-run, got %v and %d", fixture.projectStore.writtenPaths, len(fixture.verifyService.requests))
			}
		})
	}
}

// T20 (R04, R10, R13; spec E10, E12; edge case E09): builder and verify infrastructure errors are retried without
// using a try, within the shared limit of 2; tokens of an error stop still count, a failed call adds 0.
func TestRunFixLoopRetriesInfrastructureErrorsWithoutUsingTries(t *testing.T) {
	t.Run("builder errors", func(t *testing.T) {
		fixture := newFixLoopFixture(t)
		fixture.queueVerify(
			fixLoopDraftFailAnswer(fixLoopFirstReportPath, fixLoopDraftMessage),
			fixLoopPassAnswer("reports/verify-2026-11-28T09-00-2.json", false),
			fixLoopPassAnswer("reports/verify-2026-11-28T09-00-3.json", true),
		)
		fixture.queueBuilder(
			fixLoopCoreAnswer{err: sharederrors.NewErrCoreUpstream("overloaded")},
			fixLoopCoreAnswer{stopReason: coreadapters.StopReasonError, inputTokens: 150, outputTokens: 50},
			fixLoopDraftAnswer(t, "1"),
		)

		outcome, err := fixture.run(requests.VerifyRequest{}, verify.UseConfiguredFixTries)

		if err != nil {
			t.Fatalf("expected the third builder call to repair draft, got %v", err)
		}
		if outcome.TriesUsed != 1 || len(fixture.coreAdapter.requests) != 3 {
			t.Errorf("expected 1 try over 3 builder calls, got %d tries and %d calls", outcome.TriesUsed, len(fixture.coreAdapter.requests))
		}
		if outcome.TokensUsed != 200+fixLoopTokensPerTry {
			t.Errorf("expected %d tokens, got %d", 200+fixLoopTokensPerTry, outcome.TokensUsed)
		}
	})

	t.Run("verify re-run error", func(t *testing.T) {
		fixture := newFixLoopFixture(t)
		fixture.queueVerify(
			fixLoopDraftFailAnswer(fixLoopFirstReportPath, fixLoopDraftMessage),
			fixLoopInfraAnswer("reports/verify-2026-11-28T09-00-2.json"),
			fixLoopPassAnswer("reports/verify-2026-11-28T09-00-3.json", false),
			fixLoopPassAnswer("reports/verify-2026-11-28T09-00-4.json", true),
		)
		fixture.queueBuilder(fixLoopDraftAnswer(t, "1"))

		outcome, err := fixture.run(requests.VerifyRequest{}, verify.UseConfiguredFixTries)

		if err != nil {
			t.Fatalf("expected the repeated re-run to pass, got %v", err)
		}
		expectedRequests := []requests.VerifyRequest{{}, {TopLayer: verifymodels.LayerL1}, {TopLayer: verifymodels.LayerL1}, {}}
		if outcome.TriesUsed != 1 || !reflect.DeepEqual(fixture.verifyService.requests, expectedRequests) {
			t.Errorf("expected 1 try and runs %+v, got %d and %+v", expectedRequests, outcome.TriesUsed, fixture.verifyService.requests)
		}
	})

	t.Run("first verify error", func(t *testing.T) {
		fixture := newFixLoopFixture(t)
		fixture.queueVerify(
			fixLoopInfraAnswer(fixLoopFirstReportPath),
			fixLoopDraftFailAnswer("reports/verify-2026-11-28T09-00-2.json", fixLoopDraftMessage),
			fixLoopPassAnswer("reports/verify-2026-11-28T09-00-3.json", false),
			fixLoopPassAnswer("reports/verify-2026-11-28T09-00-4.json", true),
		)
		fixture.queueBuilder(fixLoopDraftAnswer(t, "1"))

		outcome, err := fixture.run(requests.VerifyRequest{}, verify.UseConfiguredFixTries)

		if err != nil {
			t.Fatalf("expected success, got %v", err)
		}
		expectedRequests := []requests.VerifyRequest{{}, {}, {TopLayer: verifymodels.LayerL1}, {}}
		if outcome.TriesUsed != 1 || !reflect.DeepEqual(fixture.verifyService.requests, expectedRequests) {
			t.Errorf("expected 1 try and runs %+v, got %d and %+v", expectedRequests, outcome.TriesUsed, fixture.verifyService.requests)
		}
	})
}

// T21 (R04, R13; spec E11): once the shared limit is spent, a builder failure is ErrFixBuilderUnavailable (exit 9)
// keeping the cause, and a verify failure is ErrVerificationInfrastructure unchanged; no blocked report either way.
func TestRunFixLoopReturnsInfrastructureErrorsWhenTheRetryLimitIsSpent(t *testing.T) {
	t.Run("builder three times", func(t *testing.T) {
		fixture := newFixLoopFixture(t)
		fixture.queueVerify(fixLoopDraftFailAnswer(fixLoopFirstReportPath, fixLoopDraftMessage))
		upstreamError := sharederrors.NewErrCoreUpstream("overloaded")
		fixture.queueBuilder(fixLoopCoreAnswer{err: upstreamError}, fixLoopCoreAnswer{err: upstreamError}, fixLoopCoreAnswer{err: upstreamError})

		outcome, err := fixture.run(requests.VerifyRequest{}, verify.UseConfiguredFixTries)

		var builderUnavailable *verifyerrors.ErrFixBuilderUnavailable
		if !errors.As(err, &builderUnavailable) || builderUnavailable.NodeID != "draft" {
			t.Fatalf("expected ErrFixBuilderUnavailable for draft, got %v", err)
		}
		if !errors.Is(err, upstreamError) || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeDependencyUnavailable {
			t.Errorf("expected the cause kept and exit 9, got %v (exit %d)", err, sharederrors.ExitCodeFor(err))
		}
		if len(fixture.coreAdapter.requests) != 3 || outcome.TriesUsed != 0 || outcome.Blocked != nil {
			t.Errorf("expected 3 calls, 0 tries and no blocked report, got %d, %d, %+v", len(fixture.coreAdapter.requests), outcome.TriesUsed, outcome.Blocked)
		}
		if len(fixture.projectStore.writtenPaths) != 0 || fixture.projectFile("src/nodes/draft/body.ts") != fixLoopStartBody {
			t.Errorf("expected the body unchanged")
		}
		fixture.expectNoBlockedReport()
	})

	t.Run("verify three times", func(t *testing.T) {
		fixture := newFixLoopFixture(t)
		lastInfra := fixLoopInfraAnswer("reports/verify-2026-11-28T09-00-3.json")
		fixture.queueVerify(fixLoopInfraAnswer(fixLoopFirstReportPath), fixLoopInfraAnswer("reports/verify-2026-11-28T09-00-2.json"), lastInfra)

		outcome, err := fixture.run(requests.VerifyRequest{}, verify.UseConfiguredFixTries)

		if !errors.Is(err, lastInfra.err) || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeDependencyUnavailable {
			t.Fatalf("expected the last ErrVerificationInfrastructure unchanged, got %v", err)
		}
		if !reflect.DeepEqual(outcome.Verify, lastInfra.outcome) || len(fixture.verifyService.requests) != 3 || len(fixture.coreAdapter.requests) != 0 {
			t.Errorf("expected the last outcome after 3 runs and no builder, got %d runs and %d builder calls", len(fixture.verifyService.requests), len(fixture.coreAdapter.requests))
		}
		fixture.expectNoBlockedReport()
	})

	t.Run("limit shared by verify and builder", func(t *testing.T) {
		fixture := newFixLoopFixture(t)
		fixture.queueVerify(fixLoopInfraAnswer(fixLoopFirstReportPath), fixLoopDraftFailAnswer("reports/verify-2026-11-28T09-00-2.json", fixLoopDraftMessage))
		upstreamError := sharederrors.NewErrCoreUpstream("overloaded")
		fixture.queueBuilder(fixLoopCoreAnswer{err: upstreamError}, fixLoopCoreAnswer{err: upstreamError})

		_, err := fixture.run(requests.VerifyRequest{}, verify.UseConfiguredFixTries)

		var builderUnavailable *verifyerrors.ErrFixBuilderUnavailable
		if !errors.As(err, &builderUnavailable) {
			t.Fatalf("expected ErrFixBuilderUnavailable after 1 verify and 1 builder retry, got %v", err)
		}
		if len(fixture.coreAdapter.requests) != 2 || len(fixture.verifyService.requests) != 2 {
			t.Errorf("expected 2 builder calls and 2 verify runs, got %d and %d", len(fixture.coreAdapter.requests), len(fixture.verifyService.requests))
		}
		fixture.expectNoBlockedReport()
	})
}

// T22 (R16; spec E20; edge case E28): fixing draft makes L1 pass and L2 fail, so try 1 is moved_on and try 2
// targets the L2 node with the newest report.
func TestRunFixLoopMovesOnToTheNextFailingLayer(t *testing.T) {
	fixture := newFixLoopFixture(t)
	fixture.queueVerify(
		fixLoopDraftFailAnswer(fixLoopFirstReportPath, fixLoopDraftMessage),
		fixLoopPassAnswer("reports/verify-2026-11-28T09-00-2.json", false),
		fixLoopEdgeFailAnswer("reports/verify-2026-11-28T09-00-3.json", "guard", "approve", "guard"),
		fixLoopEdgeFailAnswer("reports/verify-2026-11-28T09-00-4.json", "guard", "approve", "guard"),
	)
	fixture.queueBuilder(fixLoopDraftAnswer(t, "1"), fixLoopAnswer(t, "guard", "export const guard = 2;\n", ""))

	outcome, err := fixture.run(requests.VerifyRequest{}, 2)

	_ = fixLoopExpectBudgetExhausted(t, err, verifymodels.BlockedStopTriesExhausted)
	if outcome.Blocked == nil || !reflect.DeepEqual(fixLoopAttemptOutcomes(outcome.Blocked.Attempts), []string{"moved_on", "still_failing"}) {
		t.Fatalf("expected moved_on then still_failing, got %+v", outcome.Blocked)
	}
	firstAttempt := outcome.Blocked.Attempts[0]
	secondAttempt := outcome.Blocked.Attempts[1]
	if firstAttempt.NodeID != "draft" || firstAttempt.Layer != verifymodels.LayerL1 || firstAttempt.VerifyReportPath != "reports/verify-2026-11-28T09-00-3.json" {
		t.Errorf("unexpected first attempt %+v", firstAttempt)
	}
	if secondAttempt.NodeID != "guard" || secondAttempt.Layer != verifymodels.LayerL2 || secondAttempt.VerifyReportPath != "reports/verify-2026-11-28T09-00-4.json" {
		t.Errorf("unexpected second attempt %+v", secondAttempt)
	}
	if outcome.Blocked.Reason != "2 of 2 tries used; node guard still fails L2" || outcome.Blocked.NodeID != "guard" {
		t.Errorf("unexpected blocked reason %q", outcome.Blocked.Reason)
	}
	if len(fixture.coreAdapter.requests) != 2 {
		t.Fatalf("expected two builder runs, got %d", len(fixture.coreAdapter.requests))
	}
	if !reflect.DeepEqual(fixture.coreAdapter.requests[1].WriteAllowlist, []string{"src/nodes/guard/body.ts"}) {
		t.Errorf("expected try 2 to write guard only, got %v", fixture.coreAdapter.requests[1].WriteAllowlist)
	}
	expectedRequests := []requests.VerifyRequest{{}, {TopLayer: verifymodels.LayerL1}, {}, {TopLayer: verifymodels.LayerL2}}
	if !reflect.DeepEqual(fixture.verifyService.requests, expectedRequests) {
		t.Errorf("expected runs %+v, got %+v", expectedRequests, fixture.verifyService.requests)
	}
}

// T23 (R07, R19; spec E16, E18): an L0 failure, or an L4 criterion only bodiless nodes cover, blocks at once with
// not_fixable and 0 attempts.
func TestRunFixLoopBlocksAtOnceWhenNothingIsFixable(t *testing.T) {
	lintReport := fixLoopReport(verifymodels.VerdictFail, map[string]verifymodels.LayerResult{
		verifymodels.LayerL0: {Status: sharedmodels.CheckStatusFail, Failures: []sharedmodels.CheckFailure{{Assertion: "lint E012", Message: "edge to unknown node"}}},
	})
	criterionReport := fixLoopReport(verifymodels.VerdictFail, fixTargetPassLayers(map[string]verifymodels.LayerResult{
		verifymodels.LayerL4: {Status: sharedmodels.CheckStatusFail, Criteria: []verifymodels.CriterionResult{{ID: "SC1", Status: sharedmodels.CheckStatusFail, Note: "2 rows not posted"}}},
	}))
	testCases := []struct {
		name            string
		report          *verifymodels.VerifyReport
		failedLayer     string
		expectedReason  string
		expectedMessage string
	}{
		{
			name: "L0 lint", report: lintReport, failedLayer: verifymodels.LayerL0,
			expectedReason:  "L0 lint failed; ask Forge in the chat to fix the design, the builder cannot",
			expectedMessage: "verification is blocked: L0 failed and the builder cannot fix it (report: " + fixLoopBlockedPath + ")",
		},
		{
			name: "L4 criterion without a body node", report: criterionReport, failedLayer: verifymodels.LayerL4,
			expectedReason:  "criterion SC1 failed and no node with a body covers it",
			expectedMessage: "verification is blocked: L4 failed and the builder cannot fix it (report: " + fixLoopBlockedPath + ")",
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newFixLoopFixture(t)
			fixture.queueVerify(fixLoopVerifyAnswer{
				outcome: types.VerifyOutcome{Report: testCase.report, ReportPath: fixLoopFirstReportPath},
				err:     verifyerrors.NewErrVerificationFailed(fixLoopFirstReportPath, []string{testCase.failedLayer}),
			})

			outcome, err := fixture.run(requests.VerifyRequest{}, verify.UseConfiguredFixTries)

			_ = fixLoopExpectBudgetExhausted(t, err, verifymodels.BlockedStopNotFixable)
			if err.Error() != testCase.expectedMessage {
				t.Errorf("expected %q, got %q", testCase.expectedMessage, err.Error())
			}
			if outcome.Blocked == nil || outcome.Blocked.Reason != testCase.expectedReason || outcome.Blocked.Layer != testCase.failedLayer {
				t.Fatalf("unexpected blocked report %+v", outcome.Blocked)
			}
			if len(outcome.Blocked.Attempts) != 0 || outcome.TriesUsed != 0 || len(fixture.coreAdapter.requests) != 0 {
				t.Errorf("expected 0 attempts and no builder run, got %d attempts and %d runs", len(outcome.Blocked.Attempts), len(fixture.coreAdapter.requests))
			}
			if outcome.Blocked.LastVerifyReportPath != fixLoopFirstReportPath {
				t.Errorf("expected the last verify report path, got %q", outcome.Blocked.LastVerifyReportPath)
			}
		})
	}
}

// T24 (R20; spec E07, E24): a blocked full run appends one fix_loop_blocked audit entry and never calls BlockPhase;
// a blocked partial run appends nothing.
func TestRunFixLoopAuditsTheBlockOnlyForFullRuns(t *testing.T) {
	t.Run("full run", func(t *testing.T) {
		fixture := newFixLoopFixture(t)
		fixture.queueVerify(
			fixLoopDraftFailAnswer(fixLoopFirstReportPath, fixLoopDraftMessage),
			fixLoopDraftFailAnswer("reports/verify-2026-11-28T09-00-2.json", fixLoopDraftMessage),
		)
		fixture.queueBuilder(fixLoopDraftAnswer(t, "1"))

		_, err := fixture.run(requests.VerifyRequest{}, 1)

		_ = fixLoopExpectBudgetExhausted(t, err, verifymodels.BlockedStopTriesExhausted)
		if len(fixture.phaseService.auditEntries) != 1 {
			t.Fatalf("expected one audit entry, got %+v", fixture.phaseService.auditEntries)
		}
		entry := fixture.phaseService.auditEntries[0]
		if entry.Kind != "fix_loop_blocked" || entry.Subject != "verify" || entry.By != "forge" || entry.Detail != "fix budget spent: see "+fixLoopBlockedPath {
			t.Errorf("unexpected audit entry %+v", entry)
		}
		if fixture.phaseService.blockCalls != 0 {
			t.Errorf("expected no BlockPhase call, got %d", fixture.phaseService.blockCalls)
		}
	})

	t.Run("partial run", func(t *testing.T) {
		fixture := newFixLoopFixture(t)
		fixture.queueVerify(
			fixLoopDraftFailAnswer(fixLoopFirstReportPath, fixLoopDraftMessage),
			fixLoopDraftFailAnswer("reports/verify-2026-11-28T09-00-2.json", fixLoopDraftMessage),
		)
		fixture.queueBuilder(fixLoopDraftAnswer(t, "1"))

		outcome, err := fixture.run(requests.VerifyRequest{TopLayer: verifymodels.LayerL1}, 1)

		_ = fixLoopExpectBudgetExhausted(t, err, verifymodels.BlockedStopTriesExhausted)
		if outcome.BlockedReportPath != fixLoopBlockedPath {
			t.Errorf("expected the blocked report saved, got %q", outcome.BlockedReportPath)
		}
		fixture.savedBlockedReport(fixLoopBlockedPath)
		if len(fixture.phaseService.auditEntries) != 0 || fixture.phaseService.blockCalls != 0 {
			t.Errorf("expected no audit and no BlockPhase, got %+v and %d", fixture.phaseService.auditEntries, fixture.phaseService.blockCalls)
		}
	})
}

// T25 (R21; spec E23): a failed save is ErrSavingBlockedReport (exit 1) with the cause and no audit; an AppendAudit
// error after the save comes back unchanged and the report stays.
func TestRunFixLoopReturnsSaveAndPhaseErrors(t *testing.T) {
	t.Run("save fails", func(t *testing.T) {
		fixture := newFixLoopFixture(t)
		fixture.forgeStore = testutil.FailingFileStore{}
		fixture.queueVerify(
			fixLoopDraftFailAnswer(fixLoopFirstReportPath, fixLoopDraftMessage),
			fixLoopDraftFailAnswer("reports/verify-2026-11-28T09-00-2.json", fixLoopDraftMessage),
		)
		fixture.queueBuilder(fixLoopDraftAnswer(t, "1"))

		_, err := fixture.run(requests.VerifyRequest{}, 1)

		var savingError *verifyerrors.ErrSavingBlockedReport
		if !errors.As(err, &savingError) || !errors.Is(err, testutil.ErrDiskFull) {
			t.Fatalf("expected ErrSavingBlockedReport keeping disk full, got %v", err)
		}
		if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
			t.Errorf("expected exit 1, got %d", sharederrors.ExitCodeFor(err))
		}
		if len(fixture.phaseService.auditEntries) != 0 {
			t.Errorf("expected no audit entry, got %+v", fixture.phaseService.auditEntries)
		}
	})

	t.Run("audit fails", func(t *testing.T) {
		fixture := newFixLoopFixture(t)
		auditError := errors.New("audit log is read-only")
		fixture.phaseService.appendError = auditError
		fixture.queueVerify(
			fixLoopDraftFailAnswer(fixLoopFirstReportPath, fixLoopDraftMessage),
			fixLoopDraftFailAnswer("reports/verify-2026-11-28T09-00-2.json", fixLoopDraftMessage),
		)
		fixture.queueBuilder(fixLoopDraftAnswer(t, "1"))

		_, err := fixture.run(requests.VerifyRequest{}, 1)

		if !errors.Is(err, auditError) {
			t.Fatalf("expected the audit error unchanged, got %v", err)
		}
		fixture.savedBlockedReport(fixLoopBlockedPath)
		fixLoopExpectErrorLogged(t, fixture)
	})
}

// T26 (R22; spec E25): a cancel during the builder run, or an aborted builder stop, is ErrVerificationCancelled
// (exit 10) wrapping context.Canceled, with no retry and no blocked report.
func TestRunFixLoopStopsWhenCancelled(t *testing.T) {
	testCases := []struct {
		name   string
		answer fixLoopCoreAnswer
	}{
		{name: "context cancelled during the builder run", answer: fixLoopCoreAnswer{cancelFirst: true}},
		{name: "builder aborted", answer: fixLoopCoreAnswer{stopReason: coreadapters.StopReasonAborted}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newFixLoopFixture(t)
			fixture.queueVerify(fixLoopDraftFailAnswer(fixLoopFirstReportPath, fixLoopDraftMessage))
			fixture.queueBuilder(testCase.answer)

			outcome, err := fixture.run(requests.VerifyRequest{}, verify.UseConfiguredFixTries)

			var cancelled *verifyerrors.ErrVerificationCancelled
			if !errors.As(err, &cancelled) || !errors.Is(err, context.Canceled) {
				t.Fatalf("expected ErrVerificationCancelled wrapping context.Canceled, got %v", err)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeCancelled {
				t.Errorf("expected exit 10, got %d", sharederrors.ExitCodeFor(err))
			}
			if len(fixture.coreAdapter.requests) != 1 || len(fixture.verifyService.requests) != 1 || outcome.Blocked != nil {
				t.Errorf("expected no retry, no re-run and no blocked report, got %d builder runs and %d verify runs", len(fixture.coreAdapter.requests), len(fixture.verifyService.requests))
			}
			fixture.expectNoBlockedReport()
		})
	}
}

// T27 (R23; spec E26; code note on PathsFor): writer and load errors come back unchanged. A refused path stops before
// the builder runs; a failed write is ErrSavingNodeBody; spec, intent, profile, system prompt and body read errors
// pass through.
func TestRunFixLoopReturnsWriterAndLoadErrorsUnchanged(t *testing.T) {
	loadError := errors.New("could not read the file")
	testCases := []struct {
		name              string
		arrange           func(fixture *fixLoopFixture)
		expectedExitCode  int
		expectSameError   bool
		expectedErrorType string
		builderMayRun     bool
	}{
		{name: "writer refuses the body path", arrange: func(fixture *fixLoopFixture) {
			fixture.profileService.profile.WriteAllowlist = []string{"prompts/**"}
		}, expectedExitCode: sharederrors.ExitCodeInvalidInput, expectedErrorType: "write_not_allowed"},
		{name: "writing the body fails", arrange: func(fixture *fixLoopFixture) {
			fixture.projectStore.writeError = testutil.ErrDiskFull
		}, expectedExitCode: sharederrors.ExitCodeInternalError, expectedErrorType: "saving_node_body", builderMayRun: true},
		{name: "reading the current body fails", arrange: func(fixture *fixLoopFixture) {
			fixture.projectStore.readError = testutil.ErrDiskFull
		}, expectedExitCode: sharederrors.ExitCodeInternalError, expectedErrorType: "loading_node_body"},
		{name: "reading the current prompt fails", arrange: func(fixture *fixLoopFixture) {
			fixture.projectStore.readError = testutil.ErrDiskFull
			fixture.projectStore.readErrorPath = "prompts/draft.md"
		}, expectedExitCode: sharederrors.ExitCodeInternalError, expectedErrorType: "loading_node_body"},
		{name: "spec load fails", arrange: func(fixture *fixLoopFixture) {
			fixture.specService.getError = loadError
		}, expectedExitCode: sharederrors.ExitCodeInternalError, expectSameError: true},
		{name: "spec hash fails", arrange: func(fixture *fixLoopFixture) {
			fixture.specService.hashError = loadError
		}, expectedExitCode: sharederrors.ExitCodeInternalError, expectSameError: true},
		{name: "intent load fails", arrange: func(fixture *fixLoopFixture) {
			fixture.intentService.getError = loadError
		}, expectedExitCode: sharederrors.ExitCodeInternalError, expectSameError: true},
		{name: "profile load fails", arrange: func(fixture *fixLoopFixture) {
			fixture.profileService.profileError = loadError
		}, expectedExitCode: sharederrors.ExitCodeInternalError, expectSameError: true},
		{name: "system prompt load fails", arrange: func(fixture *fixLoopFixture) {
			fixture.profileService.promptError = loadError
		}, expectedExitCode: sharederrors.ExitCodeInternalError, expectSameError: true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newFixLoopFixture(t)
			testCase.arrange(fixture)
			fixture.queueVerify(fixLoopDraftFailAnswer(fixLoopFirstReportPath, fixLoopDraftMessage))
			fixture.queueBuilder(fixLoopDraftAnswer(t, "1"))

			outcome, err := fixture.run(requests.VerifyRequest{}, verify.UseConfiguredFixTries)

			if err == nil {
				t.Fatalf("expected an error")
			}
			if testCase.expectSameError && !errors.Is(err, loadError) {
				t.Errorf("expected the load error unchanged, got %v", err)
			}
			fixLoopExpectErrorType(t, err, testCase.expectedErrorType)
			if sharederrors.ExitCodeFor(err) != testCase.expectedExitCode {
				t.Errorf("expected exit %d, got %d", testCase.expectedExitCode, sharederrors.ExitCodeFor(err))
			}
			if !testCase.builderMayRun && len(fixture.coreAdapter.requests) != 0 {
				t.Errorf("expected no builder run, got %d", len(fixture.coreAdapter.requests))
			}
			if outcome.Blocked != nil || len(fixture.verifyService.requests) != 1 {
				t.Errorf("expected no blocked report and no re-run, got %+v and %d runs", outcome.Blocked, len(fixture.verifyService.requests))
			}
			fixture.expectNoBlockedReport()
			fixLoopExpectErrorLogged(t, fixture)
		})
	}
}

// fixLoopExpectErrorLogged fails the test unless the service logged at least one error line (it logs and returns).
func fixLoopExpectErrorLogged(t *testing.T, fixture *fixLoopFixture) {
	t.Helper()
	for _, logLine := range fixLoopLogLines(t, fixture.logOutput.String()) {
		if logLine["level"] == "ERROR" {
			return
		}
	}
	t.Errorf("expected an error log line, got\n%s", fixture.logOutput.String())
}

// fixLoopExpectErrorType checks the S46 error type named by expectedType ("" = no check).
func fixLoopExpectErrorType(t *testing.T, err error, expectedType string) {
	t.Helper()
	var writeNotAllowed *builderrors.ErrBuildWriteNotAllowed
	var savingNodeBody *builderrors.ErrSavingNodeBody
	var loadingNodeBody *builderrors.ErrLoadingNodeBody
	switch expectedType {
	case "write_not_allowed":
		if !errors.As(err, &writeNotAllowed) {
			t.Errorf("expected ErrBuildWriteNotAllowed, got %v", err)
		}
	case "saving_node_body":
		if !errors.As(err, &savingNodeBody) || !errors.Is(err, testutil.ErrDiskFull) {
			t.Errorf("expected ErrSavingNodeBody keeping disk full, got %v", err)
		}
	case "loading_node_body":
		if !errors.As(err, &loadingNodeBody) || !errors.Is(err, testutil.ErrDiskFull) {
			t.Errorf("expected ErrLoadingNodeBody keeping disk full, got %v", err)
		}
	}
}

// T28 (R28): one info line per try and one warn line on the block, and no body, prompt or failure message in the log.
func TestRunFixLoopLogsTriesWithoutPromptsOrBodies(t *testing.T) {
	fixture := newFixLoopFixture(t)
	fixLoopWriteProjectFile(t, fixture.projectStore.MemoryFileStore, "src/nodes/draft/body.ts", "export const body = \"SECRET-START-BODY\";\n")
	fixLoopWriteProjectFile(t, fixture.projectStore.MemoryFileStore, "prompts/draft.md", "SECRET-START-PROMPT\n")
	fixture.queueVerify(
		fixLoopDraftFailAnswer(fixLoopFirstReportPath, "SECRET-MESSAGE 1"),
		fixLoopDraftFailAnswer("reports/verify-2026-11-28T09-00-2.json", "SECRET-MESSAGE 2"),
		fixLoopDraftFailAnswer("reports/verify-2026-11-28T09-00-3.json", "SECRET-MESSAGE 3"),
		fixLoopDraftFailAnswer("reports/verify-2026-11-28T09-00-4.json", "SECRET-MESSAGE 4"),
	)
	for _, version := range []string{"1", "2", "3"} {
		fixture.queueBuilder(fixLoopAnswer(t, "draft", "export const body = \"SECRET-BODY-"+version+"\";\n", "SECRET-PROMPT-"+version+"\n"))
	}

	_, err := fixture.run(requests.VerifyRequest{}, verify.UseConfiguredFixTries)

	_ = fixLoopExpectBudgetExhausted(t, err, verifymodels.BlockedStopTriesExhausted)
	logLines := fixLoopLogLines(t, fixture.logOutput.String())
	tryLines := 0
	blockLines := 0
	for _, logLine := range logLines {
		if logLine["level"] == "INFO" && fixLoopLogHasValue(logLine, "still_failing") && fixLoopLogHasValue(logLine, "draft") {
			tryLines++
		}
		if logLine["level"] == "WARN" && fixLoopLogHasValue(logLine, "tries_exhausted") && fixLoopLogHasValue(logLine, fixLoopBlockedPath) {
			blockLines++
		}
	}
	if tryLines != 3 || blockLines != 1 {
		t.Errorf("expected 3 try lines and 1 warn line, got %d and %d in\n%s", tryLines, blockLines, fixture.logOutput.String())
	}
	if strings.Contains(fixture.logOutput.String(), "SECRET") {
		t.Errorf("expected no body, prompt or failure message in the log, got\n%s", fixture.logOutput.String())
	}
}

// fixLoopLogLines decodes every JSON log line.
func fixLoopLogLines(t *testing.T, logText string) []map[string]any {
	t.Helper()
	logLines := []map[string]any{}
	for _, line := range strings.Split(strings.TrimSpace(logText), "\n") {
		if line == "" {
			continue
		}
		logLine := map[string]any{}
		if err := json.Unmarshal([]byte(line), &logLine); err != nil {
			t.Fatalf("could not decode log line %q: %v", line, err)
		}
		logLines = append(logLines, logLine)
	}
	return logLines
}

// fixLoopLogHasValue says whether any attribute of the log line has the value, written as text.
func fixLoopLogHasValue(logLine map[string]any, wantedValue string) bool {
	for _, value := range logLine {
		if fmt.Sprint(value) == wantedValue {
			return true
		}
	}
	return false
}

// T29 (R29): VerifyUntilGreen runs the loop with the configured tries and returns the last report, the blocked
// report and the error.
func TestVerifyUntilGreenUsesTheConfiguredTries(t *testing.T) {
	t.Run("blocked", func(t *testing.T) {
		fixture := newFixLoopFixture(t)
		fixture.settings.Budget.MaxTries = 1
		lastAnswer := fixLoopDraftFailAnswer("reports/verify-2026-11-28T09-00-2.json", fixLoopDraftMessage)
		fixture.queueVerify(fixLoopDraftFailAnswer(fixLoopFirstReportPath, fixLoopDraftMessage), lastAnswer)
		fixture.queueBuilder(fixLoopDraftAnswer(t, "1"))

		report, blocked, err := fixture.newService().VerifyUntilGreen(fixture.ctx, requests.VerifyRequest{})

		_ = fixLoopExpectBudgetExhausted(t, err, verifymodels.BlockedStopTriesExhausted)
		if report != lastAnswer.outcome.Report {
			t.Errorf("expected the last verify report")
		}
		if blocked == nil || blocked.MaxTries != 1 || blocked.TriesUsed != 1 {
			t.Errorf("expected a blocked report with 1 of 1 tries, got %+v", blocked)
		}
		if len(fixture.coreAdapter.requests) != 1 {
			t.Errorf("expected exactly the configured 1 try, got %d", len(fixture.coreAdapter.requests))
		}
	})

	t.Run("passing", func(t *testing.T) {
		fixture := newFixLoopFixture(t)
		passAnswer := fixLoopPassAnswer(fixLoopFirstReportPath, true)
		fixture.queueVerify(passAnswer)

		report, blocked, err := fixture.newService().VerifyUntilGreen(fixture.ctx, requests.VerifyRequest{})

		if err != nil || blocked != nil || report != passAnswer.outcome.Report {
			t.Errorf("expected the passing report, no blocked report and no error, got %v, %+v, %v", report, blocked, err)
		}
	})
}

// T38 (R01, R25; edge case E03): a tries value other than 0…10 or UseConfiguredFixTries, or a request of the wrong
// shape, is ErrInvalidInput before any verify run.
func TestRunFixLoopRejectsABadTriesValueOrRequestBeforeVerifying(t *testing.T) {
	testCases := []struct {
		name           string
		verifyRequest  requests.VerifyRequest
		maxTries       int
		expectedField  string
		expectedReason string
	}{
		{name: "tries -2", maxTries: -2, expectedField: "fix-budget", expectedReason: "must be between 0 and 10"},
		{name: "tries 11", maxTries: 11, expectedField: "fix-budget", expectedReason: "must be between 0 and 10"},
		{name: "bad layer", verifyRequest: requests.VerifyRequest{TopLayer: "L9"}, maxTries: verify.UseConfiguredFixTries, expectedField: "layer", expectedReason: "must be one of L0, L1, L2, L3, L4"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newFixLoopFixture(t)

			_, err := fixture.run(testCase.verifyRequest, testCase.maxTries)

			var invalidInput *sharederrors.ErrInvalidInput
			if !errors.As(err, &invalidInput) || invalidInput.Field != testCase.expectedField || invalidInput.Reason != testCase.expectedReason {
				t.Fatalf("expected ErrInvalidInput %s %q, got %v", testCase.expectedField, testCase.expectedReason, err)
			}
			if len(fixture.verifyService.requests) != 0 {
				t.Errorf("expected no verify run, got %d", len(fixture.verifyService.requests))
			}
		})
	}
	if verify.UseConfiguredFixTries != -1 {
		t.Errorf("expected UseConfiguredFixTries to be -1, got %d", verify.UseConfiguredFixTries)
	}
}

// T41 (R03, R05; edge case E10): a failing run without a report comes back unchanged, with no builder run and no
// blocked report.
func TestRunFixLoopReturnsAFailWithoutAReportUnchanged(t *testing.T) {
	fixture := newFixLoopFixture(t)
	failWithoutReport := fixLoopVerifyAnswer{
		outcome: types.VerifyOutcome{ReportPath: fixLoopFirstReportPath},
		err:     verifyerrors.NewErrVerificationFailed(fixLoopFirstReportPath, []string{verifymodels.LayerL1}),
	}
	fixture.queueVerify(failWithoutReport)

	outcome, err := fixture.run(requests.VerifyRequest{}, verify.UseConfiguredFixTries)

	if !errors.Is(err, failWithoutReport.err) {
		t.Fatalf("expected the verify error unchanged, got %v", err)
	}
	if !reflect.DeepEqual(outcome.Verify, failWithoutReport.outcome) || outcome.Blocked != nil {
		t.Errorf("unexpected outcome %+v", outcome)
	}
	if len(fixture.coreAdapter.requests) != 0 {
		t.Errorf("expected no builder run, got %d", len(fixture.coreAdapter.requests))
	}
	fixture.expectNoBlockedReport()
}

// T42 (R06, R07; edge case E11): a fail verdict whose layers are all pass, warn or unknown names no target, so the
// loop blocks at once with not_fixable instead of looping.
func TestRunFixLoopBlocksWhenTheFailVerdictHasNoFailingLayer(t *testing.T) {
	report := fixLoopReport(verifymodels.VerdictFail, map[string]verifymodels.LayerResult{
		verifymodels.LayerL0: {Status: sharedmodels.CheckStatusPass, Rules: 14},
		verifymodels.LayerL1: {Status: sharedmodels.CheckStatusWarn},
		verifymodels.LayerL2: {Status: sharedmodels.CheckStatusUnknown},
	})
	fixture := newFixLoopFixture(t)
	fixture.queueVerify(fixLoopVerifyAnswer{
		outcome: types.VerifyOutcome{Report: report, ReportPath: fixLoopFirstReportPath},
		err:     verifyerrors.NewErrVerificationFailed(fixLoopFirstReportPath, []string{verifymodels.LayerL1}),
	})

	_, ok, reason := verify.PickFixTarget(report, fixture.specService.spec, fixture.intentService.intent)
	outcome, err := fixture.run(requests.VerifyRequest{}, verify.UseConfiguredFixTries)

	if ok || reason != "the report has no failing layer" {
		t.Errorf("expected no target with the no-failing-layer reason, got %v %q", ok, reason)
	}
	_ = fixLoopExpectBudgetExhausted(t, err, verifymodels.BlockedStopNotFixable)
	if outcome.Blocked == nil || outcome.Blocked.Reason != "the report has no failing layer" || len(outcome.Blocked.Attempts) != 0 {
		t.Errorf("unexpected blocked report %+v", outcome.Blocked)
	}
	if len(fixture.coreAdapter.requests) != 0 || len(fixture.verifyService.requests) != 1 {
		t.Errorf("expected no builder run and no re-run")
	}
}

// T45 (R11; edge case E21): an answer that is not JSON, is empty, or has an extra key is an invalid_answer try with
// the parse problem recorded and nothing written.
func TestRunFixLoopCountsEveryParseFailureAsAnInvalidAnswer(t *testing.T) {
	testCases := []struct {
		name   string
		output json.RawMessage
	}{
		{name: "not JSON", output: json.RawMessage("not json")},
		{name: "empty", output: nil},
		{name: "extra key", output: json.RawMessage(`{"node_id":"draft","body_ts":"x","prompt_md":"p","notes":"","extra":1}`)},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newFixLoopFixture(t)
			fixture.queueVerify(fixLoopDraftFailAnswer(fixLoopFirstReportPath, fixLoopDraftMessage))
			fixture.queueBuilder(fixLoopCoreAnswer{output: testCase.output, stopReason: coreadapters.StopReasonCompleted, inputTokens: 10, outputTokens: 5})

			outcome, err := fixture.run(requests.VerifyRequest{}, 1)

			_ = fixLoopExpectBudgetExhausted(t, err, verifymodels.BlockedStopTriesExhausted)
			if outcome.Blocked == nil || !reflect.DeepEqual(fixLoopAttemptOutcomes(outcome.Blocked.Attempts), []string{"invalid_answer"}) {
				t.Fatalf("expected one invalid_answer attempt, got %+v", outcome.Blocked)
			}
			attempt := outcome.Blocked.Attempts[0]
			if !strings.HasPrefix(attempt.Problem, "the answer is not the node_body JSON object: ") || attempt.BodyHashAfter != "" {
				t.Errorf("expected the decode problem recorded and no hash after, got %+v", attempt)
			}
			if len(fixture.projectStore.writtenPaths) != 0 || len(fixture.verifyService.requests) != 1 {
				t.Errorf("expected nothing written and no re-run")
			}
		})
	}
}

// T46 (R11; edge case E22): after two invalid answers the next prompt quotes only the latest problem, and after a
// valid answer the problem is cleared.
func TestRunFixLoopPassesOnlyTheLatestAnswerProblemAndClearsIt(t *testing.T) {
	fixture := newFixLoopFixture(t)
	fixture.queueVerify(
		fixLoopDraftFailAnswer(fixLoopFirstReportPath, fixLoopDraftMessage),
		fixLoopDraftFailAnswer("reports/verify-2026-11-28T09-00-2.json", fixLoopDraftMessage),
		fixLoopDraftFailAnswer("reports/verify-2026-11-28T09-00-3.json", fixLoopDraftMessage),
	)
	fixture.queueBuilder(
		fixLoopAnswer(t, "guard", fixLoopDraftBody("0"), fixLoopFixedPrompt),
		fixLoopAnswer(t, "draft", "", fixLoopFixedPrompt),
		fixLoopDraftAnswer(t, "1"),
		fixLoopDraftAnswer(t, "2"),
	)

	outcome, err := fixture.run(requests.VerifyRequest{}, 4)

	_ = fixLoopExpectBudgetExhausted(t, err, verifymodels.BlockedStopTriesExhausted)
	if len(fixture.coreAdapter.requests) != 4 {
		t.Fatalf("expected 4 builder runs, got %d", len(fixture.coreAdapter.requests))
	}
	prompts := []string{}
	for _, request := range fixture.coreAdapter.requests {
		prompts = append(prompts, request.Prompt)
	}
	if strings.Contains(prompts[0], fixLoopAnswerProblemBlock) {
		t.Errorf("expected no answer problem in the first prompt")
	}
	if !strings.Contains(prompts[1], fixLoopAnswerProblemBlock+`node_id must be "draft", got "guard"`) {
		t.Errorf("expected the first problem in the second prompt")
	}
	if !strings.Contains(prompts[2], fixLoopAnswerProblemBlock+"body_ts is empty") || strings.Contains(prompts[2], `got "guard"`) {
		t.Errorf("expected only the latest problem in the third prompt")
	}
	if strings.Contains(prompts[3], fixLoopAnswerProblemBlock) {
		t.Errorf("expected the problem cleared after a valid answer")
	}
	expectedOutcomes := []string{"invalid_answer", "invalid_answer", "still_failing", "still_failing"}
	if outcome.Blocked == nil || !reflect.DeepEqual(fixLoopAttemptOutcomes(outcome.Blocked.Attempts), expectedOutcomes) {
		t.Fatalf("expected outcomes %v, got %+v", expectedOutcomes, outcome.Blocked)
	}
	if outcome.Blocked.Attempts[1].Problem != "body_ts is empty" || outcome.Blocked.Attempts[2].Problem != "" {
		t.Errorf("unexpected problems %q and %q", outcome.Blocked.Attempts[1].Problem, outcome.Blocked.Attempts[2].Problem)
	}
}

// T47 (R14; edge case E24): the tried-bodies history is per node, so after moving on, a body already tried for
// another node is written for the new node.
func TestRunFixLoopKeepsTheTriedBodiesPerNode(t *testing.T) {
	fixture := newFixLoopFixture(t)
	fixture.specService.spec = &designmodels.WorkflowSpec{
		Version: 1, ID: "x-scheduled-posts",
		Nodes: []designmodels.SpecNode{{ID: "shape", Kind: designmodels.NodeKindTransform}, {ID: "tidy", Kind: designmodels.NodeKindTransform}},
		Edges: [][2]string{{"shape", "tidy"}},
	}
	fixLoopWriteProjectFile(t, fixture.projectStore.MemoryFileStore, "src/nodes/shape/body.ts", "// body of shape\n")
	fixLoopWriteProjectFile(t, fixture.projectStore.MemoryFileStore, "src/nodes/tidy/body.ts", "// body of tidy\n")
	sharedBody := "export async function run(input) { return input; }\n"
	fixture.queueVerify(
		fixLoopNodeFailAnswer(fixLoopFirstReportPath, "shape", designmodels.NodeKindTransform, "out.ok", "false"),
		fixLoopPassAnswer("reports/verify-2026-11-28T09-00-2.json", false),
		fixLoopEdgeFailAnswer("reports/verify-2026-11-28T09-00-3.json", "shape", "tidy", "tidy"),
		fixLoopPassAnswer("reports/verify-2026-11-28T09-00-4.json", false),
		fixLoopPassAnswer("reports/verify-2026-11-28T09-00-5.json", true),
	)
	fixture.queueBuilder(fixLoopAnswer(t, "shape", sharedBody, ""), fixLoopAnswer(t, "tidy", sharedBody, ""))

	outcome, err := fixture.run(requests.VerifyRequest{}, verify.UseConfiguredFixTries)

	if err != nil {
		t.Fatalf("expected the second try to repair tidy, got %v", err)
	}
	if outcome.TriesUsed != 2 {
		t.Errorf("expected 2 tries, got %d", outcome.TriesUsed)
	}
	if fixture.projectFile("src/nodes/tidy/body.ts") != build.BuilderMarkerLine("tidy", fixLoopSpecHash)+"\n"+sharedBody {
		t.Errorf("expected tidy's body written, got %q", fixture.projectFile("src/nodes/tidy/body.ts"))
	}
	expectedRequests := []requests.VerifyRequest{{}, {TopLayer: verifymodels.LayerL1}, {}, {TopLayer: verifymodels.LayerL2}, {}}
	if !reflect.DeepEqual(fixture.verifyService.requests, expectedRequests) {
		t.Errorf("expected runs %+v, got %+v", expectedRequests, fixture.verifyService.requests)
	}
}

// T48 (R14, R18; edge case E25): a repeated body on the last try stops with repeated_fix, not tries_exhausted, and
// the attempt is recorded.
func TestRunFixLoopReportsARepeatedFixOnTheLastTry(t *testing.T) {
	fixture := newFixLoopFixture(t)
	fixture.queueVerify(fixLoopDraftFailAnswer(fixLoopFirstReportPath, fixLoopDraftMessage))
	fixture.queueBuilder(fixLoopAnswer(t, "draft", fixLoopStartBody, fixLoopStartPrompt))

	outcome, err := fixture.run(requests.VerifyRequest{}, 1)

	_ = fixLoopExpectBudgetExhausted(t, err, verifymodels.BlockedStopRepeatedFix)
	if outcome.Blocked == nil || outcome.Blocked.StopReason != verifymodels.BlockedStopRepeatedFix || outcome.Blocked.TriesUsed != 1 {
		t.Fatalf("expected a repeated_fix report with 1 try used, got %+v", outcome.Blocked)
	}
	if !reflect.DeepEqual(fixLoopAttemptOutcomes(outcome.Blocked.Attempts), []string{"repeated_fix"}) {
		t.Errorf("expected the repeated_fix attempt recorded, got %v", fixLoopAttemptOutcomes(outcome.Blocked.Attempts))
	}
}

// T49 (R22; edge case E26): a cancel that arrives while the body is written stops before the verify re-run.
func TestRunFixLoopStopsWhenCancelledAfterTheBodyIsWritten(t *testing.T) {
	fixture := newFixLoopFixture(t)
	fixture.projectStore.cancelOnWrite = fixture.cancel
	fixture.queueVerify(fixLoopDraftFailAnswer(fixLoopFirstReportPath, fixLoopDraftMessage))
	fixture.queueBuilder(fixLoopDraftAnswer(t, "1"))

	outcome, err := fixture.run(requests.VerifyRequest{}, verify.UseConfiguredFixTries)

	var cancelled *verifyerrors.ErrVerificationCancelled
	if !errors.As(err, &cancelled) || !errors.Is(err, context.Canceled) {
		t.Fatalf("expected ErrVerificationCancelled wrapping context.Canceled, got %v", err)
	}
	if len(fixture.verifyService.requests) != 1 || outcome.Blocked != nil {
		t.Errorf("expected no verify re-run and no blocked report, got %d runs", len(fixture.verifyService.requests))
	}
	fixture.expectNoBlockedReport()
}

// T50 (R03; edge case E27): a re-run that returns a blocked verdict or another error after the body was written
// comes back unchanged, with its outcome and no blocked report.
func TestRunFixLoopReturnsARerunsBlockedOrOtherErrorUnchanged(t *testing.T) {
	blockedRerun := fixLoopVerifyAnswer{
		outcome: types.VerifyOutcome{Report: fixLoopReport(verifymodels.VerdictBlocked, map[string]verifymodels.LayerResult{
			verifymodels.LayerL0: {Status: sharedmodels.CheckStatusPass, Rules: 14},
			verifymodels.LayerL1: {Status: sharedmodels.CheckStatusUnknown},
		}), ReportPath: "reports/verify-2026-11-28T09-00-2.json"},
		err: verifyerrors.NewErrVerificationBlocked("reports/verify-2026-11-28T09-00-2.json", []string{verifymodels.LayerL1}),
	}
	testCases := []struct {
		name   string
		answer fixLoopVerifyAnswer
	}{
		{name: "blocked re-run", answer: blockedRerun},
		{name: "input missing on re-run", answer: fixLoopVerifyAnswer{err: verifyerrors.NewErrVerifyInputMissing("intent.yaml")}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newFixLoopFixture(t)
			fixture.queueVerify(fixLoopDraftFailAnswer(fixLoopFirstReportPath, fixLoopDraftMessage), testCase.answer)
			fixture.queueBuilder(fixLoopDraftAnswer(t, "1"))

			outcome, err := fixture.run(requests.VerifyRequest{}, verify.UseConfiguredFixTries)

			if !errors.Is(err, testCase.answer.err) {
				t.Fatalf("expected the re-run error unchanged, got %v", err)
			}
			if !reflect.DeepEqual(outcome.Verify, testCase.answer.outcome) || outcome.Blocked != nil {
				t.Errorf("expected the re-run outcome and no blocked report, got %+v", outcome)
			}
			if len(fixture.verifyService.requests) != 2 || len(fixture.phaseService.auditEntries) != 0 {
				t.Errorf("expected 2 verify runs and no audit, got %d and %d", len(fixture.verifyService.requests), len(fixture.phaseService.auditEntries))
			}
			fixture.expectNoBlockedReport()
		})
	}
}

// T51 (R15; edge case E29): the re-run copies the original request with only TopLayer changed, keeping the scope,
// K and Full; it is skipped when the target layer is already the request's effective top layer.
func TestRunFixLoopKeepsTheRequestScopeAndSkipsADuplicateRerun(t *testing.T) {
	scopedRequest := requests.VerifyRequest{K: 5, Full: true, ScopedNodeIDs: []string{"draft"}}
	scopedRerun := requests.VerifyRequest{TopLayer: verifymodels.LayerL1, K: 5, Full: true, ScopedNodeIDs: []string{"draft"}}
	testCases := []struct {
		name             string
		verifyRequest    requests.VerifyRequest
		passingRuns      int
		expectedRequests []requests.VerifyRequest
	}{
		{name: "top layer already L1", verifyRequest: requests.VerifyRequest{TopLayer: verifymodels.LayerL1}, passingRuns: 1,
			expectedRequests: []requests.VerifyRequest{{TopLayer: verifymodels.LayerL1}, {TopLayer: verifymodels.LayerL1}}},
		{name: "one node", verifyRequest: requests.VerifyRequest{NodeID: "draft"}, passingRuns: 1,
			expectedRequests: []requests.VerifyRequest{{NodeID: "draft"}, {NodeID: "draft"}}},
		{name: "scoped full run", verifyRequest: scopedRequest, passingRuns: 2,
			expectedRequests: []requests.VerifyRequest{scopedRequest, scopedRerun, scopedRequest}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newFixLoopFixture(t)
			fixture.queueVerify(fixLoopDraftFailAnswer(fixLoopFirstReportPath, fixLoopDraftMessage))
			for run := 0; run < testCase.passingRuns; run++ {
				fixture.queueVerify(fixLoopPassAnswer(fmt.Sprintf("reports/verify-2026-11-28T09-00-%d.json", run+2), false))
			}
			fixture.queueBuilder(fixLoopDraftAnswer(t, "1"))

			outcome, err := fixture.run(testCase.verifyRequest, verify.UseConfiguredFixTries)

			if err != nil || outcome.TriesUsed != 1 {
				t.Fatalf("expected a repair in 1 try, got %v and %d tries", err, outcome.TriesUsed)
			}
			if !reflect.DeepEqual(fixture.verifyService.requests, testCase.expectedRequests) {
				t.Errorf("expected runs %+v, got %+v", testCase.expectedRequests, fixture.verifyService.requests)
			}
		})
	}
}

// T53 (R19, §4.7 run id; edge case E34): with a clock in another time zone, run ids, the report time and the report
// name are still in UTC.
func TestRunFixLoopUsesUTCForRunIDsAndTheBlockedReport(t *testing.T) {
	fixture := newFixLoopFixture(t)
	localTime := testutil.FixedTime.In(time.FixedZone("CET", 3600))
	fixture.clock = func() time.Time { return localTime }
	fixture.queueVerify(
		fixLoopDraftFailAnswer(fixLoopFirstReportPath, fixLoopDraftMessage),
		fixLoopDraftFailAnswer("reports/verify-2026-11-28T09-00-2.json", fixLoopDraftMessage),
	)
	fixture.queueBuilder(fixLoopDraftAnswer(t, "1"))

	outcome, err := fixture.run(requests.VerifyRequest{}, 1)

	_ = fixLoopExpectBudgetExhausted(t, err, verifymodels.BlockedStopTriesExhausted)
	if outcome.BlockedReportPath != fixLoopBlockedPath {
		t.Errorf("expected the UTC report name, got %q", outcome.BlockedReportPath)
	}
	if len(fixture.coreAdapter.requests) != 1 {
		t.Fatalf("expected one builder run, got %d", len(fixture.coreAdapter.requests))
	}
	if fixture.coreAdapter.requests[0].RunID != "run-20261128T090000-0a1b2c" {
		t.Errorf("expected a UTC run id, got %q", fixture.coreAdapter.requests[0].RunID)
	}
	savedText, readError := fixture.forgeStore.ReadFile(fixLoopBlockedPath)
	if readError != nil || !strings.Contains(string(savedText), `"created_at": "2026-11-28T09:00:00Z"`) {
		t.Errorf("expected created_at in UTC, got %s (%v)", savedText, readError)
	}
}

// T54 (R19, R20; edge case E36): running the loop again after a block in the same minute saves blocked-…-2 and a
// second audit entry pointing at it.
func TestRunFixLoopTwiceAfterABlockSavesASecondReportAndAudit(t *testing.T) {
	fixture := newFixLoopFixture(t)
	fixture.queueVerify(
		fixLoopDraftFailAnswer(fixLoopFirstReportPath, fixLoopDraftMessage),
		fixLoopDraftFailAnswer("reports/verify-2026-11-28T09-00-2.json", fixLoopDraftMessage),
	)
	fixture.queueBuilder(fixLoopDraftAnswer(t, "1"))
	firstOutcome, firstError := fixture.run(requests.VerifyRequest{}, 1)
	fixture.queueVerify(
		fixLoopDraftFailAnswer("reports/verify-2026-11-28T09-00-3.json", fixLoopDraftMessage),
		fixLoopDraftFailAnswer("reports/verify-2026-11-28T09-00-4.json", fixLoopDraftMessage),
	)
	fixture.queueBuilder(fixLoopDraftAnswer(t, "2"))

	secondOutcome, secondError := fixture.run(requests.VerifyRequest{}, 1)

	_ = fixLoopExpectBudgetExhausted(t, firstError, verifymodels.BlockedStopTriesExhausted)
	_ = fixLoopExpectBudgetExhausted(t, secondError, verifymodels.BlockedStopTriesExhausted)
	secondPath := "reports/blocked-2026-11-28T09-00-2.json"
	if firstOutcome.BlockedReportPath != fixLoopBlockedPath || secondOutcome.BlockedReportPath != secondPath {
		t.Errorf("expected %s then %s, got %s and %s", fixLoopBlockedPath, secondPath, firstOutcome.BlockedReportPath, secondOutcome.BlockedReportPath)
	}
	fixture.savedBlockedReport(fixLoopBlockedPath)
	fixture.savedBlockedReport(secondPath)
	if len(fixture.phaseService.auditEntries) != 2 || fixture.phaseService.auditEntries[1].Detail != "fix budget spent: see "+secondPath {
		t.Errorf("expected a second audit entry for %s, got %+v", secondPath, fixture.phaseService.auditEntries)
	}
}

// F01 (R14; spec E08): when the starting body was written by forge build (it carries the builder marker line) and
// the builder echoes it, with or without the marker, the try is repeated_fix: nothing is written and verify is not
// re-run.
func TestRunFixLoopStopsOnARepeatedFixOfABuilderWrittenBody(t *testing.T) {
	markerLine := build.BuilderMarkerLine("draft", fixLoopSpecHash) + "\n"
	markedStartBody := markerLine + fixLoopStartBody
	testCases := []struct {
		name       string
		answerBody string
	}{
		{name: "echoes the marked body", answerBody: markedStartBody},
		{name: "echoes the body without the marker", answerBody: fixLoopStartBody},
		{name: "echoes the body with the marker twice", answerBody: markerLine + markedStartBody},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newFixLoopFixture(t)
			fixLoopWriteProjectFile(t, fixture.projectStore.MemoryFileStore, "src/nodes/draft/body.ts", markedStartBody)
			fixture.queueVerify(fixLoopDraftFailAnswer(fixLoopFirstReportPath, fixLoopDraftMessage))
			fixture.queueBuilder(fixLoopAnswer(t, "draft", testCase.answerBody, fixLoopStartPrompt))

			outcome, err := fixture.run(requests.VerifyRequest{}, verify.UseConfiguredFixTries)

			_ = fixLoopExpectBudgetExhausted(t, err, verifymodels.BlockedStopRepeatedFix)
			if outcome.Blocked == nil || !reflect.DeepEqual(fixLoopAttemptOutcomes(outcome.Blocked.Attempts), []string{"repeated_fix"}) {
				t.Fatalf("expected one repeated_fix attempt, got %+v", outcome.Blocked)
			}
			if outcome.Blocked.Attempts[0].BodyHashBefore != verify.FixBodyHash(fixLoopStartBody, fixLoopStartPrompt) {
				t.Errorf("expected the starting hash taken without the marker, got %q", outcome.Blocked.Attempts[0].BodyHashBefore)
			}
			if len(fixture.projectStore.writtenPaths) != 0 || len(fixture.verifyService.requests) != 1 {
				t.Errorf("expected nothing written and no re-run, got writes %v and %d verify runs", fixture.projectStore.writtenPaths, len(fixture.verifyService.requests))
			}
			if fixture.projectFile("src/nodes/draft/body.ts") != markedStartBody {
				t.Errorf("expected the starting body kept, got %q", fixture.projectFile("src/nodes/draft/body.ts"))
			}
		})
	}
}

// F01 (R11, R15): a new answer that copies the marker line is written with exactly one marker, and an answer that
// is only the marker line is an invalid_answer that writes nothing.
func TestRunFixLoopWritesOneMarkerAndRefusesAMarkerOnlyAnswer(t *testing.T) {
	markerLine := build.BuilderMarkerLine("draft", fixLoopSpecHash) + "\n"

	t.Run("new body with a copied marker", func(t *testing.T) {
		fixture := newFixLoopFixture(t)
		fixture.queueVerify(
			fixLoopDraftFailAnswer(fixLoopFirstReportPath, fixLoopDraftMessage),
			fixLoopPassAnswer("reports/verify-2026-11-28T09-00-2.json", false),
			fixLoopPassAnswer("reports/verify-2026-11-28T09-00-3.json", true),
		)
		fixture.queueBuilder(fixLoopAnswer(t, "draft", markerLine+fixLoopDraftBody("1"), fixLoopFixedPrompt))

		_, err := fixture.run(requests.VerifyRequest{}, verify.UseConfiguredFixTries)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if fixture.projectFile("src/nodes/draft/body.ts") != markerLine+fixLoopDraftBody("1") {
			t.Errorf("expected exactly one marker line, got %q", fixture.projectFile("src/nodes/draft/body.ts"))
		}
	})

	t.Run("only the marker", func(t *testing.T) {
		fixture := newFixLoopFixture(t)
		fixture.queueVerify(fixLoopDraftFailAnswer(fixLoopFirstReportPath, fixLoopDraftMessage))
		fixture.queueBuilder(fixLoopAnswer(t, "draft", markerLine, fixLoopFixedPrompt))

		outcome, err := fixture.run(requests.VerifyRequest{}, 1)

		_ = fixLoopExpectBudgetExhausted(t, err, verifymodels.BlockedStopTriesExhausted)
		if outcome.Blocked == nil || !reflect.DeepEqual(fixLoopAttemptOutcomes(outcome.Blocked.Attempts), []string{"invalid_answer"}) {
			t.Fatalf("expected one invalid_answer attempt, got %+v", outcome.Blocked)
		}
		if outcome.Blocked.Attempts[0].Problem != "body_ts holds only the builder marker line" {
			t.Errorf("unexpected problem %q", outcome.Blocked.Attempts[0].Problem)
		}
		if len(fixture.projectStore.writtenPaths) != 0 || len(fixture.verifyService.requests) != 1 {
			t.Errorf("expected nothing written and no re-run, got writes %v and %d verify runs", fixture.projectStore.writtenPaths, len(fixture.verifyService.requests))
		}
	})
}

// F02, F06 (R22): a cancel that arrives while a verify run still finishes with a fail stops the loop before the next
// step: ErrVerificationCancelled (exit 10), no further builder run, no blocked report and no audit entry.
func TestRunFixLoopStopsWhenCancelledDuringAVerifyRun(t *testing.T) {
	testCases := []struct {
		name                 string
		verifyAnswers        []fixLoopVerifyAnswer
		builderAnswers       []fixLoopCoreAnswer
		maxTries             int
		expectedBuilderRuns  int
		expectedVerifyRuns   int
		expectedTriesCounted int
	}{
		{
			name:          "cancelled during the first run, before the first try",
			verifyAnswers: []fixLoopVerifyAnswer{fixLoopDraftFailAnswer(fixLoopFirstReportPath, fixLoopDraftMessage)},
			maxTries:      3, expectedBuilderRuns: 0, expectedVerifyRuns: 1, expectedTriesCounted: 0,
		},
		{
			name: "cancelled during the last re-run of the last try",
			verifyAnswers: []fixLoopVerifyAnswer{
				fixLoopDraftFailAnswer(fixLoopFirstReportPath, fixLoopDraftMessage),
				fixLoopDraftFailAnswer("reports/verify-2026-11-28T09-00-2.json", fixLoopDraftMessage),
			},
			builderAnswers: []fixLoopCoreAnswer{fixLoopDraftAnswer(t, "1")},
			maxTries:       1, expectedBuilderRuns: 1, expectedVerifyRuns: 2, expectedTriesCounted: 1,
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newFixLoopFixture(t)
			testCase.verifyAnswers[len(testCase.verifyAnswers)-1].cancelFirst = true
			fixture.queueVerify(testCase.verifyAnswers...)
			fixture.queueBuilder(testCase.builderAnswers...)

			outcome, err := fixture.run(requests.VerifyRequest{}, testCase.maxTries)

			var cancelled *verifyerrors.ErrVerificationCancelled
			if !errors.As(err, &cancelled) || !errors.Is(err, context.Canceled) {
				t.Fatalf("expected ErrVerificationCancelled wrapping context.Canceled, got %v", err)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeCancelled {
				t.Errorf("expected exit 10, got %d", sharederrors.ExitCodeFor(err))
			}
			if len(fixture.coreAdapter.requests) != testCase.expectedBuilderRuns || len(fixture.verifyService.requests) != testCase.expectedVerifyRuns {
				t.Errorf("expected %d builder and %d verify runs, got %d and %d", testCase.expectedBuilderRuns, testCase.expectedVerifyRuns,
					len(fixture.coreAdapter.requests), len(fixture.verifyService.requests))
			}
			if outcome.Blocked != nil || outcome.TriesUsed != testCase.expectedTriesCounted || len(fixture.phaseService.auditEntries) != 0 {
				t.Errorf("expected no blocked report, %d tries and no audit, got %+v", testCase.expectedTriesCounted, outcome)
			}
			fixture.expectNoBlockedReport()
		})
	}
}

// F06 (decision: a run id that cannot be made is S46's ErrPreparingBuild): a failing random source stops before the
// builder runs with exit 1, keeping the cause, using no try and saving no blocked report.
func TestRunFixLoopReturnsAPreparingErrorWhenTheRandomSourceFails(t *testing.T) {
	fixture := newFixLoopFixture(t)
	fixture.queueVerify(fixLoopDraftFailAnswer(fixLoopFirstReportPath, fixLoopDraftMessage))
	dependencies := fixture.dependencies()
	dependencies.RandomSource = fixLoopFailingRandomSource{}
	service, err := verify.NewFixLoopService(dependencies, fixture.settings)
	if err != nil {
		t.Fatalf("expected the service to build, got %v", err)
	}

	outcome, err := service.RunFixLoop(fixture.ctx, types.FixLoopRequest{Verify: requests.VerifyRequest{}, MaxTries: verify.UseConfiguredFixTries})

	var preparingError *builderrors.ErrPreparingBuild
	if !errors.As(err, &preparingError) || !errors.Is(err, testutil.ErrDiskFull) {
		t.Fatalf("expected ErrPreparingBuild keeping disk full, got %v", err)
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
		t.Errorf("expected exit 1, got %d", sharederrors.ExitCodeFor(err))
	}
	if len(fixture.coreAdapter.requests) != 0 || outcome.TriesUsed != 0 || outcome.Blocked != nil {
		t.Errorf("expected no builder run, no try and no blocked report, got %d runs and %+v", len(fixture.coreAdapter.requests), outcome)
	}
	fixture.expectNoBlockedReport()
	fixLoopExpectErrorLogged(t, fixture)
}

// F04 (R25): ValidateFixTries is the one range rule of --fix-budget: 0 to 10 pass, anything else, -1 included, is
// ErrInvalidInput for field fix-budget (exit 2).
func TestValidateFixTriesAcceptsZeroToTenOnly(t *testing.T) {
	testCases := []struct {
		name      string
		maxTries  int
		expectBad bool
	}{
		{name: "0", maxTries: 0},
		{name: "10", maxTries: 10},
		{name: "-1", maxTries: -1, expectBad: true},
		{name: "11", maxTries: 11, expectBad: true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			err := verify.ValidateFixTries(testCase.maxTries)

			if !testCase.expectBad {
				if err != nil {
					t.Errorf("expected no error, got %v", err)
				}
				return
			}
			var invalidInput *sharederrors.ErrInvalidInput
			if !errors.As(err, &invalidInput) || err.Error() != "invalid fix-budget: must be between 0 and 10" {
				t.Errorf("expected ErrInvalidInput for fix-budget, got %v", err)
			}
		})
	}
}
