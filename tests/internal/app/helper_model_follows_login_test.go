package app_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"harness_cli/internal/adapters/coreadapters"
	app "harness_cli/internal/app"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// modelRecorder is a core and a judge that keeps the model of every call, in order.
type modelRecorder struct {
	models []string
}

// Run records the model and answers like the use-policy classifier. For the other helper calls this is a useless answer,
// which they leave out.
func (recorder *modelRecorder) Run(_ context.Context, request types.AgentRunRequest, _ types.EventSink) (types.AgentRunResult, error) {
	recorder.models = append(recorder.models, request.Model)
	return types.AgentRunResult{SessionID: "s", StopReason: coreadapters.StopReasonCompleted,
		StructuredOutputJSON: []byte(`{"decision":"allow","category":"none","regulated_domain":"none","reasons":[]}`)}, nil
}

// Judge records the model and supports every quote.
func (recorder *modelRecorder) Judge(_ context.Context, request types.JudgeRequest) (types.JudgeResult, error) {
	recorder.models = append(recorder.models, request.Model)
	return types.JudgeResult{VerdictJSON: []byte(`{"verdict":"supports","reason":"the page says it"}`)}, nil
}

// Fork is never used here.
func (recorder *modelRecorder) Fork(context.Context, string) (string, error) {
	return "", errors.New("no fork in this test")
}

// Close has nothing to stop.
func (recorder *modelRecorder) Close(context.Context) error { return nil }

// CF-3: the App starts before the first login. After a login in the same session every small helper call uses its model,
// and FORGE_HELPER_MODEL still comes first (D1695).
func TestEveryHelperCallFollowsALoginMadeAfterTheAppWasBuilt(t *testing.T) {
	testCases := []struct {
		name       string
		helperCall func(t *testing.T, application *app.App, forgeFileStore types.FileStore) error
	}{
		{name: "use policy", helperCall: callUsePolicy},
		{name: "quote check", helperCall: callQuoteCheck},
		{name: "open questions", helperCall: callOpenQuestions},
		{name: "check examples", helperCall: callCheckExamples},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Setenv("FORGE_CORE", "")
			t.Setenv("FORGE_HELPER_MODEL", "")
			t.Setenv("FORGE_HOME", t.TempDir())
			forgeFileStore := storage.NewMemoryFileStore()
			recorder := &modelRecorder{}
			application := buildAppWithRecorder(t, forgeFileStore, recorder)
			expectHelperModel := func(step string, expectedModel string) {
				t.Helper()
				recorder.models = nil
				if err := testCase.helperCall(t, application, forgeFileStore); err != nil {
					t.Fatalf("%s: %v", step, err)
				}
				// The helper call is always the first model call of its step.
				if len(recorder.models) == 0 || recorder.models[0] != expectedModel {
					t.Errorf("%s: expected the model %q first, got %q", step, expectedModel, recorder.models)
				}
			}

			expectHelperModel("before the login", "claude-haiku-5-5")
			credentials := testutil.LoggedInCredentials()
			credentials.Model = "deepseek/deepseek-v4.1-flash"
			saveCredentials(t, forgeFileStore, credentials)
			expectHelperModel("after the login", "deepseek/deepseek-v4.1-flash")
			t.Setenv("FORGE_HELPER_MODEL", "claude-sonnet-5-5")
			expectHelperModel("with FORGE_HELPER_MODEL", "claude-sonnet-5-5")
		})
	}
}

// buildAppWithRecorder builds the real App with the recorder as its core and its judge.
func buildAppWithRecorder(t *testing.T, forgeFileStore types.FileStore, recorder *modelRecorder) *app.App {
	t.Helper()
	live := waveThreeBuildApp(t, types.Config{})
	adapters := &types.AgentAdapters{CoreAdapter: recorder, LoginService: testutil.LoggedInLoginService(),
		ProcessRunner: live.ProcessRunner, JudgeAdapter: recorder}
	application, err := app.NewApplication(types.Config{ForgeDirectory: filepath.Join(t.TempDir(), ".forge")}, forgeFileStore,
		storage.NewMemoryFileStore(), testutil.DiscardLogger(), adapters, testutil.FixedClock())
	if err != nil {
		t.Fatalf("could not build the application: %v", err)
	}
	return application
}

