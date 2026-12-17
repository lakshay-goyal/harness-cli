package agent_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	agent "harness_cli/internal/services/agent"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/requests"
	"harness_cli/internal/testutil"
)

// newFrameworkCheckToolbox builds a toolbox whose services are missing: a tool that passes the check would panic.
func newFrameworkCheckToolbox(t *testing.T, changeService types.FrameworkChangeService) *agent.Toolbox {
	t.Helper()
	return agent.NewToolbox(types.ToolboxDependencies{
		FrameworkChangeService: changeService,
		IntentService:          &frameworkSignIntentService{},
		Logger:                 testutil.DiscardLogger(),
	}, types.ToolboxSettings{ProjectDirectory: t.TempDir()})
}

// frameworkSignIntentService returns one unsigned contract.
type frameworkSignIntentService struct{ types.IntentService }

func (service *frameworkSignIntentService) GetIntent() (*intakemodels.IntentContract, error) {
	return testutil.NewXPostingIntent(), nil
}

// refusingPrompter answers no and keeps the questions.
type refusingPrompter struct{ questions []sharedmodels.Question }

func (prompter *refusingPrompter) Ask(question sharedmodels.Question) (sharedmodels.Answer, error) {
	prompter.questions = append(prompter.questions, question)
	return sharedmodels.Answer{QuestionID: question.ID, Values: []string{sharedmodels.ConfirmAnswerNo}}, nil
}

// T6: every stage tool asks the person in the chat first, and does nothing when the framework does not match.
func TestStageToolsCheckTheFrameworkWithThePersonFirst(t *testing.T) {
	stageTools := []string{"run_research", "decide_gaps", "run_design", "repair_spec", "run_build", "run_verify", "run_simulation", "collect_acceptance"}
	for _, toolName := range stageTools {
		t.Run(toolName, func(t *testing.T) {
			changeService := &testutil.FakeFrameworkChangeService{CheckError: sharederrors.NewErrFrameworkMismatch("n8n", "crewai")}
			toolbox := newFrameworkCheckToolbox(t, changeService)
			prompter := &refusingPrompter{}

			result := toolbox.Run(context.Background(), types.ToolCall{ID: "call", Name: toolName}, prompter)

			if !result.IsError || !strings.Contains(result.Text, sharederrors.NewErrFrameworkMismatch("n8n", "crewai").Error()) {
				t.Errorf("result = %+v, want the mismatch error", result)
			}
			if len(changeService.Prompters) != 1 || changeService.Prompters[0] != types.Prompter(prompter) {
				t.Errorf("checked with %v, want once with the chat's prompter", changeService.Prompters)
			}
		})
	}
}

// A tool that only reads works while the framework does not match.
func TestReadingToolsAreNotStoppedByTheFrameworkCheck(t *testing.T) {
	changeService := &testutil.FakeFrameworkChangeService{CheckError: sharederrors.NewErrFrameworkMismatch("n8n", "crewai")}
	toolbox := newFrameworkCheckToolbox(t, changeService)

	result := toolbox.Run(context.Background(), types.ToolCall{ID: "call", Name: "list_project_files"}, &refusingPrompter{})

	if result.IsError || len(changeService.Prompters) != 0 {
		t.Errorf("result = %+v, checks = %d; want a listing and no check", result, len(changeService.Prompters))
	}
}

// The sign question in the chat shows the framework the signature fixes.
func TestSignIntentShowsTheFramework(t *testing.T) {
	toolbox := newFrameworkCheckToolbox(t, &testutil.FakeFrameworkChangeService{SignFramework: "python"})
	prompter := &refusingPrompter{}

	toolbox.Run(context.Background(), types.ToolCall{ID: "call", Name: "sign_intent"}, prompter)

	if len(prompter.questions) != 1 || !strings.Contains(prompter.questions[0].Why, "Framework: python (from your login)") {
		t.Errorf("questions = %+v, want the framework line in the sign question", prompter.questions)
	}
}

