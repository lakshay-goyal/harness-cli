package build

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"strings"
	"unicode/utf8"

	"harness_cli/compile-target/definitions"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/services/design"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// Limits and fixed text of a builder answer (S46 §4.3).
const (
	maxNodeBodyBytes            = 65536
	maxNodePromptBytes          = 32768
	maxNodeNotesBytes           = 2000
	maxUnknownReasonBytes       = 300
	unknownNeedsReasonText      = "unknown needs a reason"
	unknownReasonTooLongText    = "unknown reason is longer than 300 bytes"
	builderMarkerPrefix         = "// forge:builder "
	nodeBodyDecodeProblemPrefix = "the answer is not the node_body JSON object: "
	nodeBodyFolderPrefix        = "src/nodes/"
	nodeBodyFileSuffix          = "/body.ts"
	nodePromptFolderPrefix      = "prompts/"
	nodePromptFileSuffix        = ".md"
	writeAllowlistFolderSuffix  = "/**"
)

// NodeKindHasBody says whether the builder writes src/nodes/<id>/body.ts for a node kind.
// These are the five kinds S34 writes a body stub for: llm, agent, transform, check and branch.
func NodeKindHasBody(kind string) bool {
	return definitions.NodeKindHasBody(kind)
}

// NodeKindHasPrompt says whether the builder writes prompts/<id>.md for a node kind (llm only).
func NodeKindHasPrompt(kind string) bool {
	return kind == designmodels.NodeKindLLM
}

// NodeKindHasL1Tests says whether S39 writes tests/nodes/<id>.test.ts for a node kind (S39 R02).
func NodeKindHasL1Tests(kind string) bool {
	for _, kindWithTests := range NodeKindsWithTestFiles() {
		if kind == kindWithTests {
			return true
		}
	}
	return false
}

// NodeBodyPath is "src/nodes/<id>/body.ts". It is not cleaned, so an id that leaves the folder fails the allowlist.
func NodeBodyPath(nodeID string) string {
	return nodeBodyFolderPrefix + nodeID + nodeBodyFileSuffix
}

// NodePromptPath is "prompts/<id>.md".
func NodePromptPath(nodeID string) string {
	return nodePromptFolderPrefix + nodeID + nodePromptFileSuffix
}

// BuilderMarkerLine is the first line of every body the builder wrote, for example
// "// forge:builder node=draft spec=<64 hex>".
func BuilderMarkerLine(nodeID string, specHash string) string {
	return builderMarkerPrefix + "node=" + nodeID + " spec=" + specHash
}

// ParseNodeBodyOutput decodes and checks a builder answer (R11). The error text is the rule that broke.
func ParseNodeBodyOutput(raw json.RawMessage, node designmodels.SpecNode) (buildmodels.NodeBodyOutput, error) {
	output, _, err := parseNodeBodyOutput(raw, node)
	return output, err
}

// parseNodeBodyOutput decodes the answer once and returns it with its decoded plan (zero for unknown).
func parseNodeBodyOutput(raw json.RawMessage, node designmodels.SpecNode) (buildmodels.NodeBodyOutput, designmodels.DesignPlan, error) {
	output, err := decodeNodeBodyAnswer(raw)
	if err != nil {
		return buildmodels.NodeBodyOutput{}, designmodels.DesignPlan{}, errors.New(nodeBodyDecodeProblemPrefix + err.Error())
	}
	if problem := nodeBodyAnswerProblem(output, node); problem != "" {
		return buildmodels.NodeBodyOutput{}, designmodels.DesignPlan{}, errors.New(problem)
	}
	if strings.TrimSpace(output.Unknown) != "" {
		return output, designmodels.DesignPlan{}, nil
	}
	if len(bytes.TrimSpace(output.PlanJSON)) == 0 {
		return buildmodels.NodeBodyOutput{}, designmodels.DesignPlan{}, errors.New("plan is required")
	}
	plan, problems := design.DecodeDesignPlanJSON(output.PlanJSON)
	if len(problems) > 0 {
		return buildmodels.NodeBodyOutput{}, designmodels.DesignPlan{}, errors.New(problems[0])
	}
	return output, plan, nil
}

