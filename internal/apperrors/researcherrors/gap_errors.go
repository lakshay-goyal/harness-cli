package researcherrors

import (
	"errors"
	"fmt"
	"strings"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/types"
)

// ErrNoVerifiedClaims means research has no verified, fresh claim to build the reference workflow from.
// ClaimsJudgeCouldNotCheck counts the claims left unverified because the judge failed (0 when none).
// When research details are known, the other fields say why research found nothing, so the message does not
// invite a blind retry.
type ErrNoVerifiedClaims struct {
	ClaimsJudgeCouldNotCheck int
	HasResearchDetails       bool
	ClaimCount               int      // claims research saved, none of them verified
	UnansweredQuestionCount  int      // research questions that stayed unanswered
	WebActionsKnown          bool     // true when research progress shows facets that ran
	WebActionCount           int      // web actions the research facets made
	UnansweredQuestions      []string // the first few unanswered questions, short
}

// maxListedUnansweredQuestions is how many unanswered questions the message lists.
const maxListedUnansweredQuestions = 3

// maxListedQuestionLength is the longest, in characters, a listed question gets before it is cut.
const maxListedQuestionLength = 80

// NewErrNoVerifiedClaims creates an ErrNoVerifiedClaims when the judge failed for no claim and nothing is known
// about the research questions.
func NewErrNoVerifiedClaims() error {
	return &ErrNoVerifiedClaims{}
}

// NewErrNoVerifiedClaimsAfterJudgeFailures creates an ErrNoVerifiedClaims that says the judge could not check
// that many claims, so the user fixes the judge or retries instead of starting research over.
func NewErrNoVerifiedClaimsAfterJudgeFailures(claimsJudgeCouldNotCheck int) error {
	return &ErrNoVerifiedClaims{ClaimsJudgeCouldNotCheck: claimsJudgeCouldNotCheck}
}

// NewErrNoVerifiedClaimsWithDetails creates an ErrNoVerifiedClaims that says what research did. Only the first few
// unanswered questions are kept, each cut short.
func NewErrNoVerifiedClaimsWithDetails(details types.NoVerifiedClaimsDetails) error {
	listed := []string{}
	for _, question := range details.UnansweredQuestions {
		if len(listed) == maxListedUnansweredQuestions {
			break
		}
		listed = append(listed, shortenQuestion(question))
	}
	return &ErrNoVerifiedClaims{
		HasResearchDetails: true, ClaimCount: details.ClaimCount, UnansweredQuestionCount: details.UnansweredQuestionCount,
		WebActionsKnown: details.WebActionsKnown, WebActionCount: details.WebActionCount, UnansweredQuestions: listed,
	}
}

// shortenQuestion cuts a long question so the message stays one readable line. It cuts whole characters.
func shortenQuestion(question string) string {
	cleaned := []rune(strings.Join(strings.Fields(question), " "))
	if len(cleaned) <= maxListedQuestionLength {
		return string(cleaned)
	}
	return string(cleaned[:maxListedQuestionLength]) + "..."
}

func (e *ErrNoVerifiedClaims) Error() string {
	if e.ClaimsJudgeCouldNotCheck > 0 {
		return fmt.Sprintf("no verified claims to build the reference workflow from: the judge could not check %d claims; "+
			"fix the judge (codex, or FORGE_JUDGE) or retry later in forge (run_research without from_scratch) instead of starting research over",
			e.ClaimsJudgeCouldNotCheck)
	}
	if e.HasResearchDetails && e.UnansweredQuestionCount > 0 {
		return e.unansweredQuestionsMessage()
	}
	if e.HasResearchDetails && e.ClaimCount > 0 {
		return fmt.Sprintf("no verified claims to build the reference workflow from: research found %s but none could be verified; "+
			"look at why the claims failed verification, or change the goal or answers with start_project, before running research again",
			countNoun(e.ClaimCount, "claim", "claims"))
	}
	return "no verified claims to build the reference workflow from; find out why research saved no claim " +
		"(the network, the research tools or open questions) before running research again"
}

// unansweredQuestionsMessage says which questions stayed open and what to do next: fix the network when no web
// action was made, else answer the open questions.
func (e *ErrNoVerifiedClaims) unansweredQuestionsMessage() string {
	message := "no verified claims to build the reference workflow from: " +
		countNoun(e.UnansweredQuestionCount, "research question", "research questions") + " stayed unanswered"
	if e.ClaimCount > 0 {
		message += ", and research saved " + countNoun(e.ClaimCount, "claim", "claims") + " but none could be verified"
	}
	if e.WebActionsKnown {
		message += " and " + countNoun(e.WebActionCount, "web action", "web actions") + " " + wasOrWere(e.WebActionCount) + " made"
	}
	if len(e.UnansweredQuestions) > 0 {
		message += " (unanswered: " + strings.Join(e.UnansweredQuestions, "; ") + ")"
	}
	if e.WebActionsKnown && e.WebActionCount == 0 && e.ClaimCount == 0 {
		return message + "; research could not read any page; check the network or the research tools, then run research again"
	}
	return message + "; the open questions need the person's input: answer them, or change the goal or answers with start_project, before running research again"
}

