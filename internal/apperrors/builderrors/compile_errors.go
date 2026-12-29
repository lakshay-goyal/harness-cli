package builderrors

import (
	"fmt"
	"strings"
	"unicode"

	"harness_cli/internal/apperrors/sharederrors"
)

// compileControlCharacterReplacement stands in for every control character of text that came from outside Forge
// (a target name, node's stderr, node's --version output), so it cannot disturb the terminal.
const compileControlCharacterReplacement = "?"

// ErrUnknownCompileTarget means `forge compile --target` named a target that is not registered.
type ErrUnknownCompileTarget struct {
	Name  string
	Known []string // registered target names, byte order
}

// NewErrUnknownCompileTarget creates an ErrUnknownCompileTarget.
func NewErrUnknownCompileTarget(name string, known []string) error {
	return &ErrUnknownCompileTarget{Name: name, Known: known}
}

func (e *ErrUnknownCompileTarget) Error() string {
	return fmt.Sprintf("unknown compile target %q; known targets: %s", printableCompileText(e.Name), strings.Join(e.Known, ", "))
}

func (e *ErrUnknownCompileTarget) ExitCode() int     { return sharederrors.ExitCodeInvalidInput }
func (e *ErrUnknownCompileTarget) ErrorCode() string { return "unknown_compile_target" }

// ErrCompileSpecInvalid means spec.yaml breaks S05's rules, so it cannot be compiled.
type ErrCompileSpecInvalid struct {
	ProblemCount int
	FirstPath    string
	FirstMessage string
}

// NewErrCompileSpecInvalid creates an ErrCompileSpecInvalid.
func NewErrCompileSpecInvalid(problemCount int, firstPath string, firstMessage string) error {
	return &ErrCompileSpecInvalid{ProblemCount: problemCount, FirstPath: firstPath, FirstMessage: firstMessage}
}

func (e *ErrCompileSpecInvalid) Error() string {
	problemWord := "problems"
	if e.ProblemCount == 1 {
		problemWord = "problem"
	}
	return fmt.Sprintf("spec.yaml has %d %s; first: %s: %s; ask Forge in the chat to fix the design", e.ProblemCount, problemWord, e.FirstPath, e.FirstMessage)
}

func (e *ErrCompileSpecInvalid) ExitCode() int     { return sharederrors.ExitCodeInvalidInput }
func (e *ErrCompileSpecInvalid) ErrorCode() string { return "compile_spec_invalid" }

// ErrCompileSpecUnsupported means a valid spec holds something the compile target cannot turn into code.
type ErrCompileSpecUnsupported struct {
	NodeID         string // a node id, or "trigger" / "edges"; "" when no node is at fault
	Field          string // the node's field, or the whole place when NodeID is "", such as "schema name digest"
	Reason         string
	SuggestedValue string // the value the builder can accept, or a safe example when the exact value is user data
}

// NewErrCompileSpecUnsupported creates an ErrCompileSpecUnsupported with the suggested value derived from the field.
func NewErrCompileSpecUnsupported(nodeID string, field string, reason string) error {
	return &ErrCompileSpecUnsupported{NodeID: nodeID, Field: field, Reason: reason, SuggestedValue: suggestedValueFor(field, reason)}
}

// suggestedFixedValues are the static suggested values for refused fields.
var suggestedFixedValues = map[string]string{
	"on_fail":         "stop or route(<direct successor>)",
	"uses":            "mcp:<connector>/<operation>",
	"out.schema":      "a schema name in schemas whose type is object",
	"idempotency_key": "sha256(run_id)",
	"id":              "lowercase letters, digits and _ starting with a letter",
	"in":              "<earlier_node>.out or <earlier_node>.out.<field>",
	"retry":           "max 10 or less; on entries 429, 5xx, timeout or 500-599",
	"timeout":         "30s",
	"human.timeout":   "30s",
	"tz":              "an IANA time zone such as Europe/London",
	"tools":           "Edit, Glob, Grep, NotebookEdit, Read, WebFetch, WebSearch, Write or mcp:<connector>/<operation>",
	"effects":         "write or external_write",
	"model":           "a short model name Forge knows, or a model id",
	"settings.model":  "a short model name Forge knows, or a model id",
}

// suggestedValueFor gives the value a person can copy or ask Forge to apply for a refused field.
func suggestedValueFor(field string, reason string) string {
	if strings.HasPrefix(field, "schema name ") {
		return suggestedSchemaNameValue(field, reason)
	}
	if value, found := suggestedFixedValues[field]; found {
		return value
	}
	switch field {
	case "kind":
		return suggestedKindValue(reason)
	case "edges":
		return suggestedEdgesValue(reason)
	case "human", "replay", "rules":
		return "remove " + field
	}
	return "remove or change " + field + " to a value the target accepts"
}

