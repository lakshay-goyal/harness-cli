package research_test

import (
	"errors"
	"io/fs"
	"strings"
	"testing"

	"harness_cli/internal/apperrors/researcherrors"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/repositories/researchrepositories"
	research "harness_cli/internal/services/research"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"

	"log/slog"
)

// gapServiceWithResearchDetails rebuilds the harness's gap service with the answer and facet progress repositories.
func gapServiceWithResearchDetails(harness *gapTestHarness) (types.GapService, types.ResearchAnswerRepository, types.FacetProgressRepository) {
	answers := researchrepositories.NewResearchAnswerRepository(harness.store)
	progress := researchrepositories.NewFacetProgressRepository(harness.store)
	return gapServiceWithRepositories(harness, answers, progress), answers, progress
}

// gapServiceWithRepositories builds the harness's gap service with the given repositories (nil is allowed).
func gapServiceWithRepositories(harness *gapTestHarness, answers types.ResearchAnswerRepository, progress types.FacetProgressRepository) types.GapService {
	return research.NewGapService(types.GapDependencies{
		PhaseService: harness.phaseService, IntentService: harness.intents, ResearchRepository: harness.researchRepository,
		ProfileService: harness.profiles, CoreAdapter: harness.core, EventSink: harness.sink,
		FrameworkChangeService: &testutil.FakeFrameworkChangeService{},
		AnswerRepository:       answers, FacetProgressRepository: progress,
	}, types.GapSettings{WorkingDirectory: gapTestWorkingDirectory}, slog.New(slog.NewTextHandler(harness.logOutput, nil)), testutil.FixedClock())
}

// failingAnswerRepository fails FindUnanswered.
type failingAnswerRepository struct{ types.ResearchAnswerRepository }

// FindUnanswered always fails.
func (failingAnswerRepository) FindUnanswered() ([]researchmodels.ResearchAnswer, error) {
	return nil, errors.New("unanswered.json is broken")
}

// failingProgressRepository fails or reports a missing file, as set.
type failingProgressRepository struct {
	types.FacetProgressRepository
	err error
}

// FindFacetProgress returns the set error.
func (repository failingProgressRepository) FindFacetProgress() (*researchmodels.FacetProgress, error) {
	return nil, repository.err
}

// savedUnanswered saves one unanswered question.
func savedUnanswered(t *testing.T, answers types.ResearchAnswerRepository) {
	t.Helper()
	requireNoError(t, answers.SaveUnanswered([]researchmodels.ResearchAnswer{
		{QuestionID: "Q1", Question: "Which rate limit applies?", Status: researchmodels.ResearchAnswerUnknown},
		{QuestionID: "Q2", Status: researchmodels.ResearchAnswerUnknown},
	}), "saving unanswered")
}

// savedFacetProgress saves facets that ran and used the given web calls.
func savedFacetProgress(t *testing.T, progress types.FacetProgressRepository, webCalls ...int) {
	t.Helper()
	records := []researchmodels.FacetRecord{}
	for _, calls := range webCalls {
		records = append(records, researchmodels.FacetRecord{Facet: "facet", Attempts: 1, WebCallsUsed: calls})
	}
	requireNoError(t, progress.SaveFacetProgress(&researchmodels.FacetProgress{SchemaVersion: researchmodels.CurrentFacetProgressSchemaVersion, Facets: records}), "saving facet progress")
}

