package researcherrors_test

import (
	"strings"
	"testing"

	"harness_cli/internal/apperrors/researcherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/types"
)

func requireMessageHas(t *testing.T, message string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(message, want) {
			t.Errorf("message %q misses %q", message, want)
		}
	}
}

func TestNoVerifiedClaimsWithNoWebActionsPointsAtTheNetwork(t *testing.T) {
	err := researcherrors.NewErrNoVerifiedClaimsWithDetails(types.NoVerifiedClaimsDetails{
		UnansweredQuestionCount: 4, WebActionsKnown: true, WebActionCount: 0,
		UnansweredQuestions: []string{"Which rate limit applies?", "Is login needed?"},
	})

	message := err.Error()

	requireMessageHas(t, message, "4 research questions stayed unanswered", "0 web actions were made",
		"Which rate limit applies?", "Is login needed?",
		"research could not read any page; check the network or the research tools, then run research again")
	if strings.Contains(message, "start_project") {
		t.Errorf("message %q must not send the person to start_project when no page was read", message)
	}
}

func TestNoVerifiedClaimsWithUnknownWebActionsNeverBlamesTheNetwork(t *testing.T) {
	err := researcherrors.NewErrNoVerifiedClaimsWithDetails(types.NoVerifiedClaimsDetails{
		UnansweredQuestionCount: 2, WebActionsKnown: false, UnansweredQuestions: []string{"q1"},
	})

	message := err.Error()

	requireMessageHas(t, message, "2 research questions stayed unanswered", "start_project")
	if strings.Contains(message, "network") || strings.Contains(message, "web action") {
		t.Errorf("message %q must not mention the network or web actions when they are unknown", message)
	}
}

func TestNoVerifiedClaimsWithWebActionsAsksForThePersonsInput(t *testing.T) {
	err := researcherrors.NewErrNoVerifiedClaimsWithDetails(types.NoVerifiedClaimsDetails{
		UnansweredQuestionCount: 5, WebActionsKnown: true, WebActionCount: 12,
		UnansweredQuestions: []string{"q1", "q2", "q3", "q4", "q5"},
	})

	message := err.Error()

	requireMessageHas(t, message, "5 research questions stayed unanswered", "12 web actions were made", "q1; q2; q3",
		"the open questions need the person's input: answer them, or change the goal or answers with start_project, before running research again")
	if strings.Contains(message, "q4") || strings.Contains(message, "check the network") {
		t.Errorf("message %q lists more than 3 questions or blames the network", message)
	}
}

func TestNoVerifiedClaimsUsesSingularNouns(t *testing.T) {
	err := researcherrors.NewErrNoVerifiedClaimsWithDetails(types.NoVerifiedClaimsDetails{
		UnansweredQuestionCount: 1, WebActionsKnown: true, WebActionCount: 1, UnansweredQuestions: []string{"q1"},
	})

	requireMessageHas(t, err.Error(), "1 research question stayed unanswered", "1 web action was made")
}

func TestNoVerifiedClaimsWithClaimsButNoneVerifiedSaysSo(t *testing.T) {
	err := researcherrors.NewErrNoVerifiedClaimsWithDetails(types.NoVerifiedClaimsDetails{
		ClaimCount: 6, WebActionsKnown: true, WebActionCount: 0,
	})

	message := err.Error()

	requireMessageHas(t, message, "research found 6 claims but none could be verified", "before running research again")
	if strings.Contains(message, "check the network") {
		t.Errorf("message %q must not blame the network when claims exist", message)
	}
	one := researcherrors.NewErrNoVerifiedClaimsWithDetails(types.NoVerifiedClaimsDetails{ClaimCount: 1})
	requireMessageHas(t, one.Error(), "research found 1 claim but none")
}

func TestNoVerifiedClaimsWithNothingKnownKeepsThePlainMessage(t *testing.T) {
	err := researcherrors.NewErrNoVerifiedClaimsWithDetails(types.NoVerifiedClaimsDetails{})

	if err.Error() != researcherrors.NewErrNoVerifiedClaims().Error() {
		t.Errorf("message = %q, want the plain message", err.Error())
	}
}

func TestNoVerifiedClaimsShortensLongQuestionsByCharactersAndKeepsCodes(t *testing.T) {
	longGerman := strings.Repeat("größe ", 40)
	err := researcherrors.NewErrNoVerifiedClaimsWithDetails(types.NoVerifiedClaimsDetails{
		UnansweredQuestionCount: 1, UnansweredQuestions: []string{longGerman, strings.Repeat("日本語", 60)},
	})

	message := err.Error()

	if !strings.Contains(message, "...") || strings.Contains(message, strings.Repeat("größe ", 30)) {
		t.Errorf("message %q must cut the long question", message)
	}
	if strings.ToValidUTF8(message, "�") != message {
		t.Errorf("message %q was cut inside a character", message)
	}
	coder, isCoder := err.(interface {
		ExitCode() int
		ErrorCode() string
	})
	if !isCoder || coder.ExitCode() != sharederrors.ExitCodeBlocked || coder.ErrorCode() != "no_verified_claims" {
		t.Errorf("error %v must keep the blocked exit code and no_verified_claims", err)
	}
}

func TestNoVerifiedClaimsWithClaimsAndUnansweredQuestionsNeverBlamesTheNetwork(t *testing.T) {
	err := researcherrors.NewErrNoVerifiedClaimsWithDetails(types.NoVerifiedClaimsDetails{
		ClaimCount: 3, UnansweredQuestionCount: 2, WebActionsKnown: true, WebActionCount: 0, UnansweredQuestions: []string{"q1"},
	})

	message := err.Error()

	requireMessageHas(t, message, "2 research questions stayed unanswered", "research saved 3 claims but none could be verified", "start_project")
	if strings.Contains(message, "network") || strings.Contains(message, "could not read any page") {
		t.Errorf("message %q blames the network although claims exist", message)
	}
}
