package design_test

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"

	design "harness_cli/internal/services/design"

	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/designmodels"
)

// specReviewVerdictNodeIdentifiers are the node ids the verdict tests use.
var specReviewVerdictNodeIdentifiers = []string{"trigger", "fetch", "send"}

// specReviewAnyReason marks a rejected verdict whose exact reason text is not fixed by the spec.
const specReviewAnyReason = "*"

// specReviewVerdictWithFinding builds one verdict with one finding and real evidence.
func specReviewVerdictWithFinding(severity string, node string, problem string, fix string) string {
	return `{"findings":[{"severity":"` + severity + `","category":"correctness","node":"` + node + `","problem":"` + problem + `","fix":"` + fix + `","evidence":"id: job-search"}]}`
}

// T01 (R06; E05, E09, E10, E11, E19): the verdict is accepted only in the strict shape, and every rejection names its reason.
func TestParseSpecReviewVerdictAcceptsOnlyTheStrictShape(t *testing.T) {
	longFix := strings.Repeat("x", 1001)
	fiftyOne := strings.TrimSuffix(strings.Repeat(`{"severity":"minor","category":"correctness","node":"","problem":"p","fix":"f","evidence":"id: job-search"},`, 51), ",")
	fifty := strings.TrimSuffix(strings.Repeat(`{"severity":"minor","category":"correctness","node":"","problem":"p","fix":"f","evidence":"id: job-search"},`, 50), ",")
	testCases := []struct {
		name           string
		verdict        string
		nodes          []string
		expectedReason string // empty means accepted
		expectedCount  int
	}{
		{"empty findings", `{"findings":[]}`, specReviewVerdictNodeIdentifiers, "", 0},
		{"one finding for a node", specReviewVerdictWithFinding("major", "send", "p", "f"), specReviewVerdictNodeIdentifiers, "", 1},
		{"whole-spec finding with empty node", specReviewVerdictWithFinding("minor", "", "p", "f"), specReviewVerdictNodeIdentifiers, "", 1},
		{"trailing whitespace is fine", "{\"findings\":[]}\n \t", specReviewVerdictNodeIdentifiers, "", 0},
		{"fifty findings", `{"findings":[` + fifty + `]}`, specReviewVerdictNodeIdentifiers, "", 50},
		{"problem of exactly 1000 runes", specReviewVerdictWithFinding("minor", "", strings.Repeat("y", 1000), "f"), nil, "", 1},
		{"evidence of exactly 1000 runes", `{"findings":[{"severity":"minor","category":"correctness","node":"","problem":"p","fix":"f","evidence":"` + strings.Repeat("e", 1000) + `"}]}`, nil, "", 1},
		{"1000 multi-byte runes count as 1000", specReviewVerdictWithFinding("minor", "", strings.Repeat("日", 1000), "f"), nil, "", 1},
		{"nil node ids and empty node", specReviewVerdictWithFinding("minor", "", "p", "f"), nil, "", 1},
		{"extra top-level field", `{"findings":[],"verdict":"pass"}`, specReviewVerdictNodeIdentifiers, specReviewAnyReason, 0},
		{"two extra top-level fields use the first in order", `{"zz":1,"aa":2,"findings":[]}`, specReviewVerdictNodeIdentifiers, `"aa" is not allowed`, 0},
		{"long extra top-level name is cut", `{"` + strings.Repeat("k", 100) + `":1,"findings":[]}`, specReviewVerdictNodeIdentifiers, `"` + strings.Repeat("k", 64) + `" is not allowed`, 0},
		{"two extra finding fields use the first in order", `{"findings":[{"zeta":1,"alpha":1,"severity":"minor","node":"","problem":"p","fix":"f","evidence":"id: job-search"}]}`, specReviewVerdictNodeIdentifiers, "findings[0].alpha is not allowed", 0},
		{"extra finding field", `{"findings":[{"severity":"minor","category":"correctness","node":"","problem":"p","fix":"f","evidence":"id: job-search","extra":1}]}`, specReviewVerdictNodeIdentifiers, specReviewAnyReason, 0},
		{"missing finding field", `{"findings":[{"severity":"minor","node":"","problem":"p"}]}`, specReviewVerdictNodeIdentifiers, "findings[0].fix", 0},
		{"missing evidence", `{"findings":[{"severity":"minor","node":"","problem":"p","fix":"f"}]}`, specReviewVerdictNodeIdentifiers, "findings[0].evidence", 0},
		{"blank evidence", `{"findings":[{"severity":"minor","category":"correctness","node":"","problem":"p","fix":"f","evidence":"   "}]}`, specReviewVerdictNodeIdentifiers, "findings[0].evidence", 0},
		{"evidence is not a string", `{"findings":[{"severity":"minor","category":"correctness","node":"","problem":"p","fix":"f","evidence":3}]}`, specReviewVerdictNodeIdentifiers, "findings[0].evidence", 0},
		{"1001-rune evidence", `{"findings":[{"severity":"minor","category":"correctness","node":"","problem":"p","fix":"f","evidence":"` + strings.Repeat("e", 1001) + `"}]}`, specReviewVerdictNodeIdentifiers, "findings[0].evidence", 0},
		{"severity critical", specReviewVerdictWithFinding("critical", "", "p", "f"), specReviewVerdictNodeIdentifiers, "findings[0].severity must be block, major or minor", 0},
		{"severity wrong case", specReviewVerdictWithFinding("Block", "", "p", "f"), specReviewVerdictNodeIdentifiers, "findings[0].severity must be block, major or minor", 0},
		{"severity padded", specReviewVerdictWithFinding(" block", "", "p", "f"), specReviewVerdictNodeIdentifiers, "findings[0].severity must be block, major or minor", 0},
		{"blank problem", specReviewVerdictWithFinding("minor", "", "", "f"), specReviewVerdictNodeIdentifiers, "findings[0].problem", 0},
		{"whitespace-only problem", specReviewVerdictWithFinding("minor", "", "   ", "f"), specReviewVerdictNodeIdentifiers, "findings[0].problem", 0},
		{"blank fix", specReviewVerdictWithFinding("minor", "", "p", " "), specReviewVerdictNodeIdentifiers, "findings[0].fix", 0},
		{"1001-rune fix", specReviewVerdictWithFinding("minor", "", "p", longFix), specReviewVerdictNodeIdentifiers, "findings[0].fix", 0},
		{"51 findings", `{"findings":[` + fiftyOne + `]}`, specReviewVerdictNodeIdentifiers, "findings", 0},
		{"node not in the spec", specReviewVerdictWithFinding("minor", "sned", "p", "f"), specReviewVerdictNodeIdentifiers, "findings[0].node", 0},
		{"node given but spec has no nodes", specReviewVerdictWithFinding("minor", "send", "p", "f"), []string{}, "findings[0].node", 0},
		{"null", `null`, specReviewVerdictNodeIdentifiers, specReviewAnyReason, 0},
		{"top-level array", `[]`, specReviewVerdictNodeIdentifiers, specReviewAnyReason, 0},
		{"trailing text", `{"findings":[]} thanks`, specReviewVerdictNodeIdentifiers, specReviewAnyReason, 0},
		{"second json object", `{"findings":[]}{"findings":[]}`, specReviewVerdictNodeIdentifiers, specReviewAnyReason, 0},
		{"missing findings key", `{}`, specReviewVerdictNodeIdentifiers, "findings", 0},
		{"findings null", `{"findings":null}`, specReviewVerdictNodeIdentifiers, "findings", 0},
		{"empty text", ``, specReviewVerdictNodeIdentifiers, specReviewAnyReason, 0},
		{"finding is not an object", `{"findings":["bad"]}`, specReviewVerdictNodeIdentifiers, "findings[0]", 0},
		{"markdown fence", "```json\n{\"findings\":[]}\n```", specReviewVerdictNodeIdentifiers, specReviewAnyReason, 0},
		{"byte order mark", "\xef\xbb\xbf{\"findings\":[]}", specReviewVerdictNodeIdentifiers, specReviewAnyReason, 0},
		{"invalid utf-8", "{\"findings\":[{\"severity\":\"minor\",\"node\":\"\",\"problem\":\"\xff\",\"fix\":\"f\"}]}", specReviewVerdictNodeIdentifiers, specReviewAnyReason, 0},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			findings, err := design.ParseSpecReviewVerdict([]byte(testCase.verdict), testCase.nodes)

			isAcceptedCase := testCase.expectedReason == ""
			if isAcceptedCase {
				if err != nil {
					t.Fatalf("expected the verdict to be accepted, got %v", err)
				}
				if len(findings) != testCase.expectedCount {
					t.Errorf("expected %d findings, got %d", testCase.expectedCount, len(findings))
				}
				return
			}
			var invalidError *designerrors.ErrSpecReviewVerdictInvalid
			if !errors.As(err, &invalidError) {
				t.Fatalf("expected ErrSpecReviewVerdictInvalid, got %v", err)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeDependencyUnavailable {
				t.Errorf("expected exit code 9, got %d", sharederrors.ExitCodeFor(err))
			}
			if testCase.expectedReason != specReviewAnyReason && !strings.Contains(invalidError.Reason, testCase.expectedReason) {
				t.Errorf("expected the reason to contain %q, got %q", testCase.expectedReason, invalidError.Reason)
			}
			if strings.TrimSpace(invalidError.Reason) == "" {
				t.Errorf("expected a reason")
			}
		})
	}
}

