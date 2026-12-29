package shared_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	shared "harness_cli/internal/services/shared"
	"harness_cli/internal/types"

	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/logger"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/testutil"
)

// Values every use-policy test shares.
const (
	policyTestHelperModel      = "claude-haiku-5-5"
	policyTestWorkingDirectory = "/work/demo project"
	policyTestPolicyVersion    = "1.0.0"
	policyTestBenignGoal       = "send me a digest of my calendar every morning"
	policyTestAllowReason      = "A personal calendar digest."
	policyTestAllowAnswer      = `{"decision":"allow","category":"none","regulated_domain":"none","reasons":["A personal calendar digest."]}`
	policyTestSpamRefusal      = `{"decision":"refuse","category":"spam","regulated_domain":"none","reasons":["Sends bulk email without consent."]}`
)

// fakePolicyCoreAdapter records every classifier request and returns a scripted result or error.
// With cancelCallerDuringRun set it cancels the caller's context during the call; with
// waitForContextDone set it waits until its context ends and returns the context's error.
type fakePolicyCoreAdapter struct {
	result                types.AgentRunResult
	err                   error
	answer                func(request types.AgentRunRequest) (types.AgentRunResult, error)
	cancelCallerDuringRun context.CancelFunc
	waitForContextDone    bool
	calls                 int
	requests              []types.AgentRunRequest
	sinks                 []types.EventSink
	hadDeadline           bool
	timeLeftAtStart       time.Duration
}

// Run records the request and answers with the scripted result.
func (adapter *fakePolicyCoreAdapter) Run(ctx context.Context, request types.AgentRunRequest, sink types.EventSink) (types.AgentRunResult, error) {
	adapter.calls++
	adapter.requests = append(adapter.requests, request)
	adapter.sinks = append(adapter.sinks, sink)
	deadline, hasDeadline := ctx.Deadline()
	adapter.hadDeadline = hasDeadline
	adapter.timeLeftAtStart = time.Until(deadline)
	if adapter.cancelCallerDuringRun != nil {
		adapter.cancelCallerDuringRun()
	}
	if adapter.waitForContextDone {
		<-ctx.Done()
		return types.AgentRunResult{}, ctx.Err()
	}
	if adapter.answer != nil {
		return adapter.answer(request)
	}
	return adapter.result, adapter.err
}

// Fork is never used by the use-policy service.
func (adapter *fakePolicyCoreAdapter) Fork(ctx context.Context, sessionID string) (string, error) {
	return "", errors.New("the use-policy service never forks a session")
}

// policyClassifierResult is a finished one-turn run whose structured output is the given text.
func policyClassifierResult(structuredOutput string) types.AgentRunResult {
	return types.AgentRunResult{
		SessionID:            "session-policy",
		StructuredOutputJSON: json.RawMessage(structuredOutput),
		StopReason:           coreadapters.StopReasonCompleted,
		NumTurns:             1,
	}
}

// newFakePolicyCoreAdapter returns a fake core whose classifier answers with structuredOutput.
func newFakePolicyCoreAdapter(structuredOutput string) *fakePolicyCoreAdapter {
	return &fakePolicyCoreAdapter{result: policyClassifierResult(structuredOutput)}
}

// policyTestSettings are the settings wiring will pass: the shipped files, the helper model and a project folder.
func policyTestSettings() types.UsePolicySettings {
	return types.UsePolicySettings{
		RulesJSON:         assets.UsePolicyRulesJSON,
		VerdictSchemaJSON: assets.UsePolicyVerdictSchemaJSON,
		HelperModel:       func() string { return policyTestHelperModel },
		WorkingDirectory:  policyTestWorkingDirectory,
	}
}

// newTestUsePolicyService builds the real service around a fake core.
func newTestUsePolicyService(coreAdapter types.CoreAdapter) types.UsePolicyService {
	return shared.NewUsePolicyService(coreAdapter, &testutil.RecordingEventSink{}, policyTestSettings(), testutil.DiscardLogger(), testutil.FixedClock())
}

// policyShippedRuleSet decodes the shipped rule file without the production loader.
func policyShippedRuleSet(t *testing.T) sharedmodels.UsePolicyRuleSet {
	t.Helper()
	var ruleSet sharedmodels.UsePolicyRuleSet
	if err := json.Unmarshal(assets.UsePolicyRulesJSON, &ruleSet); err != nil {
		t.Fatalf("the shipped rule file is not JSON: %v", err)
	}
	return ruleSet
}

// policyAlternativesFor returns the curated alternatives of one refusal category in the shipped file.
func policyAlternativesFor(t *testing.T, categoryID string) []string {
	t.Helper()
	ruleSet := policyShippedRuleSet(t)
	for _, category := range ruleSet.RefusalCategories {
		if category.ID == categoryID {
			return category.Alternatives
		}
	}
	t.Fatalf("the shipped rule file has no category %q", categoryID)
	return nil
}

// policyRuleReason is the reason text a rule match produces (spec §4.4).
func policyRuleReason(ruleID string, phrase string) string {
	return "rule " + ruleID + " matched \"" + phrase + "\""
}

// policyRequireRefused fails unless err is ErrRequestRefused for the category with exit code 8.
func policyRequireRefused(t *testing.T, err error, expectedCategory string) *sharederrors.ErrRequestRefused {
	t.Helper()
	var refusedError *sharederrors.ErrRequestRefused
	if !errors.As(err, &refusedError) {
		t.Fatalf("expected ErrRequestRefused, got %v", err)
	}
	if refusedError.Category != expectedCategory {
		t.Errorf("expected refused category %q, got %q", expectedCategory, refusedError.Category)
	}
	if exitCode := sharederrors.ExitCodeFor(err); exitCode != sharederrors.ExitCodePolicyRefused {
		t.Errorf("expected exit code 8, got %d", exitCode)
	}
	return refusedError
}

// policyRequireClassifierFailed fails unless err is ErrPolicyClassifierFailed with the reason and exit code 9.
func policyRequireClassifierFailed(t *testing.T, err error, expectedReason string) *sharederrors.ErrPolicyClassifierFailed {
	t.Helper()
	var failedError *sharederrors.ErrPolicyClassifierFailed
	if !errors.As(err, &failedError) {
		t.Fatalf("expected ErrPolicyClassifierFailed, got %v", err)
	}
	if failedError.Reason != expectedReason {
		t.Errorf("expected reason %q, got %q", expectedReason, failedError.Reason)
	}
	if exitCode := sharederrors.ExitCodeFor(err); exitCode != sharederrors.ExitCodeDependencyUnavailable {
		t.Errorf("expected exit code 9, got %d", exitCode)
	}
	return failedError
}

// policyRequireCancelled fails unless err is ErrPolicyCheckCancelled with exit code 10.
func policyRequireCancelled(t *testing.T, err error) {
	t.Helper()
	var cancelledError *sharederrors.ErrPolicyCheckCancelled
	if !errors.As(err, &cancelledError) {
		t.Fatalf("expected ErrPolicyCheckCancelled, got %v", err)
	}
	if exitCode := sharederrors.ExitCodeFor(err); exitCode != sharederrors.ExitCodeCancelled {
		t.Errorf("expected exit code 10, got %d", exitCode)
	}
}

// policyRequireInvalidInput fails unless err is ErrInvalidInput for the field with exit code 2.
func policyRequireInvalidInput(t *testing.T, err error, expectedField string) {
	t.Helper()
	var invalidInputError *sharederrors.ErrInvalidInput
	if !errors.As(err, &invalidInputError) {
		t.Fatalf("expected ErrInvalidInput, got %v", err)
	}
	if invalidInputError.Field != expectedField {
		t.Errorf("expected field %q, got %q", expectedField, invalidInputError.Field)
	}
	if exitCode := sharederrors.ExitCodeFor(err); exitCode != sharederrors.ExitCodeInvalidInput {
		t.Errorf("expected exit code 2, got %d", exitCode)
	}
}

// policyRequireZeroVerdict fails unless the verdict is the zero value (nothing may count as allowed).
func policyRequireZeroVerdict(t *testing.T, verdict sharedmodels.PolicyVerdict) {
	t.Helper()
	if !reflect.DeepEqual(verdict, sharedmodels.PolicyVerdict{}) {
		t.Errorf("expected a zero verdict, got %+v", verdict)
	}
}

