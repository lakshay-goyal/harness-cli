package build

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"

	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/types"
)

// VerifiedNodeProblem is one builder problem hint that Forge checked and found true (S07 step 5).
type VerifiedNodeProblem struct {
	Kind   string
	Detail string
}

// filePathHintPattern finds a path-like word in a problem detail.
var filePathHintPattern = regexp.MustCompile(`[A-Za-z0-9_.\-/]+\.[A-Za-z0-9]+`)

// VerifyNodeProblems checks the model's problem hints. A missing_file is kept only when the file is really
// missing, and impossible_input only when the input example is absent or null. The model's word is never proof.
func VerifyNodeProblems(problems []buildmodels.NodeProblem, node designmodels.SpecNode, spec *designmodels.WorkflowSpec, store types.FileStore, inputExample json.RawMessage) []VerifiedNodeProblem {
	verified := []VerifiedNodeProblem{}
	for _, problem := range problems {
		switch problem.Kind {
		case "missing_file":
			if store != nil && isReallyMissingFile(store, problem.Detail) {
				verified = append(verified, VerifiedNodeProblem{Kind: problem.Kind, Detail: problem.Detail})
			}
		case "impossible_input":
			if isReallyImpossibleInput(problem.Detail, node, inputExample) {
				verified = append(verified, VerifiedNodeProblem{Kind: problem.Kind, Detail: problem.Detail})
			}
		}
	}
	return verified
}

// isReallyMissingFile reports whether the path named in detail does not exist in the project store.
func isReallyMissingFile(store types.FileStore, detail string) bool {
	pathHint := filePathHintPattern.FindString(detail)
	if pathHint == "" {
		pathHint = strings.TrimSpace(detail)
	}
	if pathHint == "" || strings.ContainsAny(pathHint, " \t") {
		return false
	}
	exists, err := store.FileExists(pathHint)
	return err == nil && !exists
}

// isReallyImpossibleInput reports whether the input example is missing/null, or an input the node binds is absent.
func isReallyImpossibleInput(detail string, node designmodels.SpecNode, inputExample json.RawMessage) bool {
	trimmed := bytes.TrimSpace(inputExample)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return true
	}
	if strings.Contains(strings.ToLower(detail), "inputs is null") || strings.Contains(strings.ToLower(detail), "inputs: null") {
		return true
	}
	var example map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &example); err != nil {
		return false
	}
	if len(example) == 0 && len(node.In) > 0 {
		return true
	}
	return false
}

// VerifiedProblemCause maps a verified missing_file or impossible_input hint to a diagnosis input.
func VerifiedProblemCause(problem VerifiedNodeProblem, nodeID string) FailureInput {
	text := problem.Kind + ": " + problem.Detail
	if problem.Kind == "impossible_input" {
		return FailureInput{NodeID: nodeID, Text: text, ExampleMissing: true}
	}
	return FailureInput{NodeID: nodeID, Text: "missing file: " + problem.Detail}
}
