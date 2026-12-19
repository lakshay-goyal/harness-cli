package simulate_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"harness_cli/internal/apperrors/simulateerrors"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/simulate"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// fakeN8nImageInstaller records pulls and answers whether the image is missing.
type fakeN8nImageInstaller struct {
	missing   bool
	pullError error
	pulls     int
}

func (installer *fakeN8nImageInstaller) ImageName() string { return "n8nio/n8n:2.50.14" }
func (installer *fakeN8nImageInstaller) ImageMissing(context.Context) bool {
	return installer.missing
}
func (installer *fakeN8nImageInstaller) PullImage(context.Context) error {
	installer.pulls++
	return installer.pullError
}

// fakeImageIntentService returns one intent; the service only calls GetIntent.
type fakeImageIntentService struct {
	types.IntentService
	intent *intakemodels.IntentContract
}

func (service *fakeImageIntentService) GetIntent() (*intakemodels.IntentContract, error) {
	return service.intent, nil
}

// personPrompter answers every question with one value and says a person reads it.
type personPrompter struct {
	answer string
	asked  []sharedmodels.Question
}

func (prompter *personPrompter) Ask(question sharedmodels.Question) (sharedmodels.Answer, error) {
	prompter.asked = append(prompter.asked, question)
	return sharedmodels.Answer{QuestionID: question.ID, Values: []string{prompter.answer}}, nil
}
func (prompter *personPrompter) AsksPerson() bool { return true }

func n8nIntent(framework string) *intakemodels.IntentContract {
	return &intakemodels.IntentContract{Target: &sharedmodels.ProductTarget{Framework: framework}}
}

// The trial run: verify of an n8n workflow stopped because the pinned image was missing, and nothing in Forge could
// download it. Now the person is asked once and Forge downloads it on yes.
func TestN8nImageServiceAsksAndDownloadsTheMissingImage(t *testing.T) {
	testCases := []struct {
		name      string
		framework string
		missing   bool
		answer    string
		wantAsked bool
		wantPulls int
	}{
		{name: "missing image, yes", framework: "n8n", missing: true, answer: "yes", wantAsked: true, wantPulls: 1},
		{name: "missing image, no", framework: "n8n", missing: true, answer: "no", wantAsked: true, wantPulls: 0},
		{name: "image present", framework: "n8n", missing: false, answer: "yes", wantAsked: false, wantPulls: 0},
		{name: "another framework", framework: "typescript", missing: true, answer: "yes", wantAsked: false, wantPulls: 0},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			installer := &fakeN8nImageInstaller{missing: testCase.missing}
			service := simulate.NewN8nImageService(installer, &fakeImageIntentService{intent: n8nIntent(testCase.framework)}, testutil.DiscardLogger())
			prompter := &personPrompter{answer: testCase.answer}

			err := service.OfferImageDownload(context.Background(), prompter)

			if err != nil {
				t.Fatalf("OfferImageDownload: %v", err)
			}
			if (len(prompter.asked) == 1) != testCase.wantAsked || installer.pulls != testCase.wantPulls {
				t.Errorf("asked %d, pulls %d; want asked %v, pulls %d", len(prompter.asked), installer.pulls, testCase.wantAsked, testCase.wantPulls)
			}
		})
	}
}

func TestN8nImageServiceNamesTheNextStepWhenTheDownloadFails(t *testing.T) {
	installer := &fakeN8nImageInstaller{missing: true, pullError: errors.New("no network")}
	service := simulate.NewN8nImageService(installer, &fakeImageIntentService{intent: n8nIntent("n8n")}, testutil.DiscardLogger())

	err := service.OfferImageDownload(context.Background(), &personPrompter{answer: "yes"})

	var failed *simulateerrors.ErrN8nImageDownloadFailed
	if !errors.As(err, &failed) || !strings.Contains(err.Error(), "(run_verify)") {
		t.Errorf("err = %v, want ErrN8nImageDownloadFailed naming run_verify", err)
	}
}

func TestN8nImageServiceNeverAsksWithoutAPerson(t *testing.T) {
	installer := &fakeN8nImageInstaller{missing: true}
	service := simulate.NewN8nImageService(installer, &fakeImageIntentService{intent: n8nIntent("n8n")}, testutil.DiscardLogger())

	err := service.OfferImageDownload(context.Background(), &testutil.FakeQuestionPrompter{AnswerValues: []string{"yes"}})

	if err != nil || installer.pulls != 0 {
		t.Errorf("err = %v, pulls = %d; want nothing done without a person", err, installer.pulls)
	}
}