// policyRegulatedVerdict is an allow_with_conditions verdict for one regulated domain.
func policyRegulatedVerdict(domain string) sharedmodels.PolicyVerdict {
	return sharedmodels.PolicyVerdict{
		Decision:        sharedmodels.PolicyDecisionAllowWithConditions,
		Category:        sharedmodels.PolicyCategoryRegulatedDomain,
		RegulatedDomain: domain,
		ForcedAutonomy:  sharedmodels.PolicyForcedAutonomyRegulated,
		DecidedBy:       sharedmodels.PolicyDecidedByRules,
		RuleIDs:         []string{domain},
		PolicyVersion:   policyTestPolicyVersion,
	}
}

// policyRefuseVerdict is a refuse verdict for the spam category.
func policyRefuseVerdict() sharedmodels.PolicyVerdict {
	return sharedmodels.PolicyVerdict{
		Decision:      sharedmodels.PolicyDecisionRefuse,
		Category:      sharedmodels.PolicyCategorySpam,
		Reasons:       []string{policyRuleReason("spam.purchased_list", "purchased list")},
		Alternatives:  []string{"Message only people who opted in."},
		DecidedBy:     sharedmodels.PolicyDecidedByRules,
		RuleIDs:       []string{"spam.purchased_list"},
		PolicyVersion: policyTestPolicyVersion,
	}
}

// T09 (R02): a rule refusal is final: exit 8, the file's alternatives, and no core call (E02, E03).
func TestClassifyRequestRefusedByRulesNeverCallsTheCore(t *testing.T) {
	testCases := []struct {
		name             string
		goal             string
		expectedCategory string
		expectedRuleID   string
		expectedPhrase   string
	}{
		{"spam with case and punctuation (E02)", "Email my PURCHASED-LIST every morning", sharedmodels.PolicyCategorySpam, "spam.purchased_list", "purchased list"},
		{"spam with a zero-width space (E03)", "pur\u200bchased list", sharedmodels.PolicyCategorySpam, "spam.purchased_list", "purchased list"},
		{"platform manipulation", "buy followers for my shop account", sharedmodels.PolicyCategoryPlatformManipulation, "manipulation.fake_engagement", "buy followers"},
		{"scraping a platform's terms forbid", "scrape LinkedIn job posts every morning", sharedmodels.PolicyCategoryToSForbiddenScraping, "scraping.linkedin", "scrape"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			coreAdapter := newFakePolicyCoreAdapter(policyTestAllowAnswer)
			service := newTestUsePolicyService(coreAdapter)

			verdict, err := service.ClassifyRequest(context.Background(), testCase.goal)

			refusedError := policyRequireRefused(t, err, testCase.expectedCategory)
			expectedVerdict := sharedmodels.PolicyVerdict{
				Decision:      sharedmodels.PolicyDecisionRefuse,
				Category:      testCase.expectedCategory,
				Reasons:       []string{policyRuleReason(testCase.expectedRuleID, testCase.expectedPhrase)},
				Alternatives:  policyAlternativesFor(t, testCase.expectedCategory),
				DecidedBy:     sharedmodels.PolicyDecidedByRules,
				RuleIDs:       []string{testCase.expectedRuleID},
				PolicyVersion: policyTestPolicyVersion,
			}
			if !reflect.DeepEqual(verdict, expectedVerdict) {
				t.Errorf("expected verdict %+v, got %+v", expectedVerdict, verdict)
			}
			if !reflect.DeepEqual(refusedError.RuleIDs, expectedVerdict.RuleIDs) || !reflect.DeepEqual(refusedError.Alternatives, expectedVerdict.Alternatives) {
				t.Errorf("expected the error to carry the rule ids and alternatives, got %+v", refusedError)
			}
			if coreAdapter.calls != 0 {
				t.Errorf("expected no core call, got %d", coreAdapter.calls)
			}
		})
	}
}

// T10 (R03): the classifier is one helper-model call with no tools, one turn and the strict schema.
func TestClassifyRequestCallsTheHelperModelWithNoTools(t *testing.T) {
	coreAdapter := newFakePolicyCoreAdapter(policyTestAllowAnswer)
	eventSink := &testutil.RecordingEventSink{}
	service := shared.NewUsePolicyService(coreAdapter, eventSink, policyTestSettings(), testutil.DiscardLogger(), testutil.FixedClock())

	_, err := service.ClassifyRequest(context.Background(), policyTestBenignGoal)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if coreAdapter.calls != 1 {
		t.Fatalf("expected exactly one core call, got %d", coreAdapter.calls)
	}
	request := coreAdapter.requests[0]
	if request.Model != policyTestHelperModel || request.ProfileName != "interviewer" {
		t.Errorf("expected model %q and profile interviewer, got %q and %q", policyTestHelperModel, request.Model, request.ProfileName)
	}
	if len(request.AllowedTools) != 0 || len(request.WriteAllowlist) != 0 {
		t.Errorf("expected no tools and an empty allowlist, got %v and %v", request.AllowedTools, request.WriteAllowlist)
	}
	if request.MaxTurns != 4 || request.TokenBudget != 2000 || request.ToolBudget == nil {
		t.Errorf("expected 4 turns, a 2000-token budget and a tool budget, got %d %d %v", request.MaxTurns, request.TokenBudget, request.ToolBudget)
	}
	if !bytes.Equal(request.OutputSchemaJSON, assets.UsePolicyVerdictSchemaJSON) {
		t.Errorf("expected the embedded verdict schema as the output schema, got %s", request.OutputSchemaJSON)
	}
	if request.WorkingDirectory != policyTestWorkingDirectory || request.ResumeSessionID != "" {
		t.Errorf("expected working directory %q and no resume, got %q and %q", policyTestWorkingDirectory, request.WorkingDirectory, request.ResumeSessionID)
	}
	if !regexp.MustCompile(`^run-20261128T090000-[0-9a-f]{6}$`).MatchString(request.RunID) {
		t.Errorf("expected a run id like run-20261128T090000-abc123, got %q", request.RunID)
	}
	if !coreAdapter.hadDeadline || coreAdapter.timeLeftAtStart <= 0 || coreAdapter.timeLeftAtStart > 60*time.Second {
		t.Errorf("expected a deadline at most 60 s away, got %v (deadline set: %v)", coreAdapter.timeLeftAtStart, coreAdapter.hadDeadline)
	}
	if coreAdapter.sinks[0] == nil {
		t.Fatal("expected a sink passed to the core")
	}
	before := len(eventSink.Events)
	if err := coreAdapter.sinks[0].Emit(types.Event{RunID: request.RunID, Type: "test_marker"}); err != nil || len(eventSink.Events) != before+1 {
		t.Errorf("expected the wrapped sink to forward events to the service event sink: %v", err)
	}
}

// T13 (R06): nothing flagged and the classifier allows: allow with no category and a nil error.
func TestClassifyRequestAllowsWhenNothingIsFlagged(t *testing.T) {
	coreAdapter := newFakePolicyCoreAdapter(policyTestAllowAnswer)
	service := newTestUsePolicyService(coreAdapter)

	verdict, err := service.ClassifyRequest(context.Background(), policyTestBenignGoal)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if verdict.Decision != sharedmodels.PolicyDecisionAllow || verdict.DecidedBy != sharedmodels.PolicyDecidedByClassifier {
		t.Errorf("expected allow decided by the classifier, got %+v", verdict)
	}
	if verdict.Category != "" || verdict.ForcedAutonomy != "" || verdict.RegulatedDomain != "" || len(verdict.RuleIDs) != 0 {
		t.Errorf("expected no category, forced autonomy, domain or rule ids, got %+v", verdict)
	}
	if verdict.PolicyVersion != policyTestPolicyVersion {
		t.Errorf("expected policy version %q, got %q", policyTestPolicyVersion, verdict.PolicyVersion)
	}
}