// ParseNodeBodyOutputWithIntent parses a builder answer and checks its short plan against the signed intent:
// every requirement served, fixed values agree, sources known and no extra step.
func ParseNodeBodyOutputWithIntent(raw json.RawMessage, node designmodels.SpecNode, intent *intakemodels.IntentContract) (buildmodels.NodeBodyOutput, error) {
	output, plan, err := parseNodeBodyOutput(raw, node)
	if err != nil || strings.TrimSpace(output.Unknown) != "" {
		return output, err
	}
	result, planErr := design.CheckCodePlan(plan, intent)
	if planErr != nil {
		var missingIntent *designerrors.ErrPlanMissingIntent
		if errors.As(planErr, &missingIntent) {
			return buildmodels.NodeBodyOutput{}, planErr
		}
		if len(result.FailedPoints) > 0 {
			return buildmodels.NodeBodyOutput{}, errors.New(strings.Join(result.FailedPoints, "; "))
		}
		return buildmodels.NodeBodyOutput{}, planErr
	}
	return output, nil
}

// nodeBodyAnswerFields is the answer as decoded. Pointers tell a missing field (or null) from an empty string.
type nodeBodyAnswerFields struct {
	NodeID   *string                   `json:"node_id"`
	BodyTS   *string                   `json:"body_ts"`
	PromptMD *string                   `json:"prompt_md"`
	Notes    *string                   `json:"notes"`
	Unknown  *string                   `json:"unknown,omitempty"`
	Problems []buildmodels.NodeProblem `json:"problems,omitempty"`
	Plan     json.RawMessage           `json:"plan,omitempty"`
}

// decodeNodeBodyAnswer reads exactly one JSON object with exactly the four string fields.
func decodeNodeBodyAnswer(raw json.RawMessage) (buildmodels.NodeBodyOutput, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var fields nodeBodyAnswerFields
	if err := decoder.Decode(&fields); err != nil {
		return buildmodels.NodeBodyOutput{}, err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return buildmodels.NodeBodyOutput{}, errors.New("there is more data after the object")
	}
	unknown := ""
	if fields.Unknown != nil {
		if strings.TrimSpace(*fields.Unknown) == "" {
			return buildmodels.NodeBodyOutput{}, errors.New(unknownNeedsReasonText)
		}
		unknown = strings.TrimSpace(*fields.Unknown)
	}
	if unknown != "" {
		return buildmodels.NodeBodyOutput{Unknown: unknown}, nil
	}
	if missingField := missingNodeBodyField(fields); missingField != "" {
		return buildmodels.NodeBodyOutput{}, errors.New("missing field " + missingField)
	}
	if problem := nodeProblemsProblem(fields.Problems); problem != "" {
		return buildmodels.NodeBodyOutput{}, errors.New(problem)
	}
	return buildmodels.NodeBodyOutput{NodeID: *fields.NodeID, BodyTS: *fields.BodyTS, PromptMD: *fields.PromptMD, Notes: *fields.Notes, Problems: fields.Problems, PlanJSON: fields.Plan}, nil
}

// nodeProblemsProblem checks the optional builder problem hints: known kind and non-blank detail.
func nodeProblemsProblem(problems []buildmodels.NodeProblem) string {
	if len(problems) > 20 {
		return "problems must have at most 20 entries"
	}
	for index, problem := range problems {
		switch problem.Kind {
		case "missing_file", "unclear_rule", "impossible_input", "other":
		default:
			return "problems[" + fmt.Sprint(index) + "].kind must be missing_file, unclear_rule, impossible_input or other"
		}
		if strings.TrimSpace(problem.Detail) == "" {
			return "problems[" + fmt.Sprint(index) + "].detail must not be blank"
		}
	}
	return ""
}

// missingNodeBodyField returns the first field that is missing or null, or "".
func missingNodeBodyField(fields nodeBodyAnswerFields) string {
	if fields.NodeID == nil {
		return "node_id"
	}
	if fields.BodyTS == nil {
		return "body_ts"
	}
	if fields.PromptMD == nil {
		return "prompt_md"
	}
	if fields.Notes == nil {
		return "notes"
	}
	return ""
}