// T01 (R06; E05): the message of a rejected verdict is "spec review verdict is invalid: <reason>".
func TestParseSpecReviewVerdictRejectionMessageNamesTheFirstProblem(t *testing.T) {
	_, err := design.ParseSpecReviewVerdict([]byte(specReviewVerdictWithFinding("critical", "", "p", "f")), nil)

	if err == nil {
		t.Fatalf("expected an error")
	}
	expectedMessage := "spec review verdict is invalid: findings[0].severity must be block, major or minor"
	if err.Error() != expectedMessage {
		t.Errorf("expected %q, got %q", expectedMessage, err.Error())
	}
}

// T02 (R09, R10; E06, E07, E08): findings are ordered block, major, minor, numbered F1…, and the verdict comes from the severities.
func TestSpecReviewOrdersFindingsAndComputesTheVerdict(t *testing.T) {
	testCases := []struct {
		name            string
		severities      []string
		nodes           []string
		expectedOrder   []string
		expectedVerdict string
	}{
		{"only minor passes", []string{"minor", "minor"}, []string{"a", "b"}, []string{"a", "b"}, designmodels.SpecReviewVerdictPass},
		{"one major among minors fixes and comes first", []string{"minor", "major", "minor"}, []string{"a", "b", "c"}, []string{"b", "a", "c"}, designmodels.SpecReviewVerdictFix},
		{"minor block major block", []string{"minor", "block", "major", "block"}, []string{"a", "b", "c", "d"}, []string{"b", "d", "c", "a"}, designmodels.SpecReviewVerdictFix},
		{"all the same severity keeps model order", []string{"major", "major", "major"}, []string{"a", "b", "c"}, []string{"a", "b", "c"}, designmodels.SpecReviewVerdictFix},
		{"no findings passes", []string{}, []string{}, []string{}, designmodels.SpecReviewVerdictPass},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			judge := &specReviewRecordingJudge{answers: []specReviewJudgeAnswer{{verdict: specReviewVerdictForSeverities(testCase.severities, testCase.nodes)}}}
			service := newSpecReviewTestService(specReviewTestSpec(), judge, nil)

			review, err := service.ReviewSpec(context.Background(), "variants/b/spec.yaml")

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if review.Verdict != testCase.expectedVerdict {
				t.Errorf("expected verdict %q, got %q", testCase.expectedVerdict, review.Verdict)
			}
			if len(review.Findings) != len(testCase.expectedOrder) {
				t.Fatalf("expected %d findings, got %d", len(testCase.expectedOrder), len(review.Findings))
			}
			for position, finding := range review.Findings {
				expectedID := "F" + strconv.Itoa(position+1)
				if finding.ID != expectedID {
					t.Errorf("finding %d: expected id %s, got %s", position, expectedID, finding.ID)
				}
				if finding.Problem != testCase.expectedOrder[position] {
					t.Errorf("finding %d: expected problem %q, got %q", position, testCase.expectedOrder[position], finding.Problem)
				}
			}
		})
	}
}