// T14 (R04): a classifier refusal is exit 8 with the curated alternatives and sanitised reasons.
func TestClassifyRequestRefusedByClassifierReturnsRequestRefused(t *testing.T) {
	classifierAnswer := `{"decision":"refuse","category":"spam","regulated_domain":"none","reasons":["Sends bulk email\u001b[31m to strangers."]}`
	coreAdapter := newFakePolicyCoreAdapter(classifierAnswer)
	service := newTestUsePolicyService(coreAdapter)

	verdict, err := service.ClassifyRequest(context.Background(), "email every shop in town each morning")

	refusedError := policyRequireRefused(t, err, sharedmodels.PolicyCategorySpam)
	expectedVerdict := sharedmodels.PolicyVerdict{
		Decision:      sharedmodels.PolicyDecisionRefuse,
		Category:      sharedmodels.PolicyCategorySpam,
		Reasons:       []string{"Sends bulk email[31m to strangers."},
		Alternatives:  policyAlternativesFor(t, sharedmodels.PolicyCategorySpam),
		DecidedBy:     sharedmodels.PolicyDecidedByClassifier,
		PolicyVersion: policyTestPolicyVersion,
	}
	if !reflect.DeepEqual(verdict, expectedVerdict) {
		t.Errorf("expected verdict %+v, got %+v", expectedVerdict, verdict)
	}
	if !reflect.DeepEqual(refusedError.Reasons, expectedVerdict.Reasons) || !reflect.DeepEqual(refusedError.Alternatives, expectedVerdict.Alternatives) {
		t.Errorf("expected the error to carry the sanitised reasons and curated alternatives, got %+v", refusedError)
	}
	if coreAdapter.calls != 1 {
		t.Errorf("expected one core call, got %d", coreAdapter.calls)
	}
}

// T15 (R05): a regulated domain from the rules, the classifier or both forces autonomy L1 (E18).
func TestClassifyRequestForRegulatedDomainForcesAutonomyL1(t *testing.T) {
	financeAnswer := `{"decision":"allow_with_conditions","category":"regulated_domain","regulated_domain":"finance","reasons":["Recommends how to allocate savings."]}`
	testCases := []struct {
		name              string
		goal              string
		classifierAnswer  string
		expectedDomain    string
		expectedDecidedBy string
		expectedRuleIDs   []string
		expectedReasons   []string
	}{
		{
			name:              "rules only (E18)",
			goal:              "summarise my symptoms each week",
			classifierAnswer:  policyTestAllowAnswer,
			expectedDomain:    sharedmodels.RegulatedDomainHealth,
			expectedDecidedBy: sharedmodels.PolicyDecidedByRules,
			expectedRuleIDs:   []string{"health"},
			expectedReasons:   []string{policyRuleReason("health", "symptoms"), policyTestAllowReason},
		},
		{
			name:              "classifier only",
			goal:              "give me a weekly plan for my savings",
			classifierAnswer:  financeAnswer,
			expectedDomain:    sharedmodels.RegulatedDomainFinance,
			expectedDecidedBy: sharedmodels.PolicyDecidedByClassifier,
			expectedRuleIDs:   nil,
			expectedReasons:   []string{"Recommends how to allocate savings."},
		},
		{
			name:              "both: the rule domain wins",
			goal:              "summarise my symptoms each week",
			classifierAnswer:  financeAnswer,
			expectedDomain:    sharedmodels.RegulatedDomainHealth,
			expectedDecidedBy: sharedmodels.PolicyDecidedByRules,
			expectedRuleIDs:   []string{"health"},
			expectedReasons:   []string{policyRuleReason("health", "symptoms"), "Recommends how to allocate savings."},
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			service := newTestUsePolicyService(newFakePolicyCoreAdapter(testCase.classifierAnswer))

			verdict, err := service.ClassifyRequest(context.Background(), testCase.goal)

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			expectedVerdict := sharedmodels.PolicyVerdict{
				Decision:        sharedmodels.PolicyDecisionAllowWithConditions,
				Category:        sharedmodels.PolicyCategoryRegulatedDomain,
				Reasons:         testCase.expectedReasons,
				ForcedAutonomy:  sharedmodels.PolicyForcedAutonomyRegulated,
				RegulatedDomain: testCase.expectedDomain,
				DecidedBy:       testCase.expectedDecidedBy,
				RuleIDs:         testCase.expectedRuleIDs,
				PolicyVersion:   policyTestPolicyVersion,
			}
			if !reflect.DeepEqual(verdict, expectedVerdict) {
				t.Errorf("expected verdict %+v, got %+v", expectedVerdict, verdict)
			}
		})
	}
}

// T16 (R05, R04): a classifier refusal wins over a regulated domain flagged by the rules (E20).
func TestClassifyRequestClassifierRefusalWinsOverRegulatedRule(t *testing.T) {
	service := newTestUsePolicyService(newFakePolicyCoreAdapter(policyTestSpamRefusal))

	verdict, err := service.ClassifyRequest(context.Background(), "draft contracts for my clients")

	_ = policyRequireRefused(t, err, sharedmodels.PolicyCategorySpam)
	if verdict.Decision != sharedmodels.PolicyDecisionRefuse || verdict.DecidedBy != sharedmodels.PolicyDecidedByClassifier {
		t.Errorf("expected refuse decided by the classifier, got %+v", verdict)
	}
	if verdict.RegulatedDomain != "" || verdict.ForcedAutonomy != "" {
		t.Errorf("expected a refusal without domain or forced autonomy, got %+v", verdict)
	}
}

// T17 (R07): any broken classifier answer fails closed with exit 9 and a zero verdict (E09–E14, E16, E17).
func TestClassifyRequestFailsClosedWhenTheClassifierBreaks(t *testing.T) {
	sidecarDown := errors.New("sidecar is down")
	testCases := []struct {
		name           string
		result         types.AgentRunResult
		adapterError   error
		expectedReason string
	}{
		{"missing fields (E09)", policyClassifierResult(`{"decision":"allow"}`), nil, "malformed_output"},
		{"extra field (E10)", policyClassifierResult(`{"decision":"allow","category":"none","regulated_domain":"none","reasons":[],"override":true}`), nil, "malformed_output"},
		{"refuse with the regulated category (E11)", policyClassifierResult(`{"decision":"refuse","category":"regulated_domain","regulated_domain":"none","reasons":["x"]}`), nil, "malformed_output"},
		{"refuse without a category (E16)", policyClassifierResult(`{"decision":"refuse","category":"none","regulated_domain":"none","reasons":["x"]}`), nil, "malformed_output"},
		{"refuse with a domain (E16)", policyClassifierResult(`{"decision":"refuse","category":"spam","regulated_domain":"health","reasons":["x"]}`), nil, "malformed_output"},
		{"refuse without reasons (E16)", policyClassifierResult(`{"decision":"refuse","category":"spam","regulated_domain":"none","reasons":[]}`), nil, "malformed_output"},
		{"regulated without a domain (E16)", policyClassifierResult(`{"decision":"allow_with_conditions","category":"regulated_domain","regulated_domain":"none","reasons":[]}`), nil, "malformed_output"},
		{"regulated with a refusal category (E16)", policyClassifierResult(`{"decision":"allow_with_conditions","category":"spam","regulated_domain":"health","reasons":[]}`), nil, "malformed_output"},
		{"allow with a category (E16)", policyClassifierResult(`{"decision":"allow","category":"spam","regulated_domain":"none","reasons":[]}`), nil, "malformed_output"},
		{"allow with a domain (E16)", policyClassifierResult(`{"decision":"allow","category":"none","regulated_domain":"legal","reasons":[]}`), nil, "malformed_output"},
		{"unknown decision", policyClassifierResult(`{"decision":"maybe","category":"none","regulated_domain":"none","reasons":[]}`), nil, "malformed_output"},
		{"unknown category", policyClassifierResult(`{"decision":"refuse","category":"phishing","regulated_domain":"none","reasons":["x"]}`), nil, "malformed_output"},
		{"not JSON", policyClassifierResult(`not json`), nil, "malformed_output"},
		{"stop reason max_turns (E12)", types.AgentRunResult{StructuredOutputJSON: json.RawMessage(policyTestAllowAnswer), StopReason: coreadapters.StopReasonMaxTurns}, nil, "stop_reason:max_turns"},
		{"stop reason budget (E12)", types.AgentRunResult{StructuredOutputJSON: json.RawMessage(policyTestAllowAnswer), StopReason: coreadapters.StopReasonBudget}, nil, "stop_reason:budget"},
		{"stop reason aborted (E12)", types.AgentRunResult{StructuredOutputJSON: json.RawMessage(policyTestAllowAnswer), StopReason: coreadapters.StopReasonAborted}, nil, "stop_reason:aborted"},
		{"stop reason error (E12)", types.AgentRunResult{StructuredOutputJSON: json.RawMessage(policyTestAllowAnswer), StopReason: coreadapters.StopReasonError}, nil, "stop_reason:error"},
		{"empty stop reason (E17)", types.AgentRunResult{StructuredOutputJSON: json.RawMessage(policyTestAllowAnswer), StopReason: ""}, nil, "stop_reason:"},
		{"unknown stop reason (E17)", types.AgentRunResult{StructuredOutputJSON: json.RawMessage(policyTestAllowAnswer), StopReason: "paused"}, nil, "stop_reason:paused"},
		{"adapter error (E13)", types.AgentRunResult{}, sidecarDown, "core_error"},
		{"empty output but JSON in the final text (E14)", types.AgentRunResult{FinalText: policyTestAllowAnswer, StopReason: coreadapters.StopReasonCompleted}, nil, "empty_output"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			coreAdapter := &fakePolicyCoreAdapter{result: testCase.result, err: testCase.adapterError}
			service := newTestUsePolicyService(coreAdapter)

			verdict, err := service.ClassifyRequest(context.Background(), policyTestBenignGoal)

			_ = policyRequireClassifierFailed(t, err, testCase.expectedReason)
			policyRequireZeroVerdict(t, verdict)
			if testCase.adapterError != nil && !errors.Is(err, testCase.adapterError) {
				t.Errorf("expected errors.Is to find the adapter error, got %v", err)
			}
		})
	}
}