// signedContractService returns a contract signed for python; an edited one no longer matches its signature.
type signedContractService struct {
	types.IntentService
	isEdited bool
}

func (service *signedContractService) GetIntent() (*intakemodels.IntentContract, error) {
	intent := testutil.NewXPostingIntent()
	intent.Signature = &intakemodels.IntentSignature{SignedBy: "user", ContentHash: "signed-hash"}
	return intent, nil
}

func (service *signedContractService) DescribeIntent() (intakemodels.IntentDescription, error) {
	intent, err := service.GetIntent()
	return intakemodels.IntentDescription{Intent: intent, SignatureMatches: !service.isEdited}, err
}

// signRecordingIntakeService counts the signatures.
type signRecordingIntakeService struct {
	types.IntakeService
	signCount int
	requests  []requests.SignIntentRequest
}

func (service *signRecordingIntakeService) SignIntent(_ context.Context, request requests.SignIntentRequest) (*intakemodels.IntentContract, error) {
	service.signCount++
	service.requests = append(service.requests, request)
	return testutil.NewXPostingIntent(), nil
}

// newSignToolbox builds a toolbox whose contract is already signed.
func newSignToolbox(t *testing.T, changeService types.FrameworkChangeService, isEdited bool) (*agent.Toolbox, *signRecordingIntakeService) {
	t.Helper()
	intakeService := &signRecordingIntakeService{}
	toolbox := agent.NewToolbox(types.ToolboxDependencies{
		FrameworkChangeService: changeService,
		IntentService:          &signedContractService{isEdited: isEdited},
		IntakeService:          intakeService,
		Logger:                 testutil.DiscardLogger(),
	}, types.ToolboxSettings{ProjectDirectory: t.TempDir()})
	return toolbox, intakeService
}

// m6: sign_intent on a signed contract asks the same framework question as every stage, and no second sign question
// with a framework it would not sign.
func TestSignIntentOnASignedContractGoesThroughTheFrameworkQuestion(t *testing.T) {
	t.Run("the framework was changed and the person says no", func(t *testing.T) {
		changeService := &testutil.FakeFrameworkChangeService{CheckError: sharederrors.NewErrFrameworkMismatch("n8n", "python"), SignFramework: "python"}
		toolbox, intakeService := newSignToolbox(t, changeService, false)
		prompter := &refusingPrompter{}

		result := toolbox.Run(context.Background(), types.ToolCall{ID: "call", Name: "sign_intent"}, prompter)

		if !result.IsError || !strings.Contains(result.Text, sharederrors.NewErrFrameworkMismatch("n8n", "python").Error()) {
			t.Errorf("result = %+v, want the mismatch error", result)
		}
		if len(changeService.Prompters) != 1 || changeService.Prompters[0] != types.Prompter(prompter) {
			t.Errorf("checked with %v, want once with the chat's prompter", changeService.Prompters)
		}
		if len(prompter.questions) != 0 || intakeService.signCount != 0 {
			t.Errorf("questions = %+v, signatures = %d; want none", prompter.questions, intakeService.signCount)
		}
	})

	t.Run("the check passes", func(t *testing.T) {
		toolbox, intakeService := newSignToolbox(t, &testutil.FakeFrameworkChangeService{SignFramework: "python"}, false)
		prompter := &refusingPrompter{}

		result := toolbox.Run(context.Background(), types.ToolCall{ID: "call", Name: "sign_intent"}, prompter)

		if result.IsError || len(prompter.questions) != 0 || intakeService.signCount != 1 {
			t.Errorf("result = %+v, questions = %+v, sign calls = %d; want the signed contract and no question", result, prompter.questions, intakeService.signCount)
		}
	})
}