// callUsePolicy classifies one request.
func callUsePolicy(_ *testing.T, application *app.App, _ types.FileStore) error {
	_, err := application.UsePolicyService.ClassifyRequest(context.Background(), "email me a news digest every morning")
	return err
}

// callQuoteCheck checks one must claim, which needs the judge. Its quote is copied from a page, so nothing is downloaded.
func callQuoteCheck(_ *testing.T, application *app.App, _ types.FileStore) error {
	_, err := application.QuoteVerifierService.CheckClaim(context.Background(), researchmodels.Claim{ID: "C1",
		Facet: researchmodels.ClaimFacetBestPractice, Fact: "Bulk senders need one-click unsubscribe",
		Level: researchmodels.ClaimLevelMust, Confidence: researchmodels.ClaimConfidenceLow, AppliesTo: []string{"draft"},
		Sources: []researchmodels.ClaimSource{{URL: "https://docs.example.com/guide", Quote: "must support one-click unsubscribe",
			Retrieved: "2026-11-27", Published: "2026-10-01", QuoteCopied: true}}})
	return err
}

// callOpenQuestions runs the research of a signed contract; its first model call asks for the open questions.
// No template fits the goal, because a template without gaps needs no questions.
func callOpenQuestions(t *testing.T, application *app.App, forgeFileStore types.FileStore) error {
	t.Helper()
	intent := testutil.NewNewsEmailIntent()
	intent.Goal = "Tell me a joke about the weather"
	intent.Trigger = intakemodels.IntentTrigger{Type: intakemodels.IntentTriggerManual}
	intent.SuccessCriteria = nil
	contentHash, err := application.IntentService.IntentHash(intent)
	if err != nil {
		t.Fatalf("could not hash the intent: %v", err)
	}
	intent.Signature = &intakemodels.IntentSignature{SignedBy: "user", SignedAt: testutil.FixedTime, ContentHash: contentHash}
	state := sharedmodels.ProjectState{SchemaVersion: sharedmodels.CurrentProjectStateSchemaVersion,
		Gates: []sharedmodels.GateRecord{{Gate: sharedmodels.GateIntentSigned, Decision: sharedmodels.GateDecisionApproved, DecidedBy: "user"}}}
	if err := sharedrepositories.NewProjectRepository(forgeFileStore).SaveProjectState(&state); err != nil {
		t.Fatalf("could not save the state: %v", err)
	}
	_, err = application.FocusedResearcherService.RunResearch(context.Background(), intent)
	return err
}

// callCheckExamples writes the tests of one check step; the model proposes extra bad examples for it.
func callCheckExamples(_ *testing.T, application *app.App, _ types.FileStore) error {
	spec := &designmodels.WorkflowSpec{
		Nodes: []designmodels.SpecNode{
			{ID: "draft", Kind: designmodels.NodeKindLLM, Out: designmodels.NodeOutput{Schema: "Draft"}},
			{ID: "review", Kind: designmodels.NodeKindCheck, Rules: []string{"non_empty"}, In: map[string]string{"item": "draft.out"}},
		},
		Schemas: map[string]designmodels.JSONSchemaSubset{"Draft": {Type: "object", Required: []string{"text"},
			Properties: map[string]designmodels.JSONSchemaSubset{"text": {Type: "string"}}}}}
	_, err := application.TestGenerationService.GenerateNodeTests(spec, storage.NewMemoryFileStore())
	return err
}

// saveCredentials saves what a login saves in credentials.json.
func saveCredentials(t *testing.T, forgeFileStore types.SecretFileStore, credentials sharedmodels.Credentials) {
	t.Helper()
	if err := sharedrepositories.NewCredentialsRepository(forgeFileStore).SaveCredentials(credentials); err != nil {
		t.Fatalf("could not save the credentials: %v", err)
	}
}