func TestAnalyzeGapsWithNoClaimsAndNoWebActionsSaysResearchCouldNotReadAnyPage(t *testing.T) {
	harness := newGapTestHarness(t, gapTestOptions{})
	service, answers, progress := gapServiceWithResearchDetails(harness)
	savedUnanswered(t, answers)
	savedFacetProgress(t, progress, 0, 0)

	_, err := service.AnalyzeGaps(t.Context())

	var noClaimsError *researcherrors.ErrNoVerifiedClaims
	if !errors.As(err, &noClaimsError) {
		t.Fatalf("expected ErrNoVerifiedClaims, got %v", err)
	}
	if noClaimsError.UnansweredQuestionCount != 2 || noClaimsError.WebActionCount != 0 || !noClaimsError.WebActionsKnown {
		t.Errorf("details = %+v; want 2 unanswered, 0 known web actions", noClaimsError)
	}
	for _, want := range []string{"2 research questions stayed unanswered", "0 web actions were made", "Which rate limit applies?", "Q2", "could not read any page"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("message %q misses %q", err.Error(), want)
		}
	}
	if record := harness.researchRecord(t); record.BlockedReason != gapTestBlockNoClaims {
		t.Errorf("blocked reason = %q, want the unchanged %q", record.BlockedReason, gapTestBlockNoClaims)
	}
}

func TestAnalyzeGapsWithNoClaimsAfterWebActionsAsksForThePersonsInput(t *testing.T) {
	harness := newGapTestHarness(t, gapTestOptions{})
	service, answers, progress := gapServiceWithResearchDetails(harness)
	savedUnanswered(t, answers)
	savedFacetProgress(t, progress, 4, 3)

	_, err := service.AnalyzeGaps(t.Context())

	for _, want := range []string{"2 research questions stayed unanswered", "7 web actions were made", "Which rate limit applies?", "start_project"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("error %v misses %q", err, want)
		}
	}
	if err != nil && strings.Contains(err.Error(), "check the network") {
		t.Errorf("error %q blames the network although web actions were made", err.Error())
	}
}

func TestAnalyzeGapsWithAMissingFacetFileNeverBlamesTheNetwork(t *testing.T) {
	harness := newGapTestHarness(t, gapTestOptions{})
	service, answers, _ := gapServiceWithResearchDetails(harness)
	savedUnanswered(t, answers)

	_, err := service.AnalyzeGaps(t.Context())

	if err == nil || !strings.Contains(err.Error(), "2 research questions stayed unanswered") || !strings.Contains(err.Error(), "start_project") {
		t.Fatalf("error = %v, want the unanswered questions and the person's input", err)
	}
	if strings.Contains(err.Error(), "network") || strings.Contains(err.Error(), "web action") {
		t.Errorf("error %q must not mention the network or web actions without facet progress", err.Error())
	}
}

func TestAnalyzeGapsMissingFacetFileMeansZeroWebActionsKnownNothing(t *testing.T) {
	harness := newGapTestHarness(t, gapTestOptions{})
	answers := researchrepositories.NewResearchAnswerRepository(harness.store)
	savedUnanswered(t, answers)
	service := gapServiceWithRepositories(harness, answers, failingProgressRepository{err: fs.ErrNotExist})

	_, err := service.AnalyzeGaps(t.Context())

	var noClaimsError *researcherrors.ErrNoVerifiedClaims
	if !errors.As(err, &noClaimsError) || !noClaimsError.HasResearchDetails || noClaimsError.WebActionsKnown || noClaimsError.WebActionCount != 0 {
		t.Fatalf("error = %+v, want details with 0 unknown web actions", err)
	}
}

func TestAnalyzeGapsWithClaimsButNoneVerifiedSaysResearchFoundThem(t *testing.T) {
	harness := newGapTestHarness(t, gapTestOptions{})
	service, _, progress := gapServiceWithResearchDetails(harness)
	savedFacetProgress(t, progress, 0)
	harness.seedClaims(t, gapTestClaimWithStatus("C1", researchmodels.ClaimStatusUnverified, false), gapTestClaimWithStatus("C2", researchmodels.ClaimStatusRejected, false))

	_, err := service.AnalyzeGaps(t.Context())

	if err == nil || !strings.Contains(err.Error(), "research found 2 claims but none could be verified") {
		t.Fatalf("error = %v, want the claims-found message", err)
	}
	if strings.Contains(err.Error(), "network") {
		t.Errorf("error %q must not blame the network when claims exist", err.Error())
	}
}

