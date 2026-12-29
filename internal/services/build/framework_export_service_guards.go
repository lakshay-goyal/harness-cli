package build

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"unicode/utf8"

	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/services/shared"
)

// pythonBodyDecodeProblemPrefix starts the problem text of an answer that is not the python_body object.
const pythonBodyDecodeProblemPrefix = "the answer is not the python_body JSON object: "

// The Python definition each body kind must contain: build_prompt for llm nodes, body for every other kind.
const (
	pythonBodyFunctionLine   = "def body("
	pythonPromptFunctionLine = "def build_prompt("
)

// The Python runtime is synchronous and its context names are snake_case. A port that keeps the TypeScript
// `await` or `context.nodeId` still loads, so the load check cannot catch it; it would fail on every live run.
var (
	pythonAsyncPattern            = regexp.MustCompile(`\b(await|async\s+def)\b`)
	pythonCamelCaseContextPattern = regexp.MustCompile(`\bcontext\.[a-z]+[A-Z]\w*`)
)

// pythonBodyAnswerFields is the answer as decoded. Pointers tell a missing field (or null) from an empty string.
type pythonBodyAnswerFields struct {
	NodeID   *string                   `json:"node_id"`
	BodyPy   *string                   `json:"body_py"`
	PromptMD *string                   `json:"prompt_md"`
	Notes    *string                   `json:"notes"`
	Unknown  *string                   `json:"unknown,omitempty"`
	Problems []buildmodels.NodeProblem `json:"problems,omitempty"`
}

// ParsePythonBodyOutput decodes the builder's Python answer and checks it. The error is the problem text the retry
// quotes. An answer with an unknown reason holds nothing else.
func ParsePythonBodyOutput(raw json.RawMessage, node designmodels.SpecNode) (buildmodels.PythonBodyOutput, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var fields pythonBodyAnswerFields
	if err := decoder.Decode(&fields); err != nil {
		return buildmodels.PythonBodyOutput{}, errors.New(pythonBodyDecodeProblemPrefix + err.Error())
	}
	if _, err := decoder.Token(); err != io.EOF {
		return buildmodels.PythonBodyOutput{}, errors.New(pythonBodyDecodeProblemPrefix + "there is more data after the object")
	}
	if fields.Unknown != nil {
		return pythonUnknownAnswer(*fields.Unknown)
	}
	if fields.NodeID == nil || fields.BodyPy == nil || fields.Notes == nil {
		return buildmodels.PythonBodyOutput{}, errors.New(pythonBodyDecodeProblemPrefix + "node_id, body_py and notes are all required")
	}
	if problem := nodeProblemsProblem(fields.Problems); problem != "" {
		return buildmodels.PythonBodyOutput{}, errors.New(problem)
	}
	output := buildmodels.PythonBodyOutput{NodeID: *fields.NodeID, BodyPy: *fields.BodyPy, Notes: *fields.Notes, Problems: fields.Problems}
	if fields.PromptMD != nil {
		output.PromptMD = *fields.PromptMD
	}
	if problem := pythonBodyAnswerProblem(output, node); problem != "" {
		return buildmodels.PythonBodyOutput{}, errors.New(problem)
	}
	return output, nil
}

// pythonUnknownAnswer accepts a short reason and refuses a blank or too long one, as the TypeScript answer checks do.
func pythonUnknownAnswer(reason string) (buildmodels.PythonBodyOutput, error) {
	trimmedReason := strings.TrimSpace(reason)
	if trimmedReason == "" {
		return buildmodels.PythonBodyOutput{}, errors.New(unknownNeedsReasonText)
	}
	if len(trimmedReason) > maxUnknownReasonBytes {
		return buildmodels.PythonBodyOutput{}, errors.New(unknownReasonTooLongText)
	}
	return buildmodels.PythonBodyOutput{Unknown: trimmedReason}, nil
}

// pythonBodyAnswerProblem returns the first rule the answer breaks, or "". The field text, prompt and notes rules
// are the same table as the TypeScript answer checks.
func pythonBodyAnswerProblem(output buildmodels.PythonBodyOutput, node designmodels.SpecNode) string {
	if output.NodeID != node.ID {
		return shared.WrongShapeProblem("node_id", fmt.Sprintf("must be %q, got %q", node.ID, output.NodeID))
	}
	if strings.TrimSpace(output.BodyPy) == "" {
		return "body_py is empty"
	}
	if len(output.BodyPy) > maxNodeBodyBytes {
		return fmt.Sprintf("body_py is %d bytes; the limit is %d", len(output.BodyPy), maxNodeBodyBytes)
	}
	if fieldName := firstPythonBodyFieldThatIsNotText(output); fieldName != "" {
		return fieldName + " is not valid text"
	}
	if problem := pythonPromptAndNotesProblem(output, node.Kind); problem != "" {
		return problem
	}
	if pythonAsyncPattern.MatchString(output.BodyPy) {
		return "body_py uses async or await; the Python runtime is synchronous (see python_context_api)"
	}
	if name := pythonCamelCaseContextPattern.FindString(output.BodyPy); name != "" {
		return fmt.Sprintf("body_py uses %s; context names are snake_case (see python_context_api)", name)
	}
	requiredLine := requiredPythonFunctionLine(node.Kind)
	if !strings.Contains(output.BodyPy, requiredLine) {
		return fmt.Sprintf("body_py must define %s...) for a %s node", requiredLine, node.Kind)
	}
	return ""
}

// firstPythonBodyFieldThatIsNotText returns the first field holding invalid UTF-8 or a NUL byte, or "".
func firstPythonBodyFieldThatIsNotText(output buildmodels.PythonBodyOutput) string {
	fieldNames := []string{"body_py", "prompt_md", "notes"}
	fieldValues := []string{output.BodyPy, output.PromptMD, output.Notes}
	for index, value := range fieldValues {
		if !utf8.ValidString(value) || strings.ContainsRune(value, 0) {
			return fieldNames[index]
		}
	}
	return ""
}

// pythonPromptAndNotesProblem checks the prompt rules for the node kind and the notes limit.
func pythonPromptAndNotesProblem(output buildmodels.PythonBodyOutput, kind string) string {
	needsPrompt := NodeKindHasPrompt(kind)
	if needsPrompt && strings.TrimSpace(output.PromptMD) == "" {
		return "prompt_md is empty; llm nodes need a prompt"
	}
	if len(output.PromptMD) > maxNodePromptBytes {
		return fmt.Sprintf("prompt_md is %d bytes; the limit is %d", len(output.PromptMD), maxNodePromptBytes)
	}
	if !needsPrompt && output.PromptMD != "" {
		return fmt.Sprintf("prompt_md must be empty for a %s node", kind)
	}
	if len(output.Notes) > maxNodeNotesBytes {
		return fmt.Sprintf("notes is %d bytes; the limit is %d", len(output.Notes), maxNodeNotesBytes)
	}
	return ""
}

// requiredPythonFunctionLine is the definition the body file of a kind must contain.
func requiredPythonFunctionLine(kind string) string {
	if kind == designmodels.NodeKindLLM {
		return pythonPromptFunctionLine
	}
	return pythonBodyFunctionLine
}
