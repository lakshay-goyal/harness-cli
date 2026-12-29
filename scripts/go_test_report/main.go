// Command go_test_report reads the events of `go test -json` and prints them the way `go test` does: one line per
// package, plus the output of failed tests. At the end it adds what `go test` hides: one NOT RUN line, with the reason,
// for every skipped test. scripts/run_go_tests.sh runs it.
package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
)

// The results a test or a package can end with, as `go test -json` names them.
const (
	resultPass = "pass"
	resultSkip = "skip"
	resultFail = "fail"
)

// noReasonText is the reason of a test that called t.SkipNow without a text.
const noReasonText = "the test gives no reason"

// sourcePositionPattern matches the "file_test.go:12: " that Go writes before a test's own text.
var sourcePositionPattern = regexp.MustCompile(`^\S+\.go:\d+: `)

// progressLinePattern matches the lines Go itself writes between the output of tests, such as "=== RUN   TestName". It
// names them one by one, because a test may print a heading of its own that starts with "=== ".
var progressLinePattern = regexp.MustCompile(`^=== (RUN|PAUSE|CONT|NAME|ATTR|ARTIFACTS)\s`)

// testEvent is one line of `go test -json`; `go doc test2json` describes the fields.
type testEvent struct {
	Action  string `json:"Action"`
	Package string `json:"Package"`
	Test    string `json:"Test"` // blank for an event of the whole package
	Output  string `json:"Output"`
}

// testName is one test of one package. A blank test is the package itself.
type testName struct {
	packageName string
	test        string
}

// testReport keeps the output of every test that has not ended yet, and the NOT RUN lines so far.
type testReport struct {
	label       string
	out         io.Writer
	outputLines map[testName][]string
	notRunLines []string
}

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: go test -json ... | go_test_report <label>")
		os.Exit(2) //nolint:forbidigo // developer script: main reports its own exit status
	}
	if err := reportTests(os.Args[1], os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "go_test_report:", err)
		os.Exit(1) //nolint:forbidigo // developer script: main reports its own exit status
	}
}

// reportTests prints every event of input, and the NOT RUN lines when the input ends.
func reportTests(label string, input io.Reader, out io.Writer) error {
	report := &testReport{label: label, out: out, outputLines: map[testName][]string{}}
	reader := bufio.NewReader(input) // not a Scanner: one line of output may be very long
	for {
		line, err := reader.ReadString('\n')
		if line != "" {
			report.addLine(line)
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
	}
	for _, notRunLine := range report.notRunLines {
		fmt.Fprintln(out, notRunLine)
	}
	return nil
}

// addLine handles one line of input. A line that is no event is printed as it is.
func (report *testReport) addLine(line string) {
	var event testEvent
	if err := json.Unmarshal([]byte(line), &event); err != nil {
		fmt.Fprint(report.out, line)
		return
	}
	name := testName{packageName: event.Package, test: event.Test}
	switch event.Action {
	case "build-output":
		fmt.Fprint(report.out, event.Output)
	case "output":
		report.outputLines[name] = append(report.outputLines[name], event.Output)
	case resultPass, resultSkip, resultFail:
		if event.Test == "" {
			report.endPackage(name, event.Action)
			return
		}
		report.endTest(name, event.Action)
	}
}

// endTest prints the output of a failed test and notes why a skipped test did not run.
func (report *testReport) endTest(name testName, result string) {
	lines := report.outputLines[name]
	delete(report.outputLines, name)
	switch result {
	case resultFail:
		report.printOutput(lines)
	case resultSkip:
		notRunLine := fmt.Sprintf("%s: NOT RUN %s %s (%s)", report.label, name.packageName, name.test, skipReason(lines))
		report.notRunLines = append(report.notRunLines, notRunLine)
	}
}

// endPackage prints the package's own line, such as "ok <package> 0.5s". For a failed package it first prints the output
// of the tests that never ended, because a crash or a time limit is in there.
func (report *testReport) endPackage(packageName testName, result string) {
	lines := report.outputLines[packageName]
	delete(report.outputLines, packageName)
	for name, unfinishedLines := range report.outputLines {
		if name.packageName != packageName.packageName {
			continue
		}
		if result == resultFail {
			report.printOutput(unfinishedLines)
		}
		delete(report.outputLines, name)
	}
	if result != resultFail && len(lines) > 0 {
		lines = lines[len(lines)-1:] // the lines before it are "PASS" and what the package printed itself
	}
	report.printOutput(lines)
}

// printOutput prints the lines without Go's own progress lines.
func (report *testReport) printOutput(lines []string) {
	for _, line := range lines {
		if !progressLinePattern.MatchString(line) {
			fmt.Fprint(report.out, line)
		}
	}
}

// skipReason joins what a skipped test said into one line, without file names and line numbers.
func skipReason(lines []string) string {
	words := []string{}
	for _, line := range lines {
		if progressLinePattern.MatchString(line) || strings.HasPrefix(line, "--- SKIP") {
			continue
		}
		text := sourcePositionPattern.ReplaceAllString(strings.TrimSpace(line), "")
		words = append(words, strings.Fields(text)...)
	}
	if len(words) == 0 {
		return noReasonText
	}
	return strings.Join(words, " ")
}
