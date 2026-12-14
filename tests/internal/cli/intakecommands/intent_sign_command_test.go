package intakecommands_test

import (
	"strings"
	"testing"

	intakecommands "harness_cli/internal/cli/intakecommands"

	"harness_cli/internal/apperrors/intakeerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/cli/clitest"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/requests"
	"harness_cli/internal/testutil"
)

// intentSignCommandTestHash is a 64-hex content hash.
var intentSignCommandTestHash = "9f2c" + strings.Repeat("ab", 30)

// intentSignCommandSignedIntent is a drafted intent signed by the given name at the fixed time.
func intentSignCommandSignedIntent(signedBy string) *intakemodels.IntentContract {
	intent := intakeCommandTestIntent()
	intent.Signature = &intakemodels.IntentSignature{SignedBy: signedBy, SignedAt: testutil.FixedTime, ContentHash: intentSignCommandTestHash}
	return intent
}

// T44 (R28, §4.8): the command prints the exact signed text; --signed-by reaches the request, default "user".
func TestIntentSignCommandPrintsSignature(t *testing.T) {
	testCases := []struct {
		name           string
		arguments      []string
		expectedSigner string
	}{
		{name: "default signer", arguments: []string{}, expectedSigner: requests.DefaultSignerName},
		{name: "named signer", arguments: []string{"--signed-by", "alice"}, expectedSigner: "alice"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fakeService := &intakeCommandFakeService{intent: intentSignCommandSignedIntent(testCase.expectedSigner)}

			result := clitest.RunCommand(t, intakecommands.NewIntentSignCommand(fakeService), "", testCase.arguments...)

			if result.ExitCode != sharederrors.ExitCodeSuccess {
				t.Fatalf("expected success, got exit %d and stderr %q", result.ExitCode, result.Stderr)
			}
			expectedOutput := "intent signed by " + testCase.expectedSigner + " at 2026-11-28 09:00 UTC\n" +
				"content hash: " + intentSignCommandTestHash + "\n" +
				"gate intent_signed: approved\n"
			if result.Stdout != expectedOutput {
				t.Errorf("unexpected output:\n%s\nwant:\n%s", result.Stdout, expectedOutput)
			}
			if len(fakeService.signRequests) != 1 || fakeService.signRequests[0].SignedBy != testCase.expectedSigner {
				t.Errorf("expected one SignIntent with signer %q, got %+v", testCase.expectedSigner, fakeService.signRequests)
			}
		})
	}
}

// T45 (R28, R29, R31, R32): service errors keep their exit codes and are printed once.
func TestIntentSignCommandReturnsServiceExitCodes(t *testing.T) {
	testCases := []struct {
		name             string
		err              error
		expectedExitCode int
	}{
		{name: "no intent", err: intakeerrors.NewErrIntentNotFound("/work/.forge/intent.yaml"), expectedExitCode: sharederrors.ExitCodeNotFound},
		{name: "not signable", err: intakeerrors.NewErrIntentNotSignable([]string{"slot accounts: required and still open"}), expectedExitCode: sharederrors.ExitCodeGateNotPassed},
		{name: "refused", err: sharederrors.NewErrRequestRefused("spam", []string{"spam-purchased-list"}, []string{"bulk email"}, []string{"Email only people who opted in"}), expectedExitCode: sharederrors.ExitCodePolicyRefused},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fakeService := &intakeCommandFakeService{err: testCase.err}

			result := clitest.RunCommand(t, intakecommands.NewIntentSignCommand(fakeService), "")

			if result.ExitCode != testCase.expectedExitCode {
				t.Errorf("expected exit %d, got %d", testCase.expectedExitCode, result.ExitCode)
			}
			if result.Stderr != "Error: "+testCase.err.Error()+"\n" {
				t.Errorf("expected the error printed once, got %q", result.Stderr)
			}
			if result.Stdout != "" {
				t.Errorf("expected nothing on stdout, got %q", result.Stdout)
			}
		})
	}
}

// T53 (R01, R28, E32, E-12, decision): positional arguments and a bad signer are rejected with exit 2 before the service.
func TestIntentSignCommandRejectsArgumentsAndBadSigner(t *testing.T) {
	testCases := []struct {
		name          string
		arguments     []string
		expectedField string
	}{
		{name: "positional argument", arguments: []string{"extra"}, expectedField: "invalid arguments"},
		{name: "blank signer", arguments: []string{"--signed-by", ""}, expectedField: "invalid signed_by"},
		{name: "tab in signer", arguments: []string{"--signed-by", "a\tb"}, expectedField: "invalid signed_by"},
		{name: "101 runes", arguments: []string{"--signed-by", strings.Repeat("a", 101)}, expectedField: "invalid signed_by"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fakeService := &intakeCommandFakeService{intent: intentSignCommandSignedIntent("user")}

			result := clitest.RunCommand(t, intakecommands.NewIntentSignCommand(fakeService), "", testCase.arguments...)

			if result.ExitCode != sharederrors.ExitCodeInvalidInput {
				t.Errorf("expected exit 2, got %d (stderr %q)", result.ExitCode, result.Stderr)
			}
			if !strings.Contains(result.Stderr, testCase.expectedField) {
				t.Errorf("expected stderr to contain %q, got %q", testCase.expectedField, result.Stderr)
			}
			if len(fakeService.signRequests) != 0 {
				t.Errorf("expected the service never called")
			}
		})
	}
}