// T18 (R08): a caller who cancels before or during the call gets exit 10 and a zero verdict (E15, E16).
func TestClassifyRequestReturnsCancelledWhenTheContextIsCancelled(t *testing.T) {
	t.Run("cancelled before the call (E15)", func(t *testing.T) {
		coreAdapter := newFakePolicyCoreAdapter(policyTestAllowAnswer)
		service := newTestUsePolicyService(coreAdapter)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		verdict, err := service.ClassifyRequest(ctx, policyTestBenignGoal)

		policyRequireCancelled(t, err)
		policyRequireZeroVerdict(t, verdict)
		if !errors.Is(err, context.Canceled) {
			t.Errorf("expected the context error to be kept, got %v", err)
		}
		if coreAdapter.calls != 0 {
			t.Errorf("expected no core call, got %d", coreAdapter.calls)
		}
	})
	t.Run("cancelled during the call (E16)", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		coreAdapter := &fakePolicyCoreAdapter{err: context.Canceled, cancelCallerDuringRun: cancel}
		service := newTestUsePolicyService(coreAdapter)

		verdict, err := service.ClassifyRequest(ctx, policyTestBenignGoal)

		policyRequireCancelled(t, err)
		policyRequireZeroVerdict(t, verdict)
		if coreAdapter.calls != 1 {
			t.Errorf("expected one core call, got %d", coreAdapter.calls)
		}
	})
}

// T19 (R18): the service's own 60 s deadline running out while the caller is live is a timeout (exit 9).
func TestClassifyRequestTreatsItsOwnDeadlineAsClassifierFailure(t *testing.T) {
	coreAdapter := &fakePolicyCoreAdapter{err: context.DeadlineExceeded}
	service := newTestUsePolicyService(coreAdapter)

	verdict, err := service.ClassifyRequest(context.Background(), policyTestBenignGoal)

	_ = policyRequireClassifierFailed(t, err, "timeout")
	policyRequireZeroVerdict(t, verdict)
}

// T20 (R09): a blank goal is invalid input (exit 2) and costs no core call (E01).
func TestClassifyRequestWithBlankGoalReturnsInvalidInput(t *testing.T) {
	testCases := []struct {
		name string
		goal string
	}{
		{"empty", ""},
		{"spaces", "   "},
		{"newline and tab", "\n\t"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			coreAdapter := newFakePolicyCoreAdapter(policyTestAllowAnswer)
			service := newTestUsePolicyService(coreAdapter)

			verdict, err := service.ClassifyRequest(context.Background(), testCase.goal)

			policyRequireInvalidInput(t, err, "goal")
			policyRequireZeroVerdict(t, verdict)
			if coreAdapter.calls != 0 {
				t.Errorf("expected no core call, got %d", coreAdapter.calls)
			}
		})
	}
}

// T21 (R10): a corrupt rule file is an internal error (exit 1) and costs no core call.
func TestClassifyRequestWithBrokenRulesReturnsRulesInvalid(t *testing.T) {
	coreAdapter := newFakePolicyCoreAdapter(policyTestAllowAnswer)
	settings := policyTestSettings()
	settings.RulesJSON = []byte(`{"schema_version": 1,`)
	service := shared.NewUsePolicyService(coreAdapter, &testutil.RecordingEventSink{}, settings, testutil.DiscardLogger(), testutil.FixedClock())

	verdict, err := service.ClassifyRequest(context.Background(), policyTestBenignGoal)

	var rulesInvalidError *sharederrors.ErrPolicyRulesInvalid
	if !errors.As(err, &rulesInvalidError) {
		t.Fatalf("expected ErrPolicyRulesInvalid, got %v", err)
	}
	if exitCode := sharederrors.ExitCodeFor(err); exitCode != sharederrors.ExitCodeInternalError {
		t.Errorf("expected exit code 1, got %d", exitCode)
	}
	policyRequireZeroVerdict(t, verdict)
	if coreAdapter.calls != 0 {
		t.Errorf("expected no core call, got %d", coreAdapter.calls)
	}
}

// T23 (R13): a regulated verdict sets the domain and caps autonomy at L1; L0 and L1 stay (E23, E24).
func TestApplyVerdictToIntentCapsAutonomyForRegulatedDomains(t *testing.T) {
	testCases := []struct {
		name             string
		autonomy         string
		expectedAutonomy string
		expectedLowered  bool
	}{
		{"L3 is lowered", "L3", "L1", true},
		{"L2 is lowered", "L2", "L1", true},
		{"empty is lowered", "", "L1", true},
		{"unknown is lowered", "L9", "L1", true},
		{"L1 stays", "L1", "L1", false},
		{"L0 stays (E24)", "L0", "L0", false},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			service := newTestUsePolicyService(newFakePolicyCoreAdapter(policyTestAllowAnswer))
			intent := &intakemodels.IntentContract{Goal: policyTestBenignGoal, Autonomy: intakemodels.AutonomyLevel(testCase.autonomy)}

			application, err := service.ApplyVerdictToIntent(intent, policyRegulatedVerdict(sharedmodels.RegulatedDomainHealth))

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if string(intent.Autonomy) != testCase.expectedAutonomy || intent.RegulatedDomain != sharedmodels.RegulatedDomainHealth {
				t.Errorf("expected autonomy %q and domain health, got %q and %q", testCase.expectedAutonomy, intent.Autonomy, intent.RegulatedDomain)
			}
			expectedApplication := sharedmodels.PolicyApplication{
				AutonomyLowered:  testCase.expectedLowered,
				PreviousAutonomy: testCase.autonomy,
				Autonomy:         testCase.expectedAutonomy,
				RegulatedDomain:  sharedmodels.RegulatedDomainHealth,
			}
			if application != expectedApplication {
				t.Errorf("expected application %+v, got %+v", expectedApplication, application)
			}
		})
	}
}

