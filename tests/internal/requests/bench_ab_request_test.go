package requests_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	requests "harness_cli/internal/requests"

	"harness_cli/internal/apperrors/sharederrors"
)

// benchABRequestTestBaseline is the baseline binary of the A/B request fixtures.
const benchABRequestTestBaseline = "/opt/forge-0.9.0/forge"

// benchABRequestTestCandidate is the candidate binary of the A/B request fixtures.
const benchABRequestTestCandidate = "/work/bin/forge"

// benchABRequestTestValid returns a request that passes every §4.3 rule.
func benchABRequestTestValid() requests.BenchABRequest {
	return requests.BenchABRequest{
		BaselineBinary:  benchABRequestTestBaseline,
		CandidateBinary: benchABRequestTestCandidate,
		OutputDirectory: ".forge-bench",
		TaskTimeout:     30 * time.Minute,
		Workers:         1,
	}
}

// benchABRequestTestRequireInvalid fails the test unless err is ErrInvalidInput for the field and reason.
func benchABRequestTestRequireInvalid(t *testing.T, err error, expectedField string, expectedReason string) {
	t.Helper()
	var invalidInputError *sharederrors.ErrInvalidInput
	if !errors.As(err, &invalidInputError) {
		t.Fatalf("expected ErrInvalidInput, got %v", err)
	}
	if invalidInputError.Field != expectedField {
		t.Errorf("expected field %q, got %q", expectedField, invalidInputError.Field)
	}
	if invalidInputError.Reason != expectedReason {
		t.Errorf("expected reason %q, got %q", expectedReason, invalidInputError.Reason)
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput {
		t.Errorf("expected exit code 2, got %d", sharederrors.ExitCodeFor(err))
	}
}

// T01 (R01, E01, E02, N01, N03, N04): each broken §4.3 rule gives ErrInvalidInput with its field and reason,
// in table order; whitespace-only paths count as blank.
func TestBenchABRequestValidateRejectsEachBrokenRule(t *testing.T) {
	tooLongPath := "/" + strings.Repeat("a", 4096)
	testCases := []struct {
		name           string
		change         func(request *requests.BenchABRequest)
		expectedField  string
		expectedReason string
	}{
		{"baseline missing", func(request *requests.BenchABRequest) { request.BaselineBinary = "" }, "baseline", "is required"},
		{"baseline only spaces and a tab", func(request *requests.BenchABRequest) { request.BaselineBinary = "  \t " }, "baseline", "is required"},
		{"baseline too long", func(request *requests.BenchABRequest) { request.BaselineBinary = tooLongPath }, "baseline", "must be at most 4096 bytes"},
		{"baseline with a NUL byte", func(request *requests.BenchABRequest) { request.BaselineBinary = "/opt/for\x00ge" }, "baseline", "must not contain a NUL byte"},
		{"candidate missing", func(request *requests.BenchABRequest) { request.CandidateBinary = "" }, "candidate", "is required"},
		{"candidate only spaces", func(request *requests.BenchABRequest) { request.CandidateBinary = "   " }, "candidate", "is required"},
		{"candidate too long", func(request *requests.BenchABRequest) { request.CandidateBinary = tooLongPath }, "candidate", "must be at most 4096 bytes"},
		{"candidate with a NUL byte", func(request *requests.BenchABRequest) { request.CandidateBinary = "/work/\x00forge" }, "candidate", "must not contain a NUL byte"},
		{"workers zero", func(request *requests.BenchABRequest) { request.Workers = 0 }, "workers", "must be between 1 and 8"},
		{"workers nine", func(request *requests.BenchABRequest) { request.Workers = 9 }, "workers", "must be between 1 and 8"},
		{"workers negative", func(request *requests.BenchABRequest) { request.Workers = -1 }, "workers", "must be between 1 and 8"},
		{"both binaries broken names the baseline first", func(request *requests.BenchABRequest) {
			request.BaselineBinary = ""
			request.CandidateBinary = ""
		}, "baseline", "is required"},
		{"candidate broken and workers broken names the candidate first", func(request *requests.BenchABRequest) {
			request.CandidateBinary = ""
			request.Workers = 0
		}, "candidate", "is required"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			request := benchABRequestTestValid()
			testCase.change(&request)

			err := request.Validate()

			benchABRequestTestRequireInvalid(t, err, testCase.expectedField, testCase.expectedReason)
		})
	}
}