func TestAnalyzeGapsKeepsTheOriginalErrorWhenResearchDetailsCannotBeRead(t *testing.T) {
	plainMessage := researcherrors.NewErrNoVerifiedClaims().Error()
	testCases := []struct {
		name        string
		build       func(harness *gapTestHarness) types.GapService
		wantWarning string
	}{
		{"no repositories", func(harness *gapTestHarness) types.GapService { return gapServiceWithRepositories(harness, nil, nil) }, ""},
		{"no answer repository", func(harness *gapTestHarness) types.GapService {
			return gapServiceWithRepositories(harness, nil, researchrepositories.NewFacetProgressRepository(harness.store))
		}, ""},
		{"no progress repository", func(harness *gapTestHarness) types.GapService {
			return gapServiceWithRepositories(harness, researchrepositories.NewResearchAnswerRepository(harness.store), nil)
		}, ""},
		{"unanswered.json fails", func(harness *gapTestHarness) types.GapService {
			return gapServiceWithRepositories(harness, failingAnswerRepository{}, researchrepositories.NewFacetProgressRepository(harness.store))
		}, "reading unanswered.json"},
		{"facets.json fails", func(harness *gapTestHarness) types.GapService {
			return gapServiceWithRepositories(harness, researchrepositories.NewResearchAnswerRepository(harness.store), failingProgressRepository{err: errors.New("facets.json is broken")})
		}, "reading facets.json"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newGapTestHarness(t, gapTestOptions{})

			_, err := testCase.build(harness).AnalyzeGaps(t.Context())

			if err == nil || err.Error() != plainMessage {
				t.Errorf("error = %v, want the original %q", err, plainMessage)
			}
			if testCase.wantWarning != "" && !strings.Contains(harness.logOutput.String(), testCase.wantWarning) {
				t.Errorf("log %q misses the warning %q", harness.logOutput.String(), testCase.wantWarning)
			}
			if testCase.wantWarning != "" && !strings.Contains(harness.logOutput.String(), "level=WARN") {
				t.Errorf("log %q has no WARN line", harness.logOutput.String())
			}
		})
	}
}

func TestAnalyzeGapsKeepsTheJudgeMessageWhenTheJudgeFailed(t *testing.T) {
	harness := newGapTestHarness(t, gapTestOptions{})
	service, answers, _ := gapServiceWithResearchDetails(harness)
	savedUnanswered(t, answers)
	claim := gapTestClaimWithStatus("C1", researchmodels.ClaimStatusUnverified, false)
	claim.UncheckedReason = researchmodels.ClaimUncheckedReasonJudgeError
	harness.seedClaims(t, claim)

	_, err := service.AnalyzeGaps(t.Context())

	if err == nil || !strings.Contains(err.Error(), "the judge could not check 1 claims") || strings.Contains(err.Error(), "unanswered") {
		t.Errorf("error = %v, want the unchanged judge message", err)
	}
}

// 013: the error also names the questions that an earlier Forge process left unanswered.
func TestAnalyzeGapsWithNoClaimsNamesTheUnansweredQuestionsOfAnEarlierProcess(t *testing.T) {
	harness := newGapTestHarness(t, gapTestOptions{})
	savedUnanswered(t, researchrepositories.NewResearchAnswerRepository(harness.store, stoppedRunID))
	service := gapServiceWithRepositories(harness, researchrepositories.NewResearchAnswerRepository(harness.store, laterRunID),
		researchrepositories.NewFacetProgressRepository(harness.store, laterRunID))

	_, err := service.AnalyzeGaps(t.Context())

	if err == nil || !strings.Contains(err.Error(), "2 research questions stayed unanswered") {
		t.Errorf("error = %v, want the 2 unanswered questions of the earlier process", err)
	}
}
