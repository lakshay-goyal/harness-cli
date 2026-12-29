package build_test

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	build "harness_cli/internal/services/build"
	"harness_cli/internal/types"

	"harness_cli/internal/models/sharedmodels"
)

// nodeTestReportSample is the JUnit report of Node 22.18 (spec section 4.3).
const nodeTestReportSample = `<?xml version="1.0" encoding="utf-8"?>
<testsuites>
	<testcase name="passes" time="0.000484" classname="test"/>
	<testcase name="fails" time="0.000342" classname="test" failure="n should be 2">
		<failure type="testCodeFailure" message="n should be 2&#10;&#10;1 !== 2">[Error [ERR_TEST_FAILURE]: n]</failure>
	</testcase>
	<testcase name="skipped one" time="0.000035" classname="test"><skipped type="skipped" message="true"/></testcase>
	<testsuite name="group" time="0.000121" disabled="0" errors="0" tests="1" failures="0" skipped="0">
		<testcase name="inner" time="0.000041" classname="group"/>
	</testsuite>
	<!-- tests 4 -->
</testsuites>
`

// nodeTestReportSampleNode24 is the same report as Node 24 prints it: the cases carry a file attribute.
const nodeTestReportSampleNode24 = `<?xml version="1.0" encoding="utf-8"?>
<testsuites>
	<testcase name="passes" time="0.000484" classname="test" file="/p/a.test.ts"/>
	<testcase name="fails" time="0.000342" classname="test" file="/p/a.test.ts" failure="n should be 2">
		<failure type="testCodeFailure" message="n should be 2&#10;&#10;1 !== 2">[Error [ERR_TEST_FAILURE]: n]</failure>
	</testcase>
	<testcase name="skipped one" time="0.000035" classname="test" file="/p/a.test.ts"><skipped type="skipped" message="true"/></testcase>
	<testsuite name="group" time="0.000121" disabled="0" errors="0" tests="1" failures="0" skipped="0" file="/p/a.test.ts">
		<testcase name="inner" time="0.000041" classname="group" file="/p/a.test.ts"/>
	</testsuite>
</testsuites>
`

// nodeTestReportExpectedSampleCases is what both samples parse to.
func nodeTestReportExpectedSampleCases() []types.NodeTestCase {
	return []types.NodeTestCase{
		{Name: "passes", AtRoot: true},
		{Name: "fails", AtRoot: true, Failed: true, FailureType: "testCodeFailure", FailureMessage: "n should be 2\n\n1 !== 2"},
		{Name: "skipped one", AtRoot: true, Skipped: true},
		{Name: "group > inner"},
	}
}

// nodeTestReportNestedSuites returns a report with depth suites inside each other and one case at the deepest level.
func nodeTestReportNestedSuites(depth int) string {
	opening := strings.Repeat(`<testsuite name="s">`, depth)
	closing := strings.Repeat(`</testsuite>`, depth)
	return `<testsuites>` + opening + `<testcase name="deep"/>` + closing + `</testsuites>`
}

// T01 (R16): the section 4.3 sample parses into four cases; the Node 24 sample gives the same cases.
func TestParseNodeTestReportReadsCasesSuitesSkipsAndFailures(t *testing.T) {
	samples := map[string]string{"node22": nodeTestReportSample, "node24": nodeTestReportSampleNode24}
	for sampleName, sampleXML := range samples {
		t.Run(sampleName, func(t *testing.T) {
			report, err := build.ParseNodeTestReport([]byte(sampleXML))
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !reflect.DeepEqual(report.Cases, nodeTestReportExpectedSampleCases()) {
				t.Errorf("cases = %+v, want %+v", report.Cases, nodeTestReportExpectedSampleCases())
			}
		})
	}
}

// T02 (R16, E26): nested suite names are joined with " > "; cases of a level come before its suites; only root cases are AtRoot.
func TestParseNodeTestReportJoinsNestedSuiteNames(t *testing.T) {
	reportXML := `<testsuites>
<testsuite name="a"><testsuite name="b"><testsuite name="c"><testcase name="deep"/></testsuite><testcase name="mid"/></testsuite><testcase name="top"/></testsuite>
<testcase name="root"/>
</testsuites>`

	report, err := build.ParseNodeTestReport([]byte(reportXML))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	gotNames := []string{}
	for _, testCase := range report.Cases {
		gotNames = append(gotNames, testCase.Name)
		if testCase.AtRoot != (testCase.Name == "root") {
			t.Errorf("case %q AtRoot = %v", testCase.Name, testCase.AtRoot)
		}
	}
	wantNames := []string{"root", "a > top", "a > b > mid", "a > b > c > deep"}
	if !reflect.DeepEqual(gotNames, wantNames) {
		t.Errorf("names = %v, want %v", gotNames, wantNames)
	}
}

