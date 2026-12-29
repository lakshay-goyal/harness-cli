package build

import (
	"path"
	"regexp"
	"strings"

	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
)

// ownBodyCrashText starts the message of a test file that the step's own body stopped. The cause table reads it as a
// code failure.
const ownBodyCrashText = "the step's own body stopped the test file: "

// maxCrashErrorLines is how many lines of node's error text are kept after a crash.
const maxCrashErrorLines = 12

// testFileNameEnding ends the name of every generated node test file: tests/nodes/<node id>.test.ts.
const testFileNameEnding = ".test.ts"

// missingPackagePattern matches the text of node and Python for a package that is not installed.
var missingPackagePattern = regexp.MustCompile(`Cannot find package '|No module named `)

// missingForgeFilePattern matches node's text for a missing file of the Forge runtime inside the product.
var missingForgeFilePattern = regexp.MustCompile(`Cannot find module '[^'\n]*[/\\]src[/\\](runtime|forge)[/\\]`)

// errorLinePattern matches the line of a stack trace that names the error, such as "SyntaxError: ...".
var errorLinePattern = regexp.MustCompile(`(?m)^[A-Za-z]*Error\b.*: .*$`)

// explainCrash adds node's error text to a crash result. A crash inside the step's own body becomes a fail, so the
// builder can repair it; a missing package or runtime file is not the body's fault and stays an infrastructure error.
func explainCrash(crash verifymodels.NodeResult, testFilePath string, stderr string) verifymodels.NodeResult {
	errorText := firstErrorLines(stderr)
	if errorText == "" {
		return cutLongFailureMessages(crash)
	}
	nodeID := strings.TrimSuffix(path.Base(testFilePath), testFileNameEnding)
	if isMissingInstallText(stderr) || !namesNodeBody(stderr, nodeID) {
		message := "test file stopped before reporting its tests: " + errorText
		return nodeResultWithFailure(sharedmodels.CheckStatusErrorInfra, testFileCrashAssertion, message)
	}
	return nodeResultWithFailure(sharedmodels.CheckStatusFail, testFileCrashAssertion, ownBodyCrashText+errorText)
}

// isMissingInstallText reports a missing npm or Python package or a missing file of the Forge runtime.
func isMissingInstallText(stderr string) bool {
	return missingPackagePattern.MatchString(stderr) || missingForgeFilePattern.MatchString(stderr)
}

// namesNodeBody reports whether an error text points at the TypeScript or Python body of this step. When a
// TypeScript body misses its export, node names the step's node.ts instead.
func namesNodeBody(stderr string, nodeID string) bool {
	text := strings.ReplaceAll(stderr, `\`, "/")
	missesExport := strings.Contains(text, "module './body.ts' does not provide an export") &&
		strings.Contains(text, nodeBodyFolderPrefix+nodeID+"/node.ts")
	return missesExport || strings.Contains(text, NodeBodyPath(nodeID)) || strings.Contains(text, "nodes/"+nodeID+"_body.py")
}

// firstErrorLines returns the line that names the error, followed by the first lines of the error text.
func firstErrorLines(stderr string) string {
	return errorLinesAfter(errorLinePattern.FindString(stderr), stderr)
}

// failedStepText is firstErrorLines for a whole-workflow run: the program's line about the failed step comes first,
// because a body or a package may have printed many lines before it.
func failedStepText(nodeID string, detail string) string {
	stepLinePattern := regexp.MustCompile(`(?m)^step ` + regexp.QuoteMeta(nodeID) + ` failed: .*$`)
	if stepLine := stepLinePattern.FindString(detail); stepLine != "" {
		return errorLinesAfter(stepLine, detail)
	}
	return firstErrorLines(detail)
}

// errorLinesAfter returns errorLine followed by the first lines of the error text. Lines about node's own files say
// nothing about the step and are left out.
func errorLinesAfter(errorLine string, stderr string) string {
	errorLine = strings.TrimRight(errorLine, "\r ")
	keptLines := []string{}
	for _, line := range strings.Split(strings.ReplaceAll(stderr, "\r\n", "\n"), "\n") {
		if strings.TrimSpace(line) != "" && !strings.Contains(line, "node:internal/") && len(keptLines) < maxCrashErrorLines {
			keptLines = append(keptLines, strings.TrimRight(line, " "))
		}
	}
	if errorLine == "" || (len(keptLines) > 0 && keptLines[0] == errorLine) {
		return strings.Join(keptLines, "\n")
	}
	return errorLine + "\n" + strings.Join(keptLines, "\n")
}