// A signed contract that was edited is signed again the normal way: the person reads the question first.
func TestSignIntentOnAnEditedContractAsksTheSignQuestion(t *testing.T) {
	changeService := &testutil.FakeFrameworkChangeService{SignFramework: "python"}
	toolbox, intakeService := newSignToolbox(t, changeService, true)
	prompter := &refusingPrompter{}

	toolbox.Run(context.Background(), types.ToolCall{ID: "call", Name: "sign_intent"}, prompter)

	if len(prompter.questions) != 1 || intakeService.signCount != 0 || len(changeService.Prompters) != 0 {
		t.Errorf("questions = %+v, signatures = %d, checks = %d; want one sign question only", prompter.questions, intakeService.signCount, len(changeService.Prompters))
	}
}

// savedFrameworkConfig is a config with a framework fixed at login.
type savedFrameworkConfig struct{ types.ProjectConfigService }

func (savedFrameworkConfig) LoadConfig() (*sharedmodels.ProjectConfig, error) {
	return &sharedmodels.ProjectConfig{Framework: "crewai"}, nil
}

// m5: start_project refuses another framework before it creates the project: the project services here are missing,
// so going on would panic.
func TestStartProjectRefusesAnotherFrameworkBeforeItCreatesTheProject(t *testing.T) {
	toolbox := agent.NewToolbox(types.ToolboxDependencies{ConfigService: savedFrameworkConfig{}, Logger: testutil.DiscardLogger()},
		types.ToolboxSettings{ProjectDirectory: t.TempDir()})
	call := types.ToolCall{ID: "call", Name: "start_project", Arguments: `{"goal":"post to X every day","change_answers":[{"slot":" Framework ","answer":"PYTHON"}]}`}

	result := toolbox.Run(context.Background(), call, &refusingPrompter{})

	if !result.IsError || !strings.Contains(result.Text, "Framework for this project: crewai. It cannot be changed here.") {
		t.Errorf("result = %+v, want the fixed-framework message", result)
	}
}

// runningPhaseService is a project that exists.
type runningPhaseService struct{ types.PhaseService }

func (runningPhaseService) CurrentState() (*sharedmodels.ProjectState, error) {
	return &sharedmodels.ProjectState{Goal: "post to X", Phase: sharedmodels.PhaseMonitor}, nil
}

// newestRunQueryService returns one newest run.
type newestRunQueryService struct {
	types.RunQueryService
	run deploymodels.RunIndexEntry
}

func (service newestRunQueryService) ListRuns(int) ([]deploymodels.RunIndexEntry, error) {
	return []deploymodels.RunIndexEntry{service.run}, nil
}

// m4: the user only talks to the agent, so project_status tells the agent about a scheduled run that was stopped.
func TestProjectStatusShowsAStoppedScheduledRun(t *testing.T) {
	statusOf := func(run deploymodels.RunIndexEntry) string {
		toolbox := agent.NewToolbox(types.ToolboxDependencies{PhaseService: runningPhaseService{}, RunQueryService: newestRunQueryService{run: run}, Logger: testutil.DiscardLogger()},
			types.ToolboxSettings{ProjectDirectory: t.TempDir()})
		return toolbox.Run(context.Background(), types.ToolCall{ID: "call", Name: "project_status"}, nil).Text
	}

	stopped := statusOf(deploymodels.RunIndexEntry{RunID: "run-2", Status: deploymodels.RunStatusRefused, Reason: "the signed contract is for n8n"})
	succeeded := statusOf(deploymodels.RunIndexEntry{RunID: "run-3", Status: deploymodels.RunStatusSucceeded})

	if !strings.Contains(stopped, "run-2") || !strings.Contains(stopped, "the signed contract is for n8n") {
		t.Errorf("status = %s, want the stopped run and its reason", stopped)
	}
	if strings.Contains(succeeded, "stopped_run") {
		t.Errorf("status = %s, want no stopped run", succeeded)
	}
}

// brokenRunQueryService cannot read the run index.
type brokenRunQueryService struct{ types.RunQueryService }

func (brokenRunQueryService) ListRuns(int) ([]deploymodels.RunIndexEntry, error) {
	return nil, errors.New("deploy/runs.jsonl line 7 is cut off")
}