// T02 (R01, E08): the same path for both arms is allowed (an A/A run), and so are one and eight workers.
func TestBenchABRequestValidateAcceptsSamePathForBothArms(t *testing.T) {
	testCases := []struct {
		name   string
		change func(request *requests.BenchABRequest)
	}{
		{"same path for both arms", func(request *requests.BenchABRequest) { request.CandidateBinary = request.BaselineBinary }},
		{"bare program name", func(request *requests.BenchABRequest) { request.BaselineBinary = "forge" }},
		{"eight workers", func(request *requests.BenchABRequest) { request.Workers = 8 }},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			request := benchABRequestTestValid()
			testCase.change(&request)

			err := request.Validate()

			if err != nil {
				t.Errorf("expected a valid request, got %v", err)
			}
		})
	}
}

// T32 (R01, N02): the path limit counts bytes, not characters: 4096 bytes pass, 4097 fail, and 2049
// two-byte characters (4098 bytes) fail.
func TestBenchABRequestValidateCountsPathLengthInBytes(t *testing.T) {
	testCases := []struct {
		name          string
		path          string
		expectedValid bool
	}{
		{"exactly 4096 bytes", "/" + strings.Repeat("a", 4095), true},
		{"4097 bytes", "/" + strings.Repeat("a", 4096), false},
		{"2049 two-byte characters", strings.Repeat("é", 2049), false},
		{"2048 two-byte characters", strings.Repeat("é", 2048), true},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			request := benchABRequestTestValid()
			request.CandidateBinary = testCase.path

			err := request.Validate()

			if testCase.expectedValid {
				if err != nil {
					t.Errorf("expected a valid request, got %v", err)
				}
				return
			}
			benchABRequestTestRequireInvalid(t, err, "candidate", "must be at most 4096 bytes")
		})
	}
}

// T04 (S75 R02, E01, E02; finder E01, E02): BenchABRequest accepts a blank or exactly known ablation and refuses
// anything else with ErrInvalidInput field "ablation", as the last rule (rule 6, after the workers rule).
func TestBenchABRequestValidateRejectsUnknownAblationLast(t *testing.T) {
	for _, knownName := range []string{"", "no-research", "l1-only"} {
		t.Run("accepts ablation ["+knownName+"]", func(t *testing.T) {
			request := benchABRequestTestValid()
			request.Ablation = knownName

			err := request.Validate()

			if err != nil {
				t.Errorf("expected ablation %q to pass, got %v", knownName, err)
			}
		})
	}
	for _, badName := range ablationRequestTestBadNames {
		t.Run(badName.name, func(t *testing.T) {
			request := benchABRequestTestValid()
			request.Ablation = badName.value

			err := request.Validate()

			benchABRequestTestRequireInvalid(t, err, "ablation", ablationRequestTestReason)
		})
	}
	t.Run("the workers rule comes before the ablation rule", func(t *testing.T) {
		request := benchABRequestTestValid()
		request.Workers = 9
		request.Ablation = "bogus"

		err := request.Validate()

		benchABRequestTestRequireInvalid(t, err, "workers", "must be between 1 and 8")
	})
	t.Run("the binary rule comes before the ablation rule", func(t *testing.T) {
		request := benchABRequestTestValid()
		request.CandidateBinary = ""
		request.Ablation = "bogus"

		err := request.Validate()

		benchABRequestTestRequireInvalid(t, err, "candidate", "is required")
	})
}