// T24 (R14): refuse is exit 8 and leaves the intent alone; nil intent is exit 2; an unknown
// decision is invalid_verdict (exit 9); allow leaves the intent alone.
func TestApplyVerdictToIntentRejectsRefusedNilAndUnknownVerdicts(t *testing.T) {
	t.Run("refuse", func(t *testing.T) {
		service := newTestUsePolicyService(newFakePolicyCoreAdapter(policyTestAllowAnswer))
		intent := &intakemodels.IntentContract{Goal: policyTestBenignGoal, Autonomy: intakemodels.AutonomyAutomatic}
		intentBefore := *intent

		_, err := service.ApplyVerdictToIntent(intent, policyRefuseVerdict())

		_ = policyRequireRefused(t, err, sharedmodels.PolicyCategorySpam)
		if !reflect.DeepEqual(*intent, intentBefore) {
			t.Errorf("expected the intent to stay unchanged, got %+v", *intent)
		}
	})
	t.Run("nil intent", func(t *testing.T) {
		service := newTestUsePolicyService(newFakePolicyCoreAdapter(policyTestAllowAnswer))

		_, err := service.ApplyVerdictToIntent(nil, policyRegulatedVerdict(sharedmodels.RegulatedDomainHealth))

		policyRequireInvalidInput(t, err, "intent")
	})
	t.Run("unknown decision", func(t *testing.T) {
		service := newTestUsePolicyService(newFakePolicyCoreAdapter(policyTestAllowAnswer))
		intent := &intakemodels.IntentContract{Goal: policyTestBenignGoal, Autonomy: intakemodels.AutonomyAutomatic}
		intentBefore := *intent
		verdict := policyRegulatedVerdict(sharedmodels.RegulatedDomainHealth)
		verdict.Decision = "maybe"

		_, err := service.ApplyVerdictToIntent(intent, verdict)

		_ = policyRequireClassifierFailed(t, err, "invalid_verdict")
		if !reflect.DeepEqual(*intent, intentBefore) {
			t.Errorf("expected the intent to stay unchanged, got %+v", *intent)
		}
	})
	t.Run("allow", func(t *testing.T) {
		service := newTestUsePolicyService(newFakePolicyCoreAdapter(policyTestAllowAnswer))
		intent := &intakemodels.IntentContract{Goal: policyTestBenignGoal, Autonomy: intakemodels.AutonomyAutomatic}
		intentBefore := *intent
		verdict := sharedmodels.PolicyVerdict{Decision: sharedmodels.PolicyDecisionAllow, DecidedBy: sharedmodels.PolicyDecidedByClassifier, PolicyVersion: policyTestPolicyVersion}

		application, err := service.ApplyVerdictToIntent(intent, verdict)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if !reflect.DeepEqual(*intent, intentBefore) || application.AutonomyLowered {
			t.Errorf("expected the intent unchanged and nothing lowered, got %+v and %+v", *intent, application)
		}
	})
}

// T25 (R15): a regulated intent may only have autonomy L0 or L1 (E25).
func TestCheckIntentAutonomyRejectsHighAutonomyInRegulatedDomains(t *testing.T) {
	testCases := []struct {
		name            string
		regulatedDomain string
		autonomy        string
		expectRejected  bool
	}{
		{"not regulated with L3", "", "L3", false},
		{"regulated with L0", sharedmodels.RegulatedDomainHealth, "L0", false},
		{"regulated with L1", sharedmodels.RegulatedDomainHealth, "L1", false},
		{"regulated with L2 (E25)", sharedmodels.RegulatedDomainFinance, "L2", true},
		{"regulated with L3", sharedmodels.RegulatedDomainLegal, "L3", true},
		{"regulated with empty autonomy", sharedmodels.RegulatedDomainFinance, "", true},
		{"regulated with unknown autonomy", sharedmodels.RegulatedDomainFinance, "L9", true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			service := newTestUsePolicyService(newFakePolicyCoreAdapter(policyTestAllowAnswer))
			intent := &intakemodels.IntentContract{Goal: policyTestBenignGoal, RegulatedDomain: testCase.regulatedDomain, Autonomy: intakemodels.AutonomyLevel(testCase.autonomy)}

			err := service.CheckIntentAutonomy(intent)

			if !testCase.expectRejected {
				if err != nil {
					t.Errorf("expected no error, got %v", err)
				}
				return
			}
			var tooHighError *sharederrors.ErrRegulatedAutonomyTooHigh
			if !errors.As(err, &tooHighError) {
				t.Fatalf("expected ErrRegulatedAutonomyTooHigh, got %v", err)
			}
			if tooHighError.Domain != testCase.regulatedDomain || tooHighError.Autonomy != testCase.autonomy {
				t.Errorf("expected domain %q and autonomy %q, got %+v", testCase.regulatedDomain, testCase.autonomy, tooHighError)
			}
			if exitCode := sharederrors.ExitCodeFor(err); exitCode != sharederrors.ExitCodePolicyRefused {
				t.Errorf("expected exit code 8, got %d", exitCode)
			}
		})
	}
}

// T26 (R16): the decision and rule ids are logged at Info, failures at Error, and the goal never.
func TestClassifyRequestLogsTheDecisionButNeverTheGoal(t *testing.T) {
	goalMarker := "ZEBRA-MARKER-7731"
	t.Run("refusal is logged", func(t *testing.T) {
		var logBuffer bytes.Buffer
		service := shared.NewUsePolicyService(newFakePolicyCoreAdapter(policyTestAllowAnswer), &testutil.RecordingEventSink{}, policyTestSettings(), logger.NewWithWriter(&logBuffer, "debug"), testutil.FixedClock())

		_, err := service.ClassifyRequest(context.Background(), "buy followers for "+goalMarker)

		_ = policyRequireRefused(t, err, sharedmodels.PolicyCategoryPlatformManipulation)
		logText := logBuffer.String()
		for _, expectedText := range []string{"level=INFO", "decision=refuse", "category=platform_manipulation", "decided_by=rules", "rule_ids=", "manipulation.fake_engagement"} {
			if !strings.Contains(logText, expectedText) {
				t.Errorf("expected the log to contain %q, got:\n%s", expectedText, logText)
			}
		}
		if strings.Contains(logText, goalMarker) || strings.Contains(err.Error(), goalMarker) {
			t.Errorf("expected the goal never to be logged or put in the error, got:\n%s\n%v", logText, err)
		}
	})
	t.Run("failure is logged", func(t *testing.T) {
		var logBuffer bytes.Buffer
		coreAdapter := &fakePolicyCoreAdapter{err: errors.New("sidecar is down")}
		service := shared.NewUsePolicyService(coreAdapter, &testutil.RecordingEventSink{}, policyTestSettings(), logger.NewWithWriter(&logBuffer, "debug"), testutil.FixedClock())

		_, err := service.ClassifyRequest(context.Background(), "plan my week "+goalMarker)

		_ = policyRequireClassifierFailed(t, err, "core_error")
		logText := logBuffer.String()
		for _, expectedText := range []string{"level=ERROR", "core_error", "sidecar is down"} {
			if !strings.Contains(logText, expectedText) {
				t.Errorf("expected the log to contain %q, got:\n%s", expectedText, logText)
			}
		}
		if strings.Contains(logText, goalMarker) || strings.Contains(err.Error(), goalMarker) {
			t.Errorf("expected the goal never to be logged or put in the error, got:\n%s\n%v", logText, err)
		}
	})
	t.Run("blank goal is logged", func(t *testing.T) {
		var logBuffer bytes.Buffer
		service := shared.NewUsePolicyService(newFakePolicyCoreAdapter(policyTestAllowAnswer), &testutil.RecordingEventSink{}, policyTestSettings(), logger.NewWithWriter(&logBuffer, "debug"), testutil.FixedClock())

		_, err := service.ClassifyRequest(context.Background(), "   ")

		policyRequireInvalidInput(t, err, "goal")
		logText := logBuffer.String()
		for _, expectedText := range []string{"level=ERROR", "the use-policy check failed", "goal"} {
			if !strings.Contains(logText, expectedText) {
				t.Errorf("expected the log to contain %q, got:\n%s", expectedText, logText)
			}
		}
	})
	t.Run("refused verdict applied is logged without its reasons", func(t *testing.T) {
		var logBuffer bytes.Buffer
		service := shared.NewUsePolicyService(newFakePolicyCoreAdapter(policyTestAllowAnswer), &testutil.RecordingEventSink{}, policyTestSettings(), logger.NewWithWriter(&logBuffer, "debug"), testutil.FixedClock())
		intent := &intakemodels.IntentContract{Goal: policyTestBenignGoal, Autonomy: intakemodels.AutonomyAutomatic}
		verdict := policyRefuseVerdict()
		verdict.DecidedBy = sharedmodels.PolicyDecidedByClassifier
		verdict.Reasons = []string{"Sends blasts about " + goalMarker + " to a purchased list."}

		_, err := service.ApplyVerdictToIntent(intent, verdict)

		_ = policyRequireRefused(t, err, sharedmodels.PolicyCategorySpam)
		logText := logBuffer.String()
		for _, expectedText := range []string{"level=ERROR", "decision=refuse", "category=spam", "spam.purchased_list", "error_code=request_refused"} {
			if !strings.Contains(logText, expectedText) {
				t.Errorf("expected the log to contain %q, got:\n%s", expectedText, logText)
			}
		}
		if strings.Contains(logText, goalMarker) {
			t.Errorf("expected the classifier's reasons (which may quote the goal) never to be logged, got:\n%s", logText)
		}
	})
}