// countNoun writes a count with the noun in the right number: "1 claim", "3 claims".
func countNoun(count int, singular string, plural string) string {
	if count == 1 {
		return "1 " + singular
	}
	return fmt.Sprintf("%d %s", count, plural)
}

// wasOrWere is the verb that fits the count.
func wasOrWere(count int) string {
	if count == 1 {
		return "was"
	}
	return "were"
}

func (e *ErrNoVerifiedClaims) ExitCode() int     { return sharederrors.ExitCodeBlocked }
func (e *ErrNoVerifiedClaims) ErrorCode() string { return "no_verified_claims" }

// ErrGapAnalysisFailed means the researcher call of the gap analysis failed or did not complete.
type ErrGapAnalysisFailed struct {
	Reason string
	Err    error
}

// NewErrGapAnalysisFailed creates an ErrGapAnalysisFailed. The reason or the cause may be empty.
func NewErrGapAnalysisFailed(reason string, err error) error {
	return &ErrGapAnalysisFailed{Reason: reason, Err: err}
}

func (e *ErrGapAnalysisFailed) Error() string {
	if e.Reason != "" && e.Err != nil {
		return fmt.Sprintf("gap analysis failed: %s: %v", e.Reason, e.Err)
	}
	if e.Reason != "" {
		return "gap analysis failed: " + e.Reason
	}
	if e.Err != nil {
		return fmt.Sprintf("gap analysis failed: %v", e.Err)
	}
	return "gap analysis failed: no cause was given"
}

func (e *ErrGapAnalysisFailed) Unwrap() error { return e.Err }

// ExitCode returns the exit code of the wrapped error when it has one, else 1.
// ExitCodeFor stops at the outermost error, so this error asks its cause itself.
func (e *ErrGapAnalysisFailed) ExitCode() int {
	var innerExitCoder types.ExitCoder
	if errors.As(e.Err, &innerExitCoder) {
		return innerExitCoder.ExitCode()
	}
	return sharederrors.ExitCodeInternalError
}

func (e *ErrGapAnalysisFailed) ErrorCode() string { return "gap_analysis_failed" }

// ErrGapOutputInvalid means the researcher's structured output broke a rule of the gap output schema.
type ErrGapOutputInvalid struct {
	Path   string
	Reason string
	Err    error
}

// NewErrGapOutputInvalid creates an ErrGapOutputInvalid. The path is empty when the whole output is wrong.
func NewErrGapOutputInvalid(path, reason string, err error) error {
	return &ErrGapOutputInvalid{Path: path, Reason: reason, Err: err}
}

func (e *ErrGapOutputInvalid) Error() string {
	if e.Path == "" {
		return "the researcher returned invalid gap output: " + e.Reason
	}
	return fmt.Sprintf("the researcher returned invalid gap output: %s: %s", e.Path, e.Reason)
}

func (e *ErrGapOutputInvalid) Unwrap() error     { return e.Err }
func (e *ErrGapOutputInvalid) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrGapOutputInvalid) ErrorCode() string { return "gap_output_invalid" }

// ErrMustGapRejected means the user rejected one or more must gaps without an override.
type ErrMustGapRejected struct {
	GapIDs []string
}

// NewErrMustGapRejected creates an ErrMustGapRejected with a copy of the gap ids.
func NewErrMustGapRejected(gapIDs []string) error {
	copiedGapIDs := make([]string, len(gapIDs))
	copy(copiedGapIDs, gapIDs)
	return &ErrMustGapRejected{GapIDs: copiedGapIDs}
}

func (e *ErrMustGapRejected) Error() string {
	const tail = `rejected without an override; the build stays blocked until the gaps are decided again (decide_gaps)`
	if len(e.GapIDs) == 1 {
		return fmt.Sprintf("must gap %s was %s", e.GapIDs[0], tail)
	}
	return fmt.Sprintf("must gaps %s were %s", strings.Join(e.GapIDs, ", "), tail)
}

func (e *ErrMustGapRejected) ExitCode() int     { return sharederrors.ExitCodeBlocked }
func (e *ErrMustGapRejected) ErrorCode() string { return "must_gap_rejected" }

// ErrGapsAlreadyDecided means every gap is decided and research has passed, so there is nothing to ask.
type ErrGapsAlreadyDecided struct{}

// NewErrGapsAlreadyDecided creates an ErrGapsAlreadyDecided.
func NewErrGapsAlreadyDecided() error {
	return &ErrGapsAlreadyDecided{}
}

func (e *ErrGapsAlreadyDecided) Error() string {
	return `every gap is decided and research has passed; to analyse again, run the research from scratch (run_research with from_scratch) once the person agrees`
}

func (e *ErrGapsAlreadyDecided) ExitCode() int     { return sharederrors.ExitCodeConflict }
func (e *ErrGapsAlreadyDecided) ErrorCode() string { return "gaps_already_decided" }
