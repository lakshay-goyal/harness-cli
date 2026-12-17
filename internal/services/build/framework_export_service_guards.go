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
	NodeID   *string `json:"node_id"`
	BodyPy   *string `json:"body_py"`
	PromptMD *string `json:"prompt_md"`
	Notes    *string `json:"notes"`
}

// ParsePythonBodyOutput decodes the builder's port answer and checks it. The error is the problem text the retry quotes.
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
	if fields.NodeID == nil || fields.BodyPy == nil || fields.Notes == nil {
		return buildmodels.PythonBodyOutput{}, errors.New(pythonBodyDecodeProblemPrefix + "node_id, body_py and notes are all required")
	}
	output := buildmodels.PythonBodyOutput{NodeID: *fields.NodeID, BodyPy: *fields.BodyPy, Notes: *fields.Notes}
	if fields.PromptMD != nil {
		output.PromptMD = *fields.PromptMD
	}
	if problem := pythonBodyAnswerProblem(output, node); problem != "" {
		return buildmodels.PythonBodyOutput{}, errors.New(problem)
	}
	return output, nil
}

// pythonBodyAnswerProblem returns the first rule the answer breaks, or "".
func pythonBodyAnswerProblem(output buildmodels.PythonBodyOutput, node designmodels.SpecNode) string {
	if output.NodeID != node.ID {
		return fmt.Sprintf("node_id must be %q, got %q", node.ID, output.NodeID)
	}
	if strings.TrimSpace(output.BodyPy) == "" {
		return "body_py is empty"
	}
	if len(output.BodyPy) > maxNodeBodyBytes {
		return fmt.Sprintf("body_py is %d bytes; the limit is %d", len(output.BodyPy), maxNodeBodyBytes)
	}
	if len(output.Notes) > maxNodeNotesBytes {
		return fmt.Sprintf("notes is %d bytes; the limit is %d", len(output.Notes), maxNodeNotesBytes)
	}
	if len(output.PromptMD) > maxNodePromptBytes {
		return fmt.Sprintf("prompt_md is %d bytes; the limit is %d", len(output.PromptMD), maxNodePromptBytes)
	}
	if node.Kind != designmodels.NodeKindLLM && output.PromptMD != "" {
		return fmt.Sprintf("prompt_md must be empty for a %s node", node.Kind)
	}
	if !utf8.ValidString(output.BodyPy) || strings.ContainsRune(output.BodyPy, 0) {
		return "body_py is not valid text"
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

// requiredPythonFunctionLine is the definition the body file of a kind must contain.
func requiredPythonFunctionLine(kind string) string {
	if kind == designmodels.NodeKindLLM {
		return pythonPromptFunctionLine
	}
	return pythonBodyFunctionLine
}