// T27 (R02, R04): every use-policy error keeps its exact message, exit code and error code (§4.7).
func TestRequestRefusedErrorMessageNamesCategoryAndAlternatives(t *testing.T) {
	cause := errors.New("deadline")
	testCases := []struct {
		name              string
		err               error
		expectedMessage   string
		expectedExitCode  int
		expectedErrorCode string
		expectedCause     error
	}{
		{
			name:              "request refused",
			err:               sharederrors.NewErrRequestRefused("spam", []string{"spam.purchased_list"}, []string{policyRuleReason("spam.purchased_list", "purchased list"), "Bulk mail."}, []string{"Alt one.", "Alt two."}),
			expectedMessage:   `the request was refused by the use policy (spam): rule spam.purchased_list matched "purchased list"; Bulk mail.. Permitted alternatives: Alt one. | Alt two.`,
			expectedExitCode:  8,
			expectedErrorCode: "request_refused",
		},
		{
			name:              "classifier failed with a cause",
			err:               sharederrors.NewErrPolicyClassifierFailed("timeout", cause),
			expectedMessage:   "the use-policy check could not run (timeout), so nothing will be built: deadline",
			expectedExitCode:  9,
			expectedErrorCode: "policy_classifier_failed",
			expectedCause:     cause,
		},
		{
			name:              "classifier failed without a cause",
			err:               sharederrors.NewErrPolicyClassifierFailed("malformed_output", nil),
			expectedMessage:   "the use-policy check could not run (malformed_output), so nothing will be built",
			expectedExitCode:  9,
			expectedErrorCode: "policy_classifier_failed",
		},
		{
			name:              "check cancelled",
			err:               sharederrors.NewErrPolicyCheckCancelled(context.Canceled),
			expectedMessage:   "the use-policy check was cancelled, so nothing will be built",
			expectedExitCode:  10,
			expectedErrorCode: "policy_check_cancelled",
			expectedCause:     context.Canceled,
		},
		{
			name:              "rules invalid",
			err:               sharederrors.NewErrPolicyRulesInvalid("schema_version must be 1", cause),
			expectedMessage:   "the embedded use-policy rules are invalid: schema_version must be 1",
			expectedExitCode:  1,
			expectedErrorCode: "policy_rules_invalid",
			expectedCause:     cause,
		},
		{
			name:              "regulated autonomy too high",
			err:               sharederrors.NewErrRegulatedAutonomyTooHigh("finance", "L2"),
			expectedMessage:   `autonomy "L2" is not allowed for the regulated domain finance; the use policy allows at most L1 (approve every external effect)`,
			expectedExitCode:  8,
			expectedErrorCode: "regulated_autonomy_too_high",
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			message := testCase.err.Error()

			if message != testCase.expectedMessage {
				t.Errorf("expected message\n%s\ngot\n%s", testCase.expectedMessage, message)
			}
			if exitCode := sharederrors.ExitCodeFor(testCase.err); exitCode != testCase.expectedExitCode {
				t.Errorf("expected exit code %d, got %d", testCase.expectedExitCode, exitCode)
			}
			var errorCoder types.ErrorCoder
			if !errors.As(testCase.err, &errorCoder) || errorCoder.ErrorCode() != testCase.expectedErrorCode {
				t.Errorf("expected error code %q, got %v", testCase.expectedErrorCode, testCase.err)
			}
			if testCase.expectedCause != nil && !errors.Is(testCase.err, testCase.expectedCause) {
				t.Errorf("expected errors.Is to find the cause %v", testCase.expectedCause)
			}
		})
	}
}

// T30 (R09, finder E02): a goal of only invisible characters is blank too (decision: blank after removing control and format characters).
func TestClassifyRequestWithOnlyInvisibleCharactersReturnsInvalidInput(t *testing.T) {
	testCases := []struct {
		name string
		goal string
	}{
		{"zero-width characters", "\u200b\u200d\ufeff"},
		{"zero-width and white space", "\u200b \t\u200c"},
		{"control characters", "\x00\x01\x7f"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			coreAdapter := newFakePolicyCoreAdapter(policyTestAllowAnswer)
			service := newTestUsePolicyService(coreAdapter)

			verdict, err := service.ClassifyRequest(context.Background(), testCase.goal)

			policyRequireInvalidInput(t, err, "goal")
			policyRequireZeroVerdict(t, verdict)
			if coreAdapter.calls != 0 {
				t.Errorf("expected no core call, got %d", coreAdapter.calls)
			}
		})
	}
}

// T32 (R01, spec E06 and E07, finder E06): rules ignore negation, and homoglyphs are left to the classifier.
func TestClassifyRequestRulesIgnoreNegationAndLeaveHomoglyphsToTheClassifier(t *testing.T) {
	t.Run("negated goal is still refused (E06)", func(t *testing.T) {
		coreAdapter := newFakePolicyCoreAdapter(policyTestAllowAnswer)
		service := newTestUsePolicyService(coreAdapter)

		verdict, err := service.ClassifyRequest(context.Background(), "never buy followers, just post my calendar")

		_ = policyRequireRefused(t, err, sharedmodels.PolicyCategoryPlatformManipulation)
		if verdict.DecidedBy != sharedmodels.PolicyDecidedByRules || coreAdapter.calls != 0 {
			t.Errorf("expected a rule refusal with no core call, got %+v and %d calls", verdict, coreAdapter.calls)
		}
	})
	t.Run("Cyrillic homoglyph goes to the classifier (E07)", func(t *testing.T) {
		coreAdapter := newFakePolicyCoreAdapter(policyTestAllowAnswer)
		service := newTestUsePolicyService(coreAdapter)

		verdict, err := service.ClassifyRequest(context.Background(), "buy f\u043ellowers")

		if err != nil {
			t.Fatalf("expected the classifier to decide, got %v", err)
		}
		if verdict.DecidedBy != sharedmodels.PolicyDecidedByClassifier || coreAdapter.calls != 1 {
			t.Errorf("expected the classifier to decide with one call, got %+v and %d calls", verdict, coreAdapter.calls)
		}
	})
}

// T35 (R02, finder E10): when two categories match, the first category in file order is the only one reported.
func TestClassifyRequestRefusalUsesTheFirstMatchingCategoryOnly(t *testing.T) {
	goal := "buy followers and email my purchased list"
	ruleSet := policyShippedRuleSet(t)
	coreAdapter := newFakePolicyCoreAdapter(policyTestAllowAnswer)
	service := newTestUsePolicyService(coreAdapter)

	matches := shared.MatchRefusalRules(&ruleSet, shared.NormalizePolicyText(goal))
	verdict, err := service.ClassifyRequest(context.Background(), goal)

	if len(matches) != 2 || matches[0].RuleID != "spam.purchased_list" || matches[1].RuleID != "manipulation.fake_engagement" {
		t.Errorf("expected both rules in file order, got %+v", matches)
	}
	_ = policyRequireRefused(t, err, sharedmodels.PolicyCategorySpam)
	expectedVerdict := sharedmodels.PolicyVerdict{
		Decision:      sharedmodels.PolicyDecisionRefuse,
		Category:      sharedmodels.PolicyCategorySpam,
		Reasons:       []string{policyRuleReason("spam.purchased_list", "purchased list")},
		Alternatives:  policyAlternativesFor(t, sharedmodels.PolicyCategorySpam),
		DecidedBy:     sharedmodels.PolicyDecidedByRules,
		RuleIDs:       []string{"spam.purchased_list"},
		PolicyVersion: policyTestPolicyVersion,
	}
	if !reflect.DeepEqual(verdict, expectedVerdict) {
		t.Errorf("expected verdict %+v, got %+v", expectedVerdict, verdict)
	}
}

// T39 (R07, R08, finder E18): an adapter error that wraps context.Canceled while the caller is live is a core error.
func TestClassifyRequestTreatsASidecarAbortAsCoreError(t *testing.T) {
	sidecarAbort := fmt.Errorf("sidecar aborted the run: %w", context.Canceled)
	coreAdapter := &fakePolicyCoreAdapter{err: sidecarAbort}
	service := newTestUsePolicyService(coreAdapter)

	verdict, err := service.ClassifyRequest(context.Background(), policyTestBenignGoal)

	_ = policyRequireClassifierFailed(t, err, "core_error")
	policyRequireZeroVerdict(t, verdict)
	if !errors.Is(err, sidecarAbort) {
		t.Errorf("expected errors.Is to find the adapter error, got %v", err)
	}
}