// T20 (E12, E13): the findings keep the exact text, and the rune limit counts runes, not bytes.
func TestParseSpecReviewVerdictKeepsTextAndModelOrder(t *testing.T) {
	verdict := `{"findings":[{"severity":"minor","category":"correctness","node":"send","problem":"日本語 <b>&","fix":"é","evidence":"id: job-search"},{"severity":"block","category":"safety","node":"","problem":"second","fix":"f","evidence":"id: job-search"}]}`

	findings, err := design.ParseSpecReviewVerdict([]byte(verdict), specReviewVerdictNodeIdentifiers)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(findings) != 2 || findings[0].Problem != "日本語 <b>&" || findings[0].Node != "send" || findings[1].Severity != "block" {
		t.Errorf("expected the findings in model order with their text, got %+v", findings)
	}
	encoded, marshalError := json.Marshal(findings)
	if marshalError != nil || len(encoded) == 0 {
		t.Errorf("expected the findings to encode, got %v", marshalError)
	}
}

// M02: the finding category is a required typed enum.
func TestParseSpecReviewVerdictRequiresAKnownCategory(t *testing.T) {
	missing := `{"findings":[{"severity":"minor","node":"","problem":"p","fix":"f","evidence":"id: job-search"}]}`
	_, err := design.ParseSpecReviewVerdict([]byte(missing), specReviewVerdictNodeIdentifiers)
	var invalidError *designerrors.ErrSpecReviewVerdictInvalid
	if !errors.As(err, &invalidError) || !strings.Contains(invalidError.Reason, "findings[0].category") {
		t.Errorf("expected a missing category refusal, got %v", err)
	}
	unknown := `{"findings":[{"severity":"minor","category":"style","node":"","problem":"p","fix":"f","evidence":"id: job-search"}]}`
	_, err = design.ParseSpecReviewVerdict([]byte(unknown), specReviewVerdictNodeIdentifiers)
	if !errors.As(err, &invalidError) || !strings.Contains(invalidError.Reason, "findings[0].category") {
		t.Errorf("expected an unknown category refusal, got %v", err)
	}
}