// F03: one torn line of the run index never hides the project's status from the agent; the status says the runs
// could not be read.
func TestProjectStatusSaysThatTheRunsCannotBeRead(t *testing.T) {
	toolbox := agent.NewToolbox(types.ToolboxDependencies{PhaseService: runningPhaseService{}, RunQueryService: brokenRunQueryService{}, Logger: testutil.DiscardLogger()},
		types.ToolboxSettings{ProjectDirectory: t.TempDir()})

	result := toolbox.Run(context.Background(), types.ToolCall{ID: "call", Name: "project_status"}, nil)

	if result.IsError || !strings.Contains(result.Text, "post to X") || !strings.Contains(result.Text, "runs_error") || !strings.Contains(result.Text, "line 7 is cut off") {
		t.Errorf("result = %+v, want the status and runs_error", result)
	}
}

// D62, D63: project_status carries the framework notice when config.json disagrees, and nothing when it agrees.
func TestProjectStatusCarriesTheFrameworkNoticeOnlyWhenConfigDisagrees(t *testing.T) {
	statusOf := func(notice string) string {
		changeService := &testutil.FakeFrameworkChangeService{Notice: notice}
		toolbox := agent.NewToolbox(types.ToolboxDependencies{PhaseService: runningPhaseService{}, FrameworkChangeService: changeService, Logger: testutil.DiscardLogger()},
			types.ToolboxSettings{ProjectDirectory: t.TempDir()})
		return toolbox.Run(context.Background(), types.ToolCall{ID: "call", Name: "project_status"}, nil).Text
	}

	if disagreeing := statusOf("Framework  typescript (signed) · config.json says python"); !strings.Contains(disagreeing, "framework_notice") || !strings.Contains(disagreeing, "config.json says python") {
		t.Errorf("status = %s, want framework_notice", disagreeing)
	}
	if agreeing := statusOf(""); strings.Contains(agreeing, "framework_notice") {
		t.Errorf("status = %s, want no framework_notice", agreeing)
	}
}

// confirmingPrompter says yes (or the answer it is given) and keeps the questions.
type confirmingPrompter struct {
	answer    string
	questions []sharedmodels.Question
}

func (prompter *confirmingPrompter) Ask(question sharedmodels.Question) (sharedmodels.Answer, error) {
	prompter.questions = append(prompter.questions, question)
	return sharedmodels.Answer{QuestionID: question.ID, Values: []string{prompter.answer}}, nil
}

// newUnsignedSignToolbox builds a toolbox whose contract is a draft, with a recording intake service.
func newUnsignedSignToolbox(t *testing.T, changeService types.FrameworkChangeService) (*agent.Toolbox, *signRecordingIntakeService) {
	t.Helper()
	intakeService := &signRecordingIntakeService{}
	toolbox := agent.NewToolbox(types.ToolboxDependencies{
		FrameworkChangeService: changeService,
		IntentService:          &frameworkSignIntentService{},
		IntakeService:          intakeService,
		Logger:                 testutil.DiscardLogger(),
	}, types.ToolboxSettings{ProjectDirectory: t.TempDir()})
	return toolbox, intakeService
}

// F1, F2: a yes in the chat confirms the framework the sign question showed, and signing gets the chat's prompter.
func TestSignIntentAfterAYesConfirmsTheFrameworkThatWasShown(t *testing.T) {
	toolbox, intakeService := newUnsignedSignToolbox(t, &testutil.FakeFrameworkChangeService{SignFramework: "python"})
	prompter := &confirmingPrompter{answer: sharedmodels.ConfirmAnswerYes}

	result := toolbox.Run(context.Background(), types.ToolCall{ID: "call", Name: "sign_intent"}, prompter)

	if result.IsError || len(intakeService.requests) != 1 {
		t.Fatalf("result = %+v, sign requests = %d; want one signature", result, len(intakeService.requests))
	}
	if request := intakeService.requests[0]; request.ConfirmedFramework != "python" || request.Prompter != requests.SignQuestioner(prompter) {
		t.Errorf("sign request = %+v, want the confirmed framework python and the chat's prompter", request)
	}
}

