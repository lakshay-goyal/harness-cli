package sharederrors

import (
	"errors"
	"fmt"
	"testing"
)

func TestExitCodeForEachKindOfError(t *testing.T) {
	testCases := []struct {
		name             string
		err              error
		expectedExitCode int
	}{
		{name: "no error means success", err: nil, expectedExitCode: ExitCodeSuccess},
		{name: "plain error is internal", err: errors.New("boom"), expectedExitCode: ExitCodeInternalError},
		{name: "invalid input", err: NewErrInvalidInput("name", "is required"), expectedExitCode: ExitCodeInvalidInput},
		{name: "project not found", err: NewErrProjectNotFound(".forge"), expectedExitCode: ExitCodeNotFound},
		{name: "project already exists", err: NewErrProjectAlreadyInitialized(".forge"), expectedExitCode: ExitCodeConflict},
		{
			name:             "wrapped typed error keeps its exit code",
			err:              fmt.Errorf("running init: %w", NewErrProjectAlreadyInitialized(".forge")),
			expectedExitCode: ExitCodeConflict,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			actualExitCode := ExitCodeFor(testCase.err)
			if actualExitCode != testCase.expectedExitCode {
				t.Errorf("expected exit code %d, got %d", testCase.expectedExitCode, actualExitCode)
			}
		})
	}
}

func TestSavingErrorKeepsTheOriginalCause(t *testing.T) {
	diskFullError := errors.New("disk full")

	err := NewErrSavingProject(diskFullError)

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
		{name: "gate not passed", actualValue: ExitCodeGateNotPassed, expectedValue: 5},
		{name: "check failed", actualValue: ExitCodeCheckFailed, expectedValue: 6},
		{name: "blocked", actualValue: ExitCodeBlocked, expectedValue: 7},
		{name: "policy refused", actualValue: ExitCodePolicyRefused, expectedValue: 8},
		{name: "dependency unavailable", actualValue: ExitCodeDependencyUnavailable, expectedValue: 9},
		{name: "cancelled", actualValue: ExitCodeCancelled, expectedValue: 10},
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
		{name: "gate not passed", expectedExitCode: ExitCodeGateNotPassed},
		{name: "check failed", expectedExitCode: ExitCodeCheckFailed},
		{name: "blocked", expectedExitCode: ExitCodeBlocked},
		{name: "policy refused", expectedExitCode: ExitCodePolicyRefused},
		{name: "dependency unavailable", expectedExitCode: ExitCodeDependencyUnavailable},
		{name: "cancelled", expectedExitCode: ExitCodeCancelled},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			wrappedError := fmt.Errorf("running step: %w", &exitCodeTestError{exitCode: testCase.expectedExitCode})

			actualExitCode := ExitCodeFor(wrappedError)

			if actualExitCode != testCase.expectedExitCode {
				t.Errorf("expected exit code %d, got %d", testCase.expectedExitCode, actualExitCode)
			}
		})
	}
}