// nodeBodyAnswerProblem checks the §4.3 rules in table order and returns the first broken one, or "".
func nodeBodyAnswerProblem(output buildmodels.NodeBodyOutput, node designmodels.SpecNode) string {
	if strings.TrimSpace(output.Unknown) != "" {
		if len(output.Unknown) > maxUnknownReasonBytes {
			return unknownReasonTooLongText
		}
		return ""
	}
	if output.NodeID != node.ID {
		return shared.WrongShapeProblem("node_id", fmt.Sprintf("must be %q, got %q", node.ID, output.NodeID))
	}
	if strings.TrimSpace(output.BodyTS) == "" {
		return shared.WrongShapeProblem("body_ts", "is empty")
	}
	if len(output.BodyTS) > maxNodeBodyBytes {
		return shared.WrongShapeProblem("body_ts", fmt.Sprintf("is %d bytes; the limit is %d", len(output.BodyTS), maxNodeBodyBytes))
	}
	if fieldName := firstNodeBodyFieldThatIsNotText(output); fieldName != "" {
		return shared.WrongShapeProblem(fieldName, "is not valid text")
	}
	return nodePromptAndNotesProblem(output, node.Kind)
}

// firstNodeBodyFieldThatIsNotText returns the first field holding invalid UTF-8 or a NUL byte, or "".
func firstNodeBodyFieldThatIsNotText(output buildmodels.NodeBodyOutput) string {
	fieldNames := []string{"body_ts", "prompt_md", "notes"}
	fieldValues := []string{output.BodyTS, output.PromptMD, output.Notes}
	for index, value := range fieldValues {
		if !utf8.ValidString(value) || strings.ContainsRune(value, 0) {
			return fieldNames[index]
		}
	}
	return ""
}