// F2: a no in the chat signs nothing.
func TestSignIntentAfterANoSignsNothing(t *testing.T) {
	toolbox, intakeService := newUnsignedSignToolbox(t, &testutil.FakeFrameworkChangeService{SignFramework: "python"})

	toolbox.Run(context.Background(), types.ToolCall{ID: "call", Name: "sign_intent"}, &confirmingPrompter{answer: sharedmodels.ConfirmAnswerNo})

	if intakeService.signCount != 0 {
		t.Errorf("sign calls = %d, want none after a no", intakeService.signCount)
	}
}

// F2: a contract that is signed already was not asked about, so no framework is confirmed, and signing still gets the
// prompter to ask about a changed config.
func TestSignIntentOnASignedContractConfirmsNoFramework(t *testing.T) {
	toolbox, intakeService := newSignToolbox(t, &testutil.FakeFrameworkChangeService{SignFramework: "python"}, false)
	prompter := &refusingPrompter{}

	toolbox.Run(context.Background(), types.ToolCall{ID: "call", Name: "sign_intent"}, prompter)

	if len(intakeService.requests) != 1 || intakeService.requests[0].ConfirmedFramework != "" || intakeService.requests[0].Prompter != requests.SignQuestioner(prompter) {
		t.Errorf("sign requests = %+v, want no confirmed framework and the chat's prompter", intakeService.requests)
	}
}

// N2: with no framework in config.json the chat's sign question makes no claim about the login.
func TestSignIntentMakesNoLoginClaimWithoutAConfigFramework(t *testing.T) {
	toolbox := newFrameworkCheckToolbox(t, &testutil.FakeFrameworkChangeService{SignFramework: "python", SignNotFromLogin: true})
	prompter := &refusingPrompter{}

	toolbox.Run(context.Background(), types.ToolCall{ID: "call", Name: "sign_intent"}, prompter)

	if len(prompter.questions) != 1 || strings.Contains(prompter.questions[0].Why, "from your login") || !strings.Contains(prompter.questions[0].Why, "Framework: python") {
		t.Errorf("questions = %+v, want a framework line without the login claim", prompter.questions)
	}
}

// nonPersonSignPrompter answers like an answer file and never asks a person.
type nonPersonSignPrompter struct {
	answer    string
	questions []sharedmodels.Question
}

// Ask records the question and returns the scripted value.
func (prompter *nonPersonSignPrompter) Ask(question sharedmodels.Question) (sharedmodels.Answer, error) {
	prompter.questions = append(prompter.questions, question)
	return sharedmodels.Answer{QuestionID: question.ID, Values: []string{prompter.answer}}, nil
}

// F4: use 4 from a non-person prompter never changes the saved difficulty or signs the draft.
func TestSignIntentUseFourFromANonPersonChangesNothing(t *testing.T) {
	phaseService := newAgentPhaseServiceWithNumber(t, 2)
	intakeService := &signRecordingIntakeService{}
	toolbox := agent.NewToolbox(types.ToolboxDependencies{
		FrameworkChangeService: &testutil.FakeFrameworkChangeService{SignFramework: "python"},
		IntentService:          &frameworkSignIntentService{},
		IntakeService:          intakeService,
		PhaseService:           phaseService,
		Logger:                 testutil.DiscardLogger(),
	}, types.ToolboxSettings{ProjectDirectory: t.TempDir()})
	prompter := &nonPersonSignPrompter{answer: "use 4"}

	result := toolbox.Run(context.Background(), types.ToolCall{ID: "call", Name: "sign_intent"}, prompter)

	if result.IsError || intakeService.signCount != 0 || len(prompter.questions) != 1 {
		t.Fatalf("result = %+v, signs = %d, questions = %d; want unsigned", result, intakeService.signCount, len(prompter.questions))
	}
	state, err := phaseService.CurrentState()
	if err != nil || state == nil || state.Difficulty == nil || state.Difficulty.Number != 2 {
		t.Errorf("difficulty changed by a non-person answer: %+v, %v", state, err)
	}
}