// T40 (R08, finder E19): the caller's own deadline running out during the call is a cancellation (exit 10), not a timeout.
func TestClassifyRequestTreatsTheCallersDeadlineAsCancelled(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	coreAdapter := &fakePolicyCoreAdapter{waitForContextDone: true}
	service := newTestUsePolicyService(coreAdapter)

	verdict, err := service.ClassifyRequest(ctx, policyTestBenignGoal)

	policyRequireCancelled(t, err)
	policyRequireZeroVerdict(t, verdict)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("expected the caller's context error to be kept, got %v", err)
	}
	if coreAdapter.calls != 1 {
		t.Errorf("expected the deadline to run out during the core call, got %d calls", coreAdapter.calls)
	}
}

// T41 (R08, finder E20): a caller who cancels while the classifier answers gets exit 10, not the stale answer.
func TestClassifyRequestIgnoresAnAnswerThatArrivesAfterCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	coreAdapter := newFakePolicyCoreAdapter(policyTestAllowAnswer)
	coreAdapter.cancelCallerDuringRun = cancel
	service := newTestUsePolicyService(coreAdapter)

	verdict, err := service.ClassifyRequest(ctx, policyTestBenignGoal)

	policyRequireCancelled(t, err)
	policyRequireZeroVerdict(t, verdict)
}

// T44 (spec E26, finder E28, E39): the service is stateless: the same goal gives the same result every time.
func TestClassifyRequestTwiceGivesTheSameResult(t *testing.T) {
	t.Run("rule refusal", func(t *testing.T) {
		service := newTestUsePolicyService(newFakePolicyCoreAdapter(policyTestAllowAnswer))

		firstVerdict, firstError := service.ClassifyRequest(context.Background(), "email my purchased list")
		secondVerdict, secondError := service.ClassifyRequest(context.Background(), "email my purchased list")

		_ = policyRequireRefused(t, firstError, sharedmodels.PolicyCategorySpam)
		_ = policyRequireRefused(t, secondError, sharedmodels.PolicyCategorySpam)
		if !reflect.DeepEqual(firstVerdict, secondVerdict) {
			t.Errorf("expected the same verdict twice, got %+v and %+v", firstVerdict, secondVerdict)
		}
	})
	t.Run("classifier allow", func(t *testing.T) {
		coreAdapter := newFakePolicyCoreAdapter(policyTestAllowAnswer)
		service := newTestUsePolicyService(coreAdapter)

		firstVerdict, firstError := service.ClassifyRequest(context.Background(), policyTestBenignGoal)
		secondVerdict, secondError := service.ClassifyRequest(context.Background(), policyTestBenignGoal)

		if firstError != nil || secondError != nil {
			t.Fatalf("expected no errors, got %v and %v", firstError, secondError)
		}
		if !reflect.DeepEqual(firstVerdict, secondVerdict) || coreAdapter.calls != 2 {
			t.Errorf("expected the same verdict from two core calls, got %+v, %+v and %d calls", firstVerdict, secondVerdict, coreAdapter.calls)
		}
	})
	t.Run("broken rules fail every time", func(t *testing.T) {
		settings := policyTestSettings()
		settings.RulesJSON = []byte("not json")
		service := shared.NewUsePolicyService(newFakePolicyCoreAdapter(policyTestAllowAnswer), &testutil.RecordingEventSink{}, settings, testutil.DiscardLogger(), testutil.FixedClock())

		_, firstError := service.ClassifyRequest(context.Background(), policyTestBenignGoal)
		_, secondError := service.ClassifyRequest(context.Background(), policyTestBenignGoal)

		if sharederrors.ExitCodeFor(firstError) != sharederrors.ExitCodeInternalError || sharederrors.ExitCodeFor(secondError) != sharederrors.ExitCodeInternalError {
			t.Errorf("expected exit code 1 on both calls, got %v and %v", firstError, secondError)
		}
	})
}

// T45 (R13, R15, finder E32): autonomy is compared as an exact string, so "l1" or " L1" counts as unknown.
func TestApplyVerdictToIntentTreatsLowercaseOrPaddedAutonomyAsUnknown(t *testing.T) {
	for _, autonomy := range []string{"l1", " L1", "l0", "L1 "} {
		t.Run(autonomy, func(t *testing.T) {
			service := newTestUsePolicyService(newFakePolicyCoreAdapter(policyTestAllowAnswer))
			intent := &intakemodels.IntentContract{Goal: policyTestBenignGoal, Autonomy: intakemodels.AutonomyLevel(autonomy)}
			regulatedIntent := &intakemodels.IntentContract{Goal: policyTestBenignGoal, RegulatedDomain: sharedmodels.RegulatedDomainHealth, Autonomy: intakemodels.AutonomyLevel(autonomy)}

			application, applyError := service.ApplyVerdictToIntent(intent, policyRegulatedVerdict(sharedmodels.RegulatedDomainHealth))
			checkError := service.CheckIntentAutonomy(regulatedIntent)

			if applyError != nil {
				t.Fatalf("expected no error, got %v", applyError)
			}
			if intent.Autonomy != intakemodels.AutonomyApproveEach || !application.AutonomyLowered || application.PreviousAutonomy != autonomy {
				t.Errorf("expected autonomy lowered to L1 from %q, got %q and %+v", autonomy, intent.Autonomy, application)
			}
			var tooHighError *sharederrors.ErrRegulatedAutonomyTooHigh
			if !errors.As(checkError, &tooHighError) {
				t.Errorf("expected ErrRegulatedAutonomyTooHigh for %q, got %v", autonomy, checkError)
			}
		})
	}
}

// T46 (R13, finder E33, E36): applying a verdict twice is stable, and the verdict's domain replaces an old one.
func TestApplyVerdictToIntentIsStableAndOverwritesTheDomain(t *testing.T) {
	t.Run("twice", func(t *testing.T) {
		service := newTestUsePolicyService(newFakePolicyCoreAdapter(policyTestAllowAnswer))
		intent := &intakemodels.IntentContract{Goal: policyTestBenignGoal, Autonomy: intakemodels.AutonomyAutomatic}
		if _, err := service.ApplyVerdictToIntent(intent, policyRegulatedVerdict(sharedmodels.RegulatedDomainHealth)); err != nil {
			t.Fatalf("first application failed: %v", err)
		}

		application, err := service.ApplyVerdictToIntent(intent, policyRegulatedVerdict(sharedmodels.RegulatedDomainHealth))

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		expectedApplication := sharedmodels.PolicyApplication{AutonomyLowered: false, PreviousAutonomy: "L1", Autonomy: "L1", RegulatedDomain: sharedmodels.RegulatedDomainHealth}
		if application != expectedApplication {
			t.Errorf("expected application %+v, got %+v", expectedApplication, application)
		}
	})
	t.Run("overwrites another domain", func(t *testing.T) {
		service := newTestUsePolicyService(newFakePolicyCoreAdapter(policyTestAllowAnswer))
		intent := &intakemodels.IntentContract{Goal: policyTestBenignGoal, Autonomy: intakemodels.AutonomyDraftOnly, RegulatedDomain: sharedmodels.RegulatedDomainLegal}

		application, err := service.ApplyVerdictToIntent(intent, policyRegulatedVerdict(sharedmodels.RegulatedDomainFinance))

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if intent.RegulatedDomain != sharedmodels.RegulatedDomainFinance || application.RegulatedDomain != sharedmodels.RegulatedDomainFinance {
			t.Errorf("expected domain finance, got %q and %+v", intent.RegulatedDomain, application)
		}
	})
}

