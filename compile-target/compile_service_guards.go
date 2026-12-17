package compiletarget

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// outDirectoryField and blankOutReason are the ErrInvalidInput of a blank --out.
const (
	outDirectoryField = "out"
	blankOutReason    = "must not be blank"
)

// compileCheckDetailLimit is the most characters of node's output an ErrCompileCheckFailed keeps.
const compileCheckDetailLimit = 200

// timedOutExitCode is the node exit code recorded when the check was stopped by its timeout.
const timedOutExitCode = -1

// unexpectedCheckLineStart begins the detail of a check whose first stdout line is not the check line.
const unexpectedCheckLineStart = "the first line is not the check line: "

// nodeVersionPattern reads vMAJOR.MINOR.PATCH with an optional pre-release suffix, which the compare ignores.
var nodeVersionPattern = regexp.MustCompile(`^v([0-9]+)\.([0-9]+)\.([0-9]+)(-[0-9A-Za-z.-]+)?$`)

// nodeErrorLinePattern matches the line node prints for an uncaught error, such as
// "SyntaxError: Invalid regular expression: missing /" or "Error [ERR_MODULE_NOT_FOUND]: Cannot find package 'x'".
var nodeErrorLinePattern = regexp.MustCompile(`^[A-Za-z_$]*(Error|Exception)( \[[A-Za-z0-9_]+\])?: `)

// nodeVersionFooterPattern matches the "Node.js v24.22.0" line node prints after an uncaught error.
var nodeVersionFooterPattern = regexp.MustCompile(`^Node\.js v[0-9]`)

// guardOutDirectory refuses an --out that is given but blank after trimming.
func (service *compileService) guardOutDirectory(outDirectory string) error {
	if outDirectory != "" && strings.TrimSpace(outDirectory) == "" {
		return sharederrors.NewErrInvalidInput(outDirectoryField, blankOutReason)
	}
	return nil
}

// targetNeedsNode reports whether a target's output is checked with node: TypeScript and the Agent SDK engine.
func targetNeedsNode(target types.CompileTarget) bool {
	return target.Name() == buildmodels.CompileTargetTypeScript || target.Name() == FrameworkAgentSDK
}

// guardSpecHasNoProblems turns S05's problems into ErrCompileSpecInvalid with the count and the first problem.
func guardSpecHasNoProblems(problems []designmodels.SpecValidationProblem) error {
	if len(problems) == 0 {
		return nil
	}
	return builderrors.NewErrCompileSpecInvalid(len(problems), problems[0].Path, problems[0].Message)
}

// GuardNodeVersion accepts node v22.18.0 or newer. An older one is ErrNodeTooOld; text that is not
// vMAJOR.MINOR.PATCH (optional pre-release suffix) is ErrNodeVersionUnreadable.
func GuardNodeVersion(nodeCommand string, versionText string) error {
	foundVersion, isReadable := parseNodeVersion(versionText)
	if !isReadable {
		return builderrors.NewErrNodeVersionUnreadable(nodeCommand, versionText)
	}
	minimumVersion, _ := parseNodeVersion("v" + minimumNodeVersion)
	for index := range foundVersion {
		if foundVersion[index] > minimumVersion[index] {
			return nil
		}
		if foundVersion[index] < minimumVersion[index] {
			return builderrors.NewErrNodeTooOld(nodeCommand, versionText, "v"+minimumNodeVersion)
		}
	}
	return nil
}

// parseNodeVersion returns [major, minor, patch], or false when the text is not a readable version.
func parseNodeVersion(versionText string) ([3]int, bool) {
	match := nodeVersionPattern.FindStringSubmatch(versionText)
	if match == nil {
		return [3]int{}, false
	}
	var version [3]int
	for index := range version {
		number, err := strconv.Atoi(match[index+1])
		if err != nil {
			return [3]int{}, false
		}
		version[index] = number
	}
	return version, true
}

// EvaluateCompileCheck passes only when node exited 0 and its first stdout line is the check line; the current
// product prints {"ok":true,"nodes":<n>,"spec_hash":"<hash>","framework":"<name>","framework_available":true},
// and the older contract {"ok":true,"nodes":<n>,"spec_hash":"<hash>"} stays accepted. Later lines are ignored.
func EvaluateCompileCheck(result types.NodeRunResult, nodeCount int, specHash string) error {
	if result.ExitCode != 0 {
		return builderrors.NewErrCompileCheckFailed(result.ExitCode, NodeFailureLine(string(result.Stderr)))
	}
	firstLine, _, _ := strings.Cut(string(result.Stdout), "\n")
	firstLine = strings.TrimSuffix(firstLine, "\r")
	if firstLine == expectedCheckLine(nodeCount, specHash) || isExtendedCheckLine(firstLine, nodeCount, specHash) {
		return nil
	}
	return builderrors.NewErrCompileCheckFailed(result.ExitCode, FirstCharactersOfCheckOutput(unexpectedCheckLineStart+firstLine))
}

// extendedCheckLinePattern matches the current Node check line in its fixed key order with a known framework name.
var extendedCheckLinePattern = regexp.MustCompile(`^\{"ok":true,"nodes":[0-9]+,"spec_hash":"[0-9a-f]{64}","framework":"(typescript|agent-sdk)","framework_available":true\}$`)

