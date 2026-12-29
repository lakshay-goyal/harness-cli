package build

import (
	"bytes"
	"encoding/xml"
	"strconv"
	"strings"

	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/types"
)

// NodeTestInfraMarker starts a failure message that means "infrastructure, not behaviour".
const NodeTestInfraMarker = "[forge-infra]"

// NodeTestNameSeparator joins suite names and the test name.
const NodeTestNameSeparator = " > "

// MaxNodeTestSuiteDepth is the deepest suite nesting the parser accepts.
const MaxNodeTestSuiteDepth = 32

// nodeTestReportMalformedPrefix starts every parse error message.
const nodeTestReportMalformedPrefix = "node test report is malformed: "

// Failure types that node writes in the JUnit report and that mean "could not finish", not "wrong behaviour".
const (
	nodeTestTimeoutFailureType    = "testTimeoutFailure"
	nodeTestCancelledFailureType  = "cancelledByParent"
	nodeTestReportRootElementName = "testsuites"
)

// NodeTestReportError means node's stdout is not a JUnit report Forge can read.
type NodeTestReportError struct {
	Reason string
}

// Error returns the reason with the fixed prefix.
func (reportError *NodeTestReportError) Error() string {
	return nodeTestReportMalformedPrefix + reportError.Reason
}

// junitSuites is the root element of the report.
type junitSuites struct {
	XMLName xml.Name     `xml:"testsuites"`
	Cases   []junitCase  `xml:"testcase"`
	Suites  []junitSuite `xml:"testsuite"`
}

// junitSuite is one group of tests; groups can be nested.
type junitSuite struct {
	Name   string       `xml:"name,attr"`
	Cases  []junitCase  `xml:"testcase"`
	Suites []junitSuite `xml:"testsuite"`
}

// junitCase is one test.
type junitCase struct {
	Name    string        `xml:"name,attr"`
	Failure *junitFailure `xml:"failure"`
	Skipped *junitSkipped `xml:"skipped"`
}

// junitFailure is the <failure> child of a failed test.
type junitFailure struct {
	Type    string `xml:"type,attr"`
	Message string `xml:"message,attr"`
}

// skippedWithoutReason is the message node writes for a skipped test that gives no reason.
const skippedWithoutReason = "true"

// junitSkipped is the <skipped> child of a skipped or todo test.
type junitSkipped struct {
	Type    string `xml:"type,attr"`
	Message string `xml:"message,attr"`
}

// ParseNodeTestReport reads the JUnit XML that `node --test --test-reporter=junit` prints.
func ParseNodeTestReport(reportXML []byte) (types.NodeTestReport, error) {
	// 1. Decode the XML. Text and comments before the root element are skipped by the decoder.
	var decodedSuites junitSuites
	if err := xml.NewDecoder(bytes.NewReader(reportXML)).Decode(&decodedSuites); err != nil {
		return types.NodeTestReport{}, &NodeTestReportError{Reason: err.Error()}
	}

	// 2. Collect the cases of the root, then of every suite.
	rootCases := collectNodeTestCases(decodedSuites.Cases, nil, true)
	suiteCases, err := collectCasesOfSuites(decodedSuites.Suites, nil, 1)
	if err != nil {
		return types.NodeTestReport{}, err
	}
	return types.NodeTestReport{Cases: append(rootCases, suiteCases...)}, nil
}

// collectCasesOfSuites walks the suites of one level. Each suite gives its own cases first, then its inner suites.
func collectCasesOfSuites(suites []junitSuite, parentNames []string, depth int) ([]types.NodeTestCase, error) {
	collectedCases := []types.NodeTestCase{}
	for _, suite := range suites {
		if depth > MaxNodeTestSuiteDepth {
			return nil, &NodeTestReportError{Reason: "suites are nested deeper than " + strconv.Itoa(MaxNodeTestSuiteDepth) + " levels"}
		}
		suiteNames := joinSuiteName(parentNames, suite.Name)
		collectedCases = append(collectedCases, collectNodeTestCases(suite.Cases, suiteNames, false)...)
		innerCases, err := collectCasesOfSuites(suite.Suites, suiteNames, depth+1)
		if err != nil {
			return nil, err
		}
		collectedCases = append(collectedCases, innerCases...)
	}
	return collectedCases, nil
}

// joinSuiteName returns a new list: parentNames followed by name. The parent list is not changed.
func joinSuiteName(parentNames []string, name string) []string {
	joinedNames := make([]string, 0, len(parentNames)+1)
	joinedNames = append(joinedNames, parentNames...)
	joinedNames = append(joinedNames, name)
	return joinedNames
}

// collectNodeTestCases turns decoded cases into NodeTestCase values named after their suites.
func collectNodeTestCases(cases []junitCase, suiteNames []string, atRoot bool) []types.NodeTestCase {
	collectedCases := []types.NodeTestCase{}
	for _, decodedCase := range cases {
		testCase := types.NodeTestCase{
			Name:    decodeNodeQuotes(strings.Join(joinSuiteName(suiteNames, decodedCase.Name), NodeTestNameSeparator)),
			AtRoot:  atRoot,
			Skipped: decodedCase.Skipped != nil,
		}
		if decodedCase.Skipped != nil && decodedCase.Skipped.Message != skippedWithoutReason {
			testCase.SkipReason = decodeNodeQuotes(decodedCase.Skipped.Message)
		}
		if decodedCase.Failure != nil {
			testCase.Failed = true
			testCase.FailureType = decodedCase.Failure.Type
			testCase.FailureMessage = decodeNodeQuotes(decodedCase.Failure.Message)
		}
		collectedCases = append(collectedCases, testCase)
	}
	return collectedCases
}

// decodeNodeQuotes turns the &quot; that is left after decoding the XML back into a quote: node's JUnit reporter
// writes a quote as &quot; and then escapes the & again.
func decodeNodeQuotes(text string) string {
	return strings.ReplaceAll(text, "&quot;", `"`)
}

// ClassifyNodeTestCase returns the check status of one case.
func ClassifyNodeTestCase(testCase types.NodeTestCase) sharedmodels.CheckStatus {
	if testCase.Skipped {
		return sharedmodels.CheckStatusSkipped
	}
	if !testCase.Failed {
		return sharedmodels.CheckStatusPass
	}
	if strings.HasPrefix(testCase.FailureMessage, NodeTestInfraMarker) {
		return sharedmodels.CheckStatusErrorInfra
	}
	if testCase.FailureType == nodeTestTimeoutFailureType || testCase.FailureType == nodeTestCancelledFailureType {
		return sharedmodels.CheckStatusErrorInfra
	}
	return sharedmodels.CheckStatusFail
}