// nodePromptAndNotesProblem checks the prompt rules for the node kind and the notes limit.
func nodePromptAndNotesProblem(output buildmodels.NodeBodyOutput, kind string) string {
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

// MatchesWriteAllowlist reports whether a project-relative path matches one pattern.
// "<dir>/**" matches every path under dir; other patterns use path.Match. A path with an empty, "." or ".." part,
// an absolute path, a backslash or a bad pattern never matches.
func MatchesWriteAllowlist(relativePath string, patterns []string) bool {
	if !isPlainRelativePath(relativePath) {
		return false
	}
	for _, pattern := range patterns {
		if matchesOneWritePattern(relativePath, pattern) {
			return true
		}
	}
	return false
}

// isPlainRelativePath says whether a path is relative, uses "/" and never steps out of or around a folder.
func isPlainRelativePath(relativePath string) bool {
	if relativePath == "" || strings.HasPrefix(relativePath, "/") || strings.Contains(relativePath, `\`) {
		return false
	}
	for _, part := range strings.Split(relativePath, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}

// matchesOneWritePattern matches one allowlist pattern: a "<dir>/**" prefix rule, or path.Match.
func matchesOneWritePattern(relativePath string, pattern string) bool {
	if strings.HasSuffix(pattern, writeAllowlistFolderSuffix) {
		folderPrefix := strings.TrimSuffix(pattern, "**")
		return strings.HasPrefix(relativePath, folderPrefix) && len(relativePath) > len(folderPrefix)
	}
	matched, err := path.Match(pattern, relativePath)
	if err != nil {
		return false
	}
	return matched
}

// NodeBodyWriter writes builder output into the project FileStore, and nothing else.
type NodeBodyWriter struct {
	projectFileStore types.FileStore
	writeAllowlist   []string
	prefix           string // "" for the project root, "exports/agent-sdk" for an Agent SDK export
}

// NewNodeBodyWriter builds a writer that may write only the paths the allowlist matches.
func NewNodeBodyWriter(projectFileStore types.FileStore, writeAllowlist []string) *NodeBodyWriter {
	return &NodeBodyWriter{projectFileStore: projectFileStore, writeAllowlist: writeAllowlist}
}

// NewPrefixedNodeBodyWriter builds a writer whose paths live under prefix (for example exports/agent-sdk).
func NewPrefixedNodeBodyWriter(projectFileStore types.FileStore, writeAllowlist []string, prefix string) *NodeBodyWriter {
	return &NodeBodyWriter{projectFileStore: projectFileStore, writeAllowlist: writeAllowlist, prefix: prefix}
}

// fullPath puts the writer's export prefix in front of one project path.
func (writer *NodeBodyWriter) fullPath(relativePath string) string {
	if writer.prefix == "" {
		return relativePath
	}
	return writer.prefix + "/" + relativePath
}

// PathsFor returns the paths the builder may write for a node (prompt first), checked against the allowlist.
func (writer *NodeBodyWriter) PathsFor(node designmodels.SpecNode) ([]string, error) {
	nodePaths := []string{}
	if NodeKindHasPrompt(node.Kind) {
		nodePaths = append(nodePaths, NodePromptPath(node.ID))
	}
	nodePaths = append(nodePaths, NodeBodyPath(node.ID))
	for _, nodePath := range nodePaths {
		if !MatchesWriteAllowlist(nodePath, writer.writeAllowlist) {
			return nil, builderrors.NewErrBuildWriteNotAllowed(nodePath)
		}
	}
	fullPaths := make([]string, 0, len(nodePaths))
	for _, nodePath := range nodePaths {
		fullPaths = append(fullPaths, writer.fullPath(nodePath))
	}
	return fullPaths, nil
}

// WriteNodeBody writes the prompt (llm only) and then the marked body. Returns the paths written.
// Every path is checked before the first write, so a refused node gets no file at all.
func (writer *NodeBodyWriter) WriteNodeBody(node designmodels.SpecNode, output buildmodels.NodeBodyOutput, specHash string) ([]string, error) {
	if _, err := writer.PathsFor(node); err != nil {
		return nil, err
	}
	writtenPaths := []string{}
	if NodeKindHasPrompt(node.Kind) {
		if err := writer.writeNodeFile(writer.fullPath(NodePromptPath(node.ID)), output.PromptMD); err != nil {
			return writtenPaths, err
		}
		writtenPaths = append(writtenPaths, writer.fullPath(NodePromptPath(node.ID)))
	}
	markedBody := BuilderMarkerLine(node.ID, specHash) + "\n" + output.BodyTS
	if err := writer.writeNodeFile(writer.fullPath(NodeBodyPath(node.ID)), markedBody); err != nil {
		return writtenPaths, err
	}
	writtenPaths = append(writtenPaths, writer.fullPath(NodeBodyPath(node.ID)))
	return writtenPaths, nil
}

// writeNodeFile writes one file atomically through the store, as ErrSavingNodeBody on failure.
func (writer *NodeBodyWriter) writeNodeFile(relativePath string, content string) error {
	if err := writer.projectFileStore.WriteFile(relativePath, []byte(content)); err != nil {
		return builderrors.NewErrSavingNodeBody(relativePath, err)
	}
	return nil
}

// CurrentBody returns the body text and whether it carries the marker for this spec hash.
// Only a first line that is exactly the marker counts. A missing body is "", false, nil.
func (writer *NodeBodyWriter) CurrentBody(nodeID string, specHash string) (string, bool, error) {
	bodyText, err := writer.readNodeFile(writer.fullPath(NodeBodyPath(nodeID)))
	if err != nil {
		return "", false, err
	}
	firstLine, _, _ := strings.Cut(bodyText, "\n")
	return bodyText, firstLine == BuilderMarkerLine(nodeID, specHash), nil
}

// RemoveMarker takes the builder's first line off a body, so the next build writes the step again. The code stays.
func (writer *NodeBodyWriter) RemoveMarker(nodeID string) error {
	bodyPath := writer.fullPath(NodeBodyPath(nodeID))
	bodyText, err := writer.readNodeFile(bodyPath)
	if err != nil {
		return err
	}
	firstLine, code, _ := strings.Cut(bodyText, "\n")
	if !strings.HasPrefix(firstLine, builderMarkerPrefix) {
		return nil
	}
	return writer.writeNodeFile(bodyPath, code)
}

// RemoveBuilderBody deletes a body the builder wrote and reports whether it did. Any other body stays.
func (writer *NodeBodyWriter) RemoveBuilderBody(nodeID string) (bool, error) {
	bodyPath := writer.fullPath(NodeBodyPath(nodeID))
	bodyText, err := writer.readNodeFile(bodyPath)
	if err != nil || !strings.HasPrefix(bodyText, builderMarkerPrefix) {
		return false, err
	}
	if err := writer.projectFileStore.DeleteFile(bodyPath); err != nil {
		return false, builderrors.NewErrSavingNodeBody(bodyPath, err)
	}
	return true, nil
}

// CurrentPrompt returns prompts/<id>.md, or "" when missing.
func (writer *NodeBodyWriter) CurrentPrompt(nodeID string) (string, error) {
	return writer.readNodeFile(writer.fullPath(NodePromptPath(nodeID)))
}

// readNodeFile reads one file; a missing file is "", and any other failure is ErrLoadingNodeBody.
func (writer *NodeBodyWriter) readNodeFile(relativePath string) (string, error) {
	content, err := writer.projectFileStore.ReadFile(relativePath)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", builderrors.NewErrLoadingNodeBody(relativePath, err)
	}
	return string(content), nil
}