// isExtendedCheckLine reports whether firstLine is the current extended check line for this node count and hash.
func isExtendedCheckLine(firstLine string, nodeCount int, specHash string) bool {
	if !extendedCheckLinePattern.MatchString(firstLine) {
		return false
	}
	for _, framework := range []string{"typescript", "agent-sdk"} {
		if firstLine == `{"ok":true,"nodes":`+strconv.Itoa(nodeCount)+`,"spec_hash":`+sharedJSONText(specHash)+`,"framework":"`+framework+`","framework_available":true}` {
			return true
		}
	}
	return false
}

func sharedJSONText(text string) string {
	return `"` + strings.ReplaceAll(strings.ReplaceAll(text, `\`, `\\`), `"`, `\"`) + `"`
}

// pythonCheckLine is the first stdout line of `python3 main.py --check`.
type pythonCheckLine struct {
	Check              string `json:"check"`
	Framework          string `json:"framework"`
	Nodes              int    `json:"nodes"`
	SpecHash           string `json:"spec_hash"`
	FrameworkAvailable bool   `json:"framework_available"`
	FrameworkVersion   string `json:"framework_version"` // "" for plain python, which has no framework package
}

// pythonCheckOK is the check field of a project that loaded.
const pythonCheckOK = "ok"

// Reasons of a Python product that was built, not run, when the environment itself gave none.
const (
	environmentNotCheckedReason  = "nobody checked its Python environment"
	pinnedFrameworkNotSeenReason = "main.py --check did not find the pinned framework version"
	notCheckedReasonPrefix       = "not checked: "
)

// evaluatePythonCheck accepts exit 0 with a first line that names this framework, node count and spec hash. It returns
// whether the framework is installed at the pinned version. When it is not, the project still loads: it was built,
// but it has not run.
func evaluatePythonCheck(framework string, result types.ProcessResult, nodeCount int, specHash string) (bool, error) {
	if result.ExitCode != 0 {
		return false, builderrors.NewErrPythonCheckFailed(framework, result.ExitCode, LastNonBlankLine(string(result.Stderr)))
	}
	firstLine, _, _ := strings.Cut(string(result.Stdout), "\n")
	firstLine = strings.TrimSuffix(firstLine, "\r")
	var checkLine pythonCheckLine
	decodeError := json.Unmarshal([]byte(firstLine), &checkLine)
	if decodeError != nil || checkLine.Check != pythonCheckOK || checkLine.Framework != framework ||
		checkLine.Nodes != nodeCount || checkLine.SpecHash != specHash {
		return false, builderrors.NewErrPythonCheckFailed(framework, result.ExitCode, FirstCharactersOfCheckOutput(unexpectedCheckLineStart+firstLine))
	}
	pinned, err := shared.FrameworkVersionOf(framework)
	if err != nil {
		return false, err
	}
	return checkLine.FrameworkAvailable && checkLine.FrameworkVersion == pinned.Version, nil
}

// expectedCheckLine is the line a good project prints for `--check`.
func expectedCheckLine(nodeCount int, specHash string) string {
	return `{"ok":true,"nodes":` + strconv.Itoa(nodeCount) + `,"spec_hash":` + shared.JSONText(specHash) + `}`
}

// LastNonBlankLine returns the last line of text that is not blank, cut to 200 characters ("" when none).
func LastNonBlankLine(text string) string {
	lines := strings.Split(text, "\n")
	for index := len(lines) - 1; index >= 0; index-- {
		line := strings.TrimSpace(lines[index])
		if line != "" {
			return FirstCharactersOfCheckOutput(line)
		}
	}
	return ""
}

// NodeFailureLine returns the stderr line that says why node failed, cut to 200 characters. Node ends every
// uncaught error with its version ("Node.js v24.22.0"), so the last line alone never says what went wrong: the
// detail is the first "<Name>Error: …" line, else the last non-blank line that is not the version footer
// ("" when there is none).
func NodeFailureLine(stderr string) string {
	lines := strings.Split(stderr, "\n")
	errorLine := firstNodeErrorLine(lines)
	if errorLine == "" {
		return FirstCharactersOfCheckOutput(lastLineBeforeNodeFooter(lines))
	}
	return FirstCharactersOfCheckOutput(errorLine)
}

// firstNodeErrorLine returns the first unindented line node prints for an uncaught error, or "".
func firstNodeErrorLine(lines []string) string {
	for _, line := range lines {
		line = strings.TrimSuffix(line, "\r")
		if nodeErrorLinePattern.MatchString(line) {
			return strings.TrimSpace(line)
		}
	}
	return ""
}

// lastLineBeforeNodeFooter returns the last non-blank line that is not node's version footer, or "".
func lastLineBeforeNodeFooter(lines []string) string {
	for index := len(lines) - 1; index >= 0; index-- {
		line := strings.TrimSpace(lines[index])
		if line != "" && !nodeVersionFooterPattern.MatchString(line) {
			return line
		}
	}
	return ""
}

// FirstCharactersOfCheckOutput cuts text to 200 characters by rune, so the result stays valid UTF-8.
func FirstCharactersOfCheckOutput(text string) string {
	if utf8.RuneCountInString(text) <= compileCheckDetailLimit {
		return text
	}
	return string([]rune(text)[:compileCheckDetailLimit])
}

// timedOutDetail is the detail of a check stopped by its timeout, for example "timed out after 60s".
func timedOutDetail(timeout time.Duration) string {
	return "timed out after " + strconv.Itoa(int(timeout.Seconds())) + "s"
}