func suggestedSchemaNameValue(field string, reason string) string {
	name := strings.TrimPrefix(field, "schema name ")
	if strings.HasPrefix(reason, "the generated TypeScript uses this name itself; use ") {
		return strings.TrimPrefix(reason, "the generated TypeScript uses this name itself; use ")
	}
	return capitaliseSchemaName(name)
}

func suggestedKindValue(reason string) string {
	if strings.Contains(reason, "needs exactly one agent") {
		return "agent"
	}
	return "trigger"
}

func suggestedEdgesValue(reason string) string {
	if strings.Contains(reason, "allows no edges") {
		return "no edges"
	}
	if strings.HasPrefix(reason, "the only edge allowed is ") {
		return strings.TrimPrefix(reason, "the only edge allowed is ")
	}
	return "edges with no cycles and only known node ids"
}

// capitaliseSchemaName turns digest into Digest and news_item into NewsItem for the suggestion only.
func capitaliseSchemaName(name string) string {
	parts := strings.FieldsFunc(name, func(character rune) bool {
		return character == '_' || character == '-' || character == ' ' || character == '.'
	})
	built := ""
	for _, part := range parts {
		if part == "" {
			continue
		}
		built += strings.ToUpper(part[:1]) + part[1:]
	}
	if built == "" {
		return name
	}
	return built
}

func (e *ErrCompileSpecUnsupported) Error() string {
	place := "cannot compile " + e.Field
	if e.NodeID != "" {
		place = fmt.Sprintf("cannot compile node %q field %s", e.NodeID, e.Field)
	}
	suggestion := e.SuggestedValue
	if strings.TrimSpace(suggestion) == "" {
		suggestion = suggestedValueFor(e.Field, e.Reason)
	}
	return fmt.Sprintf("%s: %s; suggested value: %s; say \"fix it\" in the chat", place, e.Reason, suggestion)
}

func (e *ErrCompileSpecUnsupported) ExitCode() int     { return sharederrors.ExitCodeInvalidInput }
func (e *ErrCompileSpecUnsupported) ErrorCode() string { return "compile_spec_unsupported" }

// ErrBuildCheckMissedRefusal means the build refused a design that the build check had accepted. The two must always
// agree, so this is a mistake in Forge and not in the design.
type ErrBuildCheckMissedRefusal struct {
	Target string
	Err    error
}

// NewErrBuildCheckMissedRefusal creates an ErrBuildCheckMissedRefusal.
func NewErrBuildCheckMissedRefusal(target string, err error) error {
	return &ErrBuildCheckMissedRefusal{Target: target, Err: err}
}

func (e *ErrBuildCheckMissedRefusal) Error() string {
	return fmt.Sprintf("this is a Forge bug, do not edit the design: the build check (L0-17) accepted it for %s, but the build refused it: %v", e.Target, e.Err)
}

func (e *ErrBuildCheckMissedRefusal) Unwrap() error     { return e.Err }
func (e *ErrBuildCheckMissedRefusal) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrBuildCheckMissedRefusal) ErrorCode() string { return "build_check_missed_refusal" }

// ErrRenderingTemplate means a compile template could not be read, parsed or rendered,
// or two templates would write the same output file.
type ErrRenderingTemplate struct {
	TemplatePath string
	Err          error
}

// NewErrRenderingTemplate creates an ErrRenderingTemplate.
func NewErrRenderingTemplate(templatePath string, err error) error {
	return &ErrRenderingTemplate{TemplatePath: templatePath, Err: err}
}

func (e *ErrRenderingTemplate) Error() string {
	return fmt.Sprintf("rendering template %s: %v", e.TemplatePath, e.Err)
}

func (e *ErrRenderingTemplate) Unwrap() error     { return e.Err }
func (e *ErrRenderingTemplate) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrRenderingTemplate) ErrorCode() string { return "template_render_failed" }

// ErrWritingCompiledProject means one output file of a compile could not be written (or checked).
type ErrWritingCompiledProject struct {
	Path string
	Err  error
}

// NewErrWritingCompiledProject creates an ErrWritingCompiledProject.
func NewErrWritingCompiledProject(path string, err error) error {
	return &ErrWritingCompiledProject{Path: path, Err: err}
}

func (e *ErrWritingCompiledProject) Error() string {
	return fmt.Sprintf("writing %s: %v", e.Path, e.Err)
}

