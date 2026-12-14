package sharederrors_test

import (
	"errors"
	"fmt"
	"testing"

	sharederrors "harness_cli/internal/apperrors/sharederrors"
)

func TestExitCodeForEachKindOfError(t *testing.T) {
	testCases := []struct {
		name             string
		err              error
		expectedExitCode int
	}{
		{name: "no error means success", err: nil, expectedExitCode: sharederrors.ExitCodeSuccess},
		{name: "plain error is internal", err: errors.New("boom"), expectedExitCode: sharederrors.ExitCodeInternalError},
		{name: "invalid input", err: sharederrors.NewErrInvalidInput("name", "is required"), expectedExitCode: sharederrors.ExitCodeInvalidInput},
		{name: "project not found", err: sharederrors.NewErrProjectNotFound(".forge"), expectedExitCode: sharederrors.ExitCodeNotFound},
		{name: "project already exists", err: sharederrors.NewErrProjectAlreadyInitialized(".forge"), expectedExitCode: sharederrors.ExitCodeConflict},
		{
			name:             "wrapped typed error keeps its exit code",
			err:              fmt.Errorf("running init: %w", sharederrors.NewErrProjectAlreadyInitialized(".forge")),
			expectedExitCode: sharederrors.ExitCodeConflict,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			actualExitCode := sharederrors.ExitCodeFor(testCase.err)
			if actualExitCode != testCase.expectedExitCode {
				t.Errorf("expected exit code %d, got %d", testCase.expectedExitCode, actualExitCode)
			}
		})
	}
}

func TestSavingErrorKeepsTheOriginalCause(t *testing.T) {
	diskFullError := errors.New("disk full")

	err := sharederrors.NewErrSavingProject(diskFullError)

	if !errors.Is(err, diskFullError) {
		t.Error("expected errors.Is to find the original cause through Unwrap")
	}
}

// T01 (R01): the new exit codes keep the numbers scripts and CI rely on.
func TestNewExitCodesHaveTheirContractValues(t *testing.T) {
	testCases := []struct {
		name          string
		actualValue   int
		expectedValue int
	}{
		{name: "gate not passed", actualValue: sharederrors.ExitCodeGateNotPassed, expectedValue: 5},
		{name: "check failed", actualValue: sharederrors.ExitCodeCheckFailed, expectedValue: 6},
		{name: "blocked", actualValue: sharederrors.ExitCodeBlocked, expectedValue: 7},
		{name: "policy refused", actualValue: sharederrors.ExitCodePolicyRefused, expectedValue: 8},
		{name: "dependency unavailable", actualValue: sharederrors.ExitCodeDependencyUnavailable, expectedValue: 9},
		{name: "cancelled", actualValue: sharederrors.ExitCodeCancelled, expectedValue: 10},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			if testCase.actualValue != testCase.expectedValue {
				t.Errorf("expected %d, got %d", testCase.expectedValue, testCase.actualValue)
			}
		})
	}
}

// exitCodeTestError is a tiny error that reports whatever exit code a test gives it.
type exitCodeTestError struct {
	exitCode int
}

func (testError *exitCodeTestError) Error() string { return "test error" }
func (testError *exitCodeTestError) ExitCode() int { return testError.exitCode }

// T02 (R01): ExitCodeFor returns the new codes when an error reports them, even when wrapped.
func TestExitCodeForReturnsTheCodeAnErrorReports(t *testing.T) {
	testCases := []struct {
		name             string
		expectedExitCode int
	}{
		{name: "gate not passed", expectedExitCode: sharederrors.ExitCodeGateNotPassed},
		{name: "check failed", expectedExitCode: sharederrors.ExitCodeCheckFailed},
		{name: "blocked", expectedExitCode: sharederrors.ExitCodeBlocked},
		{name: "policy refused", expectedExitCode: sharederrors.ExitCodePolicyRefused},
		{name: "dependency unavailable", expectedExitCode: sharederrors.ExitCodeDependencyUnavailable},
		{name: "cancelled", expectedExitCode: sharederrors.ExitCodeCancelled},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			wrappedError := fmt.Errorf("running step: %w", &exitCodeTestError{exitCode: testCase.expectedExitCode})

			actualExitCode := sharederrors.ExitCodeFor(wrappedError)

			if actualExitCode != testCase.expectedExitCode {
				t.Errorf("expected exit code %d, got %d", testCase.expectedExitCode, actualExitCode)
			}
		})
	}
}
