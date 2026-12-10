package verify

import (
	"context"
	"strings"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/apperrors/simulateerrors"
	"harness_cli/internal/apperrors/verifyerrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/shared"
)

// guardAcceptanceInput checks the run id format and that a prompter is present, before any file is read.
func guardAcceptanceInput(simulationRunID string, prompter shared.Prompter) error {
	if err := guardGivenRunIDFormat(simulationRunID); err != nil {
		return err
	}
	return guardPrompterIsPresent(prompter)
}

// guardPrompterIsPresent refuses a missing prompter before any file is read.
func guardPrompterIsPresent(prompter shared.Prompter) error {
	if prompter == nil {
		return sharederrors.NewErrInvalidInput("prompter", "is required")
	}
	return nil
}

// guardRunIDFormat refuses a run id that does not look like a simulation run id (no file is read yet).
func guardRunIDFormat(runID string) error {
	return requests.ValidateSimulationRunID(runID)
}

// guardGivenRunIDFormat accepts a blank run id (the latest verify report is used) and checks any other one.
func guardGivenRunIDFormat(simulationRunID string) error {
	if strings.TrimSpace(simulationRunID) == "" {
		return nil
	}
	return guardRunIDFormat(simulationRunID)
}

// guardSummaryMatchesRun refuses a summary that belongs to another run than the folder it was read from.
func guardSummaryMatchesRun(summary verifymodels.SimulationSummary, runID string) error {
	if summary.RunID != runID {
		reason := "run_id is " + summary.RunID
		return simulateerrors.NewErrSimulationOutputUnreadable("sim/"+runID+"/"+verifymodels.SimulationSummaryFileName, 0, reason)
	}
	return nil
}

// guardRunCompleted refuses a run whose status is not "completed".
func guardRunCompleted(summary verifymodels.SimulationSummary, runID string) error {
	if summary.Status != verifymodels.SimulationStatusCompleted {
		return verifyerrors.NewErrAcceptanceRunIncomplete(runID, summary.Status, summary.Error)
	}
	return nil
}

// guardSamplesFound refuses a run with nothing to review.
func guardSamplesFound(samples []verifymodels.AcceptanceSample, runID string) error {
	if len(samples) == 0 {
		return verifyerrors.NewErrNoAcceptanceSamples(runID)
	}
	return nil
}

// guardNotCancelled turns a cancelled context into ErrAcceptanceCancelled.
func guardNotCancelled(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return verifyerrors.NewErrAcceptanceCancelled(err)
	}
	return nil
}

// guardVerdictValue accepts only "pass" or "fail".
func guardVerdictValue(verdict string) error {
	if verdict != verifymodels.AcceptanceVerdictPass && verdict != verifymodels.AcceptanceVerdictFail {
		return sharederrors.NewErrInvalidInput("verdict", "must be pass or fail")
	}
	return nil
}

// guardReasonNotBlank refuses a blank reason.
func guardReasonNotBlank(reason string) error {
	if strings.TrimSpace(reason) == "" {
		return sharederrors.NewErrInvalidInput("reason", "must not be blank")
	}
	return nil
}

// guardDecisionValue accepts only "yes" or "no".
func guardDecisionValue(decision string) error {
	if decision != sharedmodels.ConfirmAnswerYes && decision != sharedmodels.ConfirmAnswerNo {
		return sharederrors.NewErrInvalidInput("decision", "must be yes or no")
	}
	return nil
}