func (e *ErrWritingCompiledProject) Unwrap() error     { return e.Err }
func (e *ErrWritingCompiledProject) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrWritingCompiledProject) ErrorCode() string { return "compile_write_failed" }

// ErrNodeNotInstalled means the program that runs TypeScript cannot be found or started.
type ErrNodeNotInstalled struct {
	Command string
	Err     error
}

// NewErrNodeNotInstalled creates an ErrNodeNotInstalled.
func NewErrNodeNotInstalled(command string, err error) error {
	return &ErrNodeNotInstalled{Command: command, Err: err}
}

func (e *ErrNodeNotInstalled) Error() string {
	return fmt.Sprintf("node is not installed or cannot start (%q); install Node 22.18 or newer, or set FORGE_NODE_COMMAND", printableCompileText(e.Command))
}

func (e *ErrNodeNotInstalled) Unwrap() error     { return e.Err }
func (e *ErrNodeNotInstalled) ExitCode() int     { return sharederrors.ExitCodeDependencyUnavailable }
func (e *ErrNodeNotInstalled) ErrorCode() string { return "node_not_installed" }

// ErrNodeTooOld means node runs but is older than the version generated projects need.
type ErrNodeTooOld struct {
	Command string
	Found   string
	Minimum string
}

// NewErrNodeTooOld creates an ErrNodeTooOld.
func NewErrNodeTooOld(command string, found string, minimum string) error {
	return &ErrNodeTooOld{Command: command, Found: found, Minimum: minimum}
}

func (e *ErrNodeTooOld) Error() string {
	return fmt.Sprintf("node %s is too old; Forge needs %s or newer", printableCompileText(e.Found), e.Minimum)
}

func (e *ErrNodeTooOld) ExitCode() int     { return sharederrors.ExitCodeDependencyUnavailable }
func (e *ErrNodeTooOld) ErrorCode() string { return "node_too_old" }

// ErrNodeVersionUnreadable means `node --version` failed or printed something that is not a version.
type ErrNodeVersionUnreadable struct {
	Command string
	Output  string // at most 200 characters
}

// NewErrNodeVersionUnreadable creates an ErrNodeVersionUnreadable.
func NewErrNodeVersionUnreadable(command string, output string) error {
	return &ErrNodeVersionUnreadable{Command: command, Output: output}
}

func (e *ErrNodeVersionUnreadable) Error() string {
	return fmt.Sprintf("cannot read the node version from %q", printableCompileText(e.Output))
}

func (e *ErrNodeVersionUnreadable) ExitCode() int     { return sharederrors.ExitCodeDependencyUnavailable }
func (e *ErrNodeVersionUnreadable) ErrorCode() string { return "node_version_unreadable" }

// ErrCompileCheckFailed means `node src/main.ts --check` ran but the compiled project did not load.
//
// The field is called ExitCode (node's exit code), so the type cannot also have an ExitCode() method.
// It unwraps to compileCheckFailedProcessExit, which carries Forge's exit code 6, so ExitCodeFor still
// finds it through errors.As (the same shape as ErrJudgeFailed).
type ErrCompileCheckFailed struct {
	ExitCode int
	Detail   string // at most 200 characters
}

// NewErrCompileCheckFailed creates an ErrCompileCheckFailed.
func NewErrCompileCheckFailed(exitCode int, detail string) error {
	return &ErrCompileCheckFailed{ExitCode: exitCode, Detail: detail}
}

func (e *ErrCompileCheckFailed) Error() string {
	return fmt.Sprintf("the compiled project does not load (node exit %d): %s", e.ExitCode, printableCompileText(e.Detail))
}

func (e *ErrCompileCheckFailed) Unwrap() error     { return compileCheckFailedProcessExit{} }
func (e *ErrCompileCheckFailed) ErrorCode() string { return "compile_check_failed" }

// compileCheckFailedProcessExit gives ErrCompileCheckFailed its Forge exit code (6).
type compileCheckFailedProcessExit struct{}

func (compileCheckFailedProcessExit) Error() string { return "the compile check failed" }
func (compileCheckFailedProcessExit) ExitCode() int { return sharederrors.ExitCodeCheckFailed }

// printableCompileText returns text with every control character replaced by "?".
func printableCompileText(text string) string {
	var builder strings.Builder
	for _, character := range text {
		if unicode.IsControl(character) {
			builder.WriteString(compileControlCharacterReplacement)
			continue
		}
		builder.WriteRune(character)
	}
	return builder.String()
}
