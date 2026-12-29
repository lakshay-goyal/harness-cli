package agent

import (
	"regexp"
	"strings"

	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/types"
)

// StageOfTool names the stage of the project a tool works on, or "" for a tool that only reads or talks. `forge -p`
// uses it to tell a script that a stage did not finish. Two tools of one stage can repair each other's failure:
// repair_spec and run_design both give a design. An acceptance never repairs a failed simulation, so it is its own stage.
func StageOfTool(toolName string) string {
	switch toolName {
	case "start_project", "sign_intent":
		return "intake"
	case "run_research", "decide_gaps":
		return "research"
	case "run_design", repairSpecToolName:
		return "design"
	case "run_build":
		return "build"
	case "run_verify":
		return "verify"
	case "run_simulation":
		return "simulate"
	case "collect_acceptance":
		return "acceptance"
	case "render_report":
		return "report"
	}
	return ""
}

// NeedsYesOfPerson reports whether the work stops here until a person says yes, for example at the signature: the
// question takes no by itself, although no is not what Forge recommends.
func NeedsYesOfPerson(question sharedmodels.Question) bool {
	return defaultsToNo(question) && question.Recommended != sharedmodels.ConfirmAnswerNo
}

// IsOffer reports whether the question only offers something Forge can do without, for example more thinking after two
// failed repairs: no is the default and also what Forge recommends.
func IsOffer(question sharedmodels.Question) bool {
	return defaultsToNo(question) && question.Recommended == sharedmodels.ConfirmAnswerNo
}

// defaultsToNo reports whether a yes/no question takes no when nobody answers.
func defaultsToNo(question sharedmodels.Question) bool {
	return question.Kind == sharedmodels.QuestionKindConfirm && question.Default == sharedmodels.ConfirmAnswerNo
}

// verifyReportPathPattern finds the saved report in a result of run_verify: in the JSON, or in the notice of a cut one.
var verifyReportPathPattern = regexp.MustCompile(`"report_path": "([^"]+)"|the full result is in ([^;\n]+);`)

// htmlReportPathPattern finds the written page in a result of render_report. Its path starts inside the .forge folder.
var htmlReportPathPattern = regexp.MustCompile(`"OutputPath": "([^"]+)"`)

// ReportPathOf returns the project path of the report that a run_verify or render_report call saved, or "".
func ReportPathOf(call types.ToolCall, result types.ToolResult) string {
	switch call.Name {
	case "run_verify":
		// A blocked verify names its repair report first and the verify report last; the last one says the most.
		matches := verifyReportPathPattern.FindAllStringSubmatch(result.Text, -1)
		if len(matches) == 0 {
			return ""
		}
		lastMatch := matches[len(matches)-1]
		return lastMatch[1] + lastMatch[2]
	case "render_report":
		match := htmlReportPathPattern.FindStringSubmatch(result.Text)
		if match == nil {
			return ""
		}
		return forgeFolderPrefix + match[1]
	}
	return ""
}

// ToolFailureText returns the error of a failed tool on its own: without "error: " and without the details that follow it.
func ToolFailureText(result types.ToolResult) string {
	errorText, _, _ := strings.Cut(result.Text, ToolFailureDetailsStart)
	return strings.TrimSpace(strings.TrimPrefix(errorText, "error: "))
}