// T03 (R17, E09-E12, E28, E29, E30): malformed reports are rejected with a *NodeTestReportError; text before the root and 32 levels are accepted.
func TestParseNodeTestReportRejectsMalformedReports(t *testing.T) {
	rejected := map[string]string{
		"empty":             "",
		"only blanks":       "  \n ",
		"could not find":    "Could not find 'x.test.ts'",
		"root testsuite":    `<testsuite name="x"><testcase name="a"/></testsuite>`,
		"broken xml":        `<testsuites><testcase name="a"></testsuites>`,
		"33 levels":         nodeTestReportNestedSuites(33),
		"invalid utf8":      "<testsuites><testcase name=\"a\xff\"/></testsuites>",
		"other root":        `<report/>`,
		"unclosed root":     `<testsuites><testcase name="a"/>`,
		"text only no root": "warning: something",
	}
	for caseName, reportXML := range rejected {
		t.Run("rejects "+caseName, func(t *testing.T) {
			_, err := build.ParseNodeTestReport([]byte(reportXML))
			var reportError *build.NodeTestReportError
			if !errors.As(err, &reportError) {
				t.Fatalf("err = %v, want *NodeTestReportError", err)
			}
			if !strings.HasPrefix(err.Error(), "node test report is malformed:") {
				t.Errorf("message = %q", err.Error())
			}
		})
	}

	accepted := map[string]string{
		"text before root": "warning: something\n" + nodeTestReportSample,
		"32 levels":        nodeTestReportNestedSuites(32),
		"empty testsuites": `<testsuites/>`,
	}
	for caseName, reportXML := range accepted {
		t.Run("accepts "+caseName, func(t *testing.T) {
			if _, err := build.ParseNodeTestReport([]byte(reportXML)); err != nil {
				t.Errorf("unexpected error: %v", err)
			}
		})
	}
}

// T04 (R18, E16, E17, E37): every outcome maps to one status.
func TestClassifyNodeTestCaseMapsEachOutcome(t *testing.T) {
	testRows := []struct {
		name     string
		testCase types.NodeTestCase
		want     sharedmodels.CheckStatus
	}{
		{"skipped", types.NodeTestCase{Skipped: true}, sharedmodels.CheckStatusSkipped},
		{"todo is skipped", types.NodeTestCase{Skipped: true, Failed: false}, sharedmodels.CheckStatusSkipped},
		{"skipped wins over failed", types.NodeTestCase{Skipped: true, Failed: true, FailureType: "testCodeFailure"}, sharedmodels.CheckStatusSkipped},
		{"pass", types.NodeTestCase{}, sharedmodels.CheckStatusPass},
		{"code failure", types.NodeTestCase{Failed: true, FailureType: "testCodeFailure", FailureMessage: "x"}, sharedmodels.CheckStatusFail},
		{"hook failure", types.NodeTestCase{Failed: true, FailureType: "hookFailed", FailureMessage: "x"}, sharedmodels.CheckStatusFail},
		{"timeout", types.NodeTestCase{Failed: true, FailureType: "testTimeoutFailure", FailureMessage: "x"}, sharedmodels.CheckStatusErrorInfra},
		{"cancelled by parent", types.NodeTestCase{Failed: true, FailureType: "cancelledByParent", FailureMessage: "x"}, sharedmodels.CheckStatusErrorInfra},
		{"infra marker", types.NodeTestCase{Failed: true, FailureType: "testCodeFailure", FailureMessage: "[forge-infra] fixture missing"}, sharedmodels.CheckStatusErrorInfra},
		{"marker in the middle is a fail", types.NodeTestCase{Failed: true, FailureType: "testCodeFailure", FailureMessage: "x [forge-infra]"}, sharedmodels.CheckStatusFail},
		{"empty message is a fail", types.NodeTestCase{Failed: true, FailureType: "testCodeFailure"}, sharedmodels.CheckStatusFail},
	}
	for _, testRow := range testRows {
		t.Run(testRow.name, func(t *testing.T) {
			if got := build.ClassifyNodeTestCase(testRow.testCase); got != testRow.want {
				t.Errorf("status = %q, want %q", got, testRow.want)
			}
		})
	}
}

// recordedNodeText reads one recorded output of a real node run (testdata/node_reports; node v26.8.1).
func recordedNodeText(t *testing.T, name string) string {
	t.Helper()

	content, err := os.ReadFile(filepath.Join("testdata", "node_reports", name))
	if err != nil {
		t.Fatalf("could not read the recorded node output: %v", err)
	}
	return string(content)
}

// PQ-1: node writes a quote as &quot; and then escapes the & again, so the parsed texts must turn it back.
func TestParseNodeTestReportDecodesTheQuotesOfARecordedReport(t *testing.T) {
	report, err := build.ParseNodeTestReport([]byte(recordedNodeText(t, "wrong_value.xml")))

	if err != nil {
		t.Fatalf("expected the recorded report to parse, got %v", err)
	}
	message := report.Cases[0].FailureMessage
	if !strings.Contains(message, `must equal its "expected"`) || strings.Contains(message, "&quot;") {
		t.Errorf("expected plain quotes in the message, got %q", message)
	}
	quotedName := `<testsuites><testcase name="case: &amp;quot;new&amp;quot;"/></testsuites>`
	report, err = build.ParseNodeTestReport([]byte(quotedName))
	if err != nil || report.Cases[0].Name != `case: "new"` {
		t.Errorf("expected plain quotes in the name, got %+v %v", report.Cases, err)
	}
}