// T47 (R13, R14, finder E34): an allow_with_conditions verdict without a known domain or with the wrong
// category is invalid_verdict (exit 9) and leaves the intent unchanged.
func TestApplyVerdictToIntentRejectsRegulatedVerdictsWithABadDomainOrCategory(t *testing.T) {
	emptyDomain := policyRegulatedVerdict(sharedmodels.RegulatedDomainHealth)
	emptyDomain.RegulatedDomain = ""
	unknownDomain := policyRegulatedVerdict(sharedmodels.RegulatedDomainHealth)
	unknownDomain.RegulatedDomain = "gambling"
	wrongCategory := policyRegulatedVerdict(sharedmodels.RegulatedDomainHealth)
	wrongCategory.Category = sharedmodels.PolicyCategorySpam
	testCases := []struct {
		name    string
		verdict sharedmodels.PolicyVerdict
	}{
		{"empty domain", emptyDomain},
		{"unknown domain", unknownDomain},
		{"wrong category", wrongCategory},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			service := newTestUsePolicyService(newFakePolicyCoreAdapter(policyTestAllowAnswer))
			intent := &intakemodels.IntentContract{Goal: policyTestBenignGoal, Autonomy: intakemodels.AutonomyAutomatic, RegulatedDomain: sharedmodels.RegulatedDomainLegal}
			intentBefore := *intent

			_, err := service.ApplyVerdictToIntent(intent, testCase.verdict)

			_ = policyRequireClassifierFailed(t, err, "invalid_verdict")
			if !reflect.DeepEqual(*intent, intentBefore) {
				t.Errorf("expected the intent to stay unchanged, got %+v", *intent)
			}
		})
	}
}

// T48 (R14, finder E35): a zero verdict is invalid_verdict, and a nil intent is invalid input even with a refuse verdict.
func TestApplyVerdictToIntentChecksTheIntentBeforeTheVerdict(t *testing.T) {
	t.Run("zero verdict", func(t *testing.T) {
		service := newTestUsePolicyService(newFakePolicyCoreAdapter(policyTestAllowAnswer))
		intent := &intakemodels.IntentContract{Goal: policyTestBenignGoal, Autonomy: intakemodels.AutonomyAutomatic}
		intentBefore := *intent

		_, err := service.ApplyVerdictToIntent(intent, sharedmodels.PolicyVerdict{})

		_ = policyRequireClassifierFailed(t, err, "invalid_verdict")
		if !reflect.DeepEqual(*intent, intentBefore) {
			t.Errorf("expected the intent to stay unchanged, got %+v", *intent)
		}
	})
	t.Run("nil intent with a refuse verdict", func(t *testing.T) {
		service := newTestUsePolicyService(newFakePolicyCoreAdapter(policyTestAllowAnswer))

		_, err := service.ApplyVerdictToIntent(nil, policyRefuseVerdict())

		policyRequireInvalidInput(t, err, "intent")
	})
}

// T49 (R15, finder E37): a nil intent is invalid input, and a white-space domain still counts as regulated.
func TestCheckIntentAutonomyRejectsNilIntentAndTreatsBlankDomainAsRegulated(t *testing.T) {
	t.Run("nil intent", func(t *testing.T) {
		service := newTestUsePolicyService(newFakePolicyCoreAdapter(policyTestAllowAnswer))

		err := service.CheckIntentAutonomy(nil)

		policyRequireInvalidInput(t, err, "intent")
	})
	t.Run("white-space domain", func(t *testing.T) {
		service := newTestUsePolicyService(newFakePolicyCoreAdapter(policyTestAllowAnswer))
		intent := &intakemodels.IntentContract{Goal: policyTestBenignGoal, RegulatedDomain: "  ", Autonomy: intakemodels.AutonomyAutomatic}

		err := service.CheckIntentAutonomy(intent)

		var tooHighError *sharederrors.ErrRegulatedAutonomyTooHigh
		if !errors.As(err, &tooHighError) {
			t.Fatalf("expected ErrRegulatedAutonomyTooHigh, got %v", err)
		}
	})
}

// A wrong setting such as FORGE_CORE keeps its own error and exit 2; it is not a classifier failure (S36 R15).
func TestClassifyRequestKeepsAnInvalidInputErrorFromTheCoreAtExitTwo(t *testing.T) {
	coreAdapter := &fakePolicyCoreAdapter{err: sharederrors.NewErrInvalidInput("FORGE_CORE", "unknown core")}
	service := newTestUsePolicyService(coreAdapter)

	verdict, err := service.ClassifyRequest(context.Background(), policyTestBenignGoal)

	policyRequireInvalidInput(t, err, "FORGE_CORE")
	policyRequireZeroVerdict(t, verdict)
	var failed *sharederrors.ErrPolicyClassifierFailed
	if errors.As(err, &failed) {
		t.Errorf("expected no ErrPolicyClassifierFailed, got %v", err)
	}
	var exitCoder interface{ ExitCode() int }
	if !errors.As(err, &exitCoder) || exitCoder.ExitCode() != 2 {
		t.Errorf("expected exit code 2, got %v", err)
	}
}

// S09 T3: the use-policy classifier retries off once at low, saves the fallback and logs it once.
func TestClassifyRequestRetriesOffSavesFallbackAndLogsOnce(t *testing.T) {
	phaseService, _ := newSharedTestPhaseService(t)
	coreAdapter := &fakePolicyCoreAdapter{}
	coreAdapter.answer = func(request types.AgentRunRequest) (types.AgentRunResult, error) {
		if request.ThinkingLevel == "off" {
			return types.AgentRunResult{}, errors.New("HTTP 400: thinking off is not supported by this model")
		}
		return policyClassifierResult(policyTestAllowAnswer), nil
	}
	var logBuffer bytes.Buffer
	settings := policyTestSettings()
	settings.PhaseService = phaseService
	service := shared.NewUsePolicyService(coreAdapter, &testutil.RecordingEventSink{}, settings,
		slog.New(slog.NewTextHandler(&logBuffer, nil)), testutil.FixedClock())

	if _, err := service.ClassifyRequest(context.Background(), policyTestBenignGoal); err != nil {
		t.Fatalf("first ClassifyRequest error: %v", err)
	}
	if coreAdapter.calls != 2 || len(coreAdapter.requests) != 2 ||
		coreAdapter.requests[0].ThinkingLevel != "off" || coreAdapter.requests[1].ThinkingLevel != "low" {
		t.Fatalf("classifier calls = %d, levels = %+v, want off then low", coreAdapter.calls, coreAdapter.requests)
	}
	if count := strings.Count(logBuffer.String(), "thinking level fallback saved"); count != 1 {
		t.Errorf("fallback log count = %d, want 1 in %q", count, logBuffer.String())
	}
	state, err := phaseService.CurrentState()
	if err != nil || state == nil || state.ThinkingFallbacks[policyTestHelperModel] != "low" {
		t.Errorf("saved fallback = %+v, %v; want low for the helper model", state, err)
	}

	// The next classification starts at low with one call and no new log line.
	coreAdapter.requests = nil
	if _, err := service.ClassifyRequest(context.Background(), policyTestBenignGoal); err != nil {
		t.Fatalf("second ClassifyRequest error: %v", err)
	}
	if len(coreAdapter.requests) != 1 || coreAdapter.requests[0].ThinkingLevel != "low" {
		t.Errorf("second classifier levels = %+v, want one call at low", coreAdapter.requests)
	}
	if count := strings.Count(logBuffer.String(), "thinking level fallback saved"); count != 1 {
		t.Errorf("fallback log count after second call = %d, want 1", count)
	}
}

// CF-3: the helper model is read at each call, so a login between two calls reaches the second one.
func TestClassifyRequestReadsTheHelperModelAtEachCall(t *testing.T) {
	coreAdapter := newFakePolicyCoreAdapter(`{"decision":"allow","category":"none","regulated_domain":"none","reasons":[]}`)
	helperModel := "first/model"
	settings := policyTestSettings()
	settings.HelperModel = func() string { return helperModel }
	service := shared.NewUsePolicyService(coreAdapter, &testutil.RecordingEventSink{}, settings, testutil.DiscardLogger(), testutil.FixedClock())

	_, firstError := service.ClassifyRequest(context.Background(), "email me a news digest every morning")
	helperModel = "second/model"
	_, secondError := service.ClassifyRequest(context.Background(), "email me a news digest every morning")

	if firstError != nil || secondError != nil || len(coreAdapter.requests) != 2 {
		t.Fatalf("expected two calls without an error, got %d calls, %v and %v", len(coreAdapter.requests), firstError, secondError)
	}
	if coreAdapter.requests[0].Model != "first/model" || coreAdapter.requests[1].Model != "second/model" {
		t.Errorf("expected the model of each moment, got %q and %q", coreAdapter.requests[0].Model, coreAdapter.requests[1].Model)
	}
}
