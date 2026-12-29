package researchrepositories_test

import (
	"strings"
	"testing"

	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/repositories/researchrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// The runs of three Forge processes on one project. Every process has its own run id.
const (
	firstAnswerRunID  = "run-20261128T090000-aaaaaa"
	secondAnswerRunID = "run-20261128T100000-bbbbbb"
	thirdAnswerRunID  = "run-20261128T110000-cccccc"
)

// appendTestAnswer saves one answer with the given question id.
func appendTestAnswer(t *testing.T, repository types.ResearchAnswerRepository, questionID string) {
	t.Helper()
	if err := repository.AppendAnswer(researchmodels.ResearchAnswer{QuestionID: questionID, Status: researchmodels.ResearchAnswerAnswered, Answer: "yes"}); err != nil {
		t.Fatalf("saving the answer to %s failed: %v", questionID, err)
	}
}

// requireAnsweredQuestions fails the test unless the repository finds answers to exactly these questions, in this order.
func requireAnsweredQuestions(t *testing.T, repository types.ResearchAnswerRepository, questionIDs ...string) {
	t.Helper()
	answers, err := repository.FindAnswers()
	if err != nil {
		t.Fatalf("reading the answers failed: %v", err)
	}
	if len(answers) != len(questionIDs) {
		t.Fatalf("expected answers to %v, got %+v", questionIDs, answers)
	}
	for index, questionID := range questionIDs {
		if answers[index].QuestionID != questionID {
			t.Errorf("expected answer %d to be %s, got %+v", index+1, questionID, answers[index])
		}
	}
}

// 013: a later process finds the answers of an earlier one, and its own first answer hides none of them.
func TestALaterRunKeepsTheAnswersOfEarlierRuns(t *testing.T) {
	store := storage.NewMemoryFileStore()
	appendTestAnswer(t, researchrepositories.NewResearchAnswerRepository(store, firstAnswerRunID), "Q1")
	second := researchrepositories.NewResearchAnswerRepository(store, secondAnswerRunID)
	requireAnsweredQuestions(t, second, "Q1")

	appendTestAnswer(t, second, "Q2")
	appendTestAnswer(t, second, "Q3")

	requireAnsweredQuestions(t, second, "Q1", "Q2", "Q3")
	requireAnsweredQuestions(t, researchrepositories.NewResearchAnswerRepository(store, thirdAnswerRunID), "Q1", "Q2", "Q3")
}

// 013: the newest list of unanswered questions counts, also in a later process, and an empty list replaces an older one.
func TestALaterRunFindsTheNewestUnansweredList(t *testing.T) {
	store := storage.NewMemoryFileStore()
	first := researchrepositories.NewResearchAnswerRepository(store, firstAnswerRunID)
	if err := first.SaveUnanswered([]researchmodels.ResearchAnswer{{QuestionID: "Q2", Status: researchmodels.ResearchAnswerUnknown}}); err != nil {
		t.Fatal(err)
	}
	second := researchrepositories.NewResearchAnswerRepository(store, secondAnswerRunID)
	if unanswered, err := second.FindUnanswered(); err != nil || len(unanswered) != 1 || unanswered[0].QuestionID != "Q2" {
		t.Fatalf("expected Q2 of the earlier run, got %+v, %v", unanswered, err)
	}

	if err := second.SaveUnanswered(nil); err != nil {
		t.Fatal(err)
	}

	third := researchrepositories.NewResearchAnswerRepository(store, thirdAnswerRunID)
	if unanswered, err := third.FindUnanswered(); err != nil || len(unanswered) != 0 {
		t.Errorf("expected the newer empty list, got %+v, %v", unanswered, err)
	}
}

// 013: starting from scratch forgets the answers of every run, so no later run can read an old one again.
func TestClearAnswersForgetsTheAnswersOfEveryRun(t *testing.T) {
	store := storage.NewMemoryFileStore()
	for _, runID := range []string{firstAnswerRunID, secondAnswerRunID} {
		repository := researchrepositories.NewResearchAnswerRepository(store, runID)
		appendTestAnswer(t, repository, "Q1")
		if err := repository.SaveUnanswered([]researchmodels.ResearchAnswer{{QuestionID: "Q2"}}); err != nil {
			t.Fatal(err)
		}
	}

	if err := researchrepositories.NewResearchAnswerRepository(store, secondAnswerRunID).ClearAnswers(); err != nil {
		t.Fatalf("ClearAnswers failed: %v", err)
	}

	for _, runID := range []string{firstAnswerRunID, secondAnswerRunID, thirdAnswerRunID} {
		repository := researchrepositories.NewResearchAnswerRepository(store, runID)
		requireAnsweredQuestions(t, repository)
		if unanswered, err := repository.FindUnanswered(); err != nil || len(unanswered) != 0 {
			t.Errorf("expected no unanswered question for %s, got %+v, %v", runID, unanswered, err)
		}
	}
}

// 013: a file of an earlier run that cannot be read is an error, never "no answers yet".
func TestAnswersOfAnEarlierRunThatCannotBeReadAreAnError(t *testing.T) {
	store := storage.NewMemoryFileStore()
	folder := "runs/" + firstAnswerRunID + "/work/research/"
	if err := store.WriteFile(folder+"answers.jsonl", []byte("{}\nnot json\n")); err != nil {
		t.Fatal(err)
	}
	if err := store.WriteFile(folder+"unanswered.json", []byte("not json")); err != nil {
		t.Fatal(err)
	}
	later := researchrepositories.NewResearchAnswerRepository(store, secondAnswerRunID)
	if _, err := later.FindAnswers(); err == nil || !strings.Contains(err.Error(), folder+"answers.jsonl line 2") {
		t.Errorf("expected an error that names line 2 of the earlier run's file, got %v", err)
	}
	if _, err := later.FindUnanswered(); err == nil || !strings.Contains(err.Error(), folder+"unanswered.json") {
		t.Errorf("expected an error that names the earlier run's file, got %v", err)
	}

	failing := researchrepositories.NewResearchAnswerRepository(&testutil.FailingFileStore{}, secondAnswerRunID)
	if _, err := failing.FindAnswers(); err == nil {
		t.Error("expected FindAnswers to return the read error")
	}
	if _, err := failing.FindUnanswered(); err == nil {
		t.Error("expected FindUnanswered to return the read error")
	}
	if err := failing.AppendAnswer(researchmodels.ResearchAnswer{QuestionID: "Q1"}); err == nil {
		t.Error("expected AppendAnswer to return the store's error")
	}
	if err := failing.ClearAnswers(); err == nil {
		t.Error("expected ClearAnswers to return the store's error")
	}
}
