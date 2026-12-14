package verify_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	verify "harness_cli/internal/services/verify"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/apperrors/simulateerrors"
	"harness_cli/internal/apperrors/verifyerrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/repositories/simulaterepositories"
	"harness_cli/internal/repositories/verifyrepositories"
	"harness_cli/internal/services/design"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// Ids, paths and texts of the S79 service tests.
const (
	labelEvalSimulationRunID      = "run-20261130T000000-a1b2c3"
	labelEvalOtherSimulationRunID = "run-20261201T000000-b2c3d4"
	labelEvalFireRunID            = "run-20261204T130000-77ab01"
	labelEvalVisiblePath          = "tests/evals/draft.jsonl" // verify.eval_set of draft in x_posting_valid.yaml
	labelEvalDefaultVisiblePath   = "evals/draft/cases.jsonl"
	labelEvalHeldOutPath          = "judge/draft/held_out.jsonl"
	labelEvalLabelsPath           = "acceptance/labels.jsonl"
	labelEvalRejectReason         = "off-voice: we never post memes"
	labelEvalShownOutput          = `{"text":"lol this meme is us on release day"}`
	labelEvalVisibleRowID         = "r9"  // the digest of draft's case for this row says visible
	labelEvalHeldOutRowID         = "r19" // the digest of draft's case for this row says held out
	labelEvalEvalSetLine          = "      eval_set: tests/evals/draft.jsonl  # 30 golden + 20 adversarial rows\n"
)

// labelEvalExpectedR9Line is the §4.2 example case line for the r9 draft input, labelled by labelEvalLabel("S05", labelEvalFireRunID).
const labelEvalExpectedR9Line = `{"schema_version":1,"id":"acceptance-e6cd6b650580","node_id":"draft","category":"golden","source":"user_example",` +
	`"input":{"row":{"link":"https://example.com/r9","row_id":"r9","status":"queued","text":"Our release-day meme"}},` +
	`"expectation":"User rejected this output: off-voice: we never post memes\nOutput shown: {\"text\":\"lol this meme is us on release day\"}",` +
	`"label":{"simulation_run_id":"run-20261130T000000-a1b2c3","session":1,"sample_id":"S05","output_id":"ledger:9",` +
	`"fire_run_id":"run-20261204T130000-77ab01","producer_node_id":"publish","verdict":"fail","reason":"off-voice: we never post memes",` +
	`"labeled_at":"2026-11-28T09:00:00Z"}}`

// labelEvalTwoLLMSpecYAML is a spec with three llm nodes, each with the default eval set path, behind two posting nodes.
const labelEvalTwoLLMSpecYAML = `version: 1
id: two-llm
intent: .forge/intent.yaml
trigger: { type: manual }
nodes:
  - id: source
    kind: action
    uses: mcp:google-sheets/read_rows
    effects: read
  - id: draft
    kind: llm
    model: tier:fast
    prompt: prompts/draft.md@1
    in: { row: source.out }
  - id: headline
    kind: llm
    model: tier:fast
    prompt: prompts/headline.md@1
    in: { row: source.out }
  - id: quiet
    kind: llm
    model: tier:fast
    prompt: prompts/quiet.md@1
    in: { row: source.out }
  - id: publish_draft
    kind: action
    uses: mcp:x/create_post
    effects: external_write
    in: { text: draft.out.text }
  - id: publish_headline
    kind: action
    uses: mcp:x/create_post
    effects: external_write
    in: { text: headline.out.text }
`

// labelEvalRecordingStore is a memory store that records reads, existence checks and writes, and fails a read or
// a write of one path with testutil.ErrDiskFull when asked.
type labelEvalRecordingStore struct {
	*storage.MemoryFileStore
	failReadPath  string
	failWritePath string
	readPaths     []string
	checkedPaths  []string
	writtenPaths  []string
}

// ReadFile records the path, then fails or reads from memory.
func (store *labelEvalRecordingStore) ReadFile(relativePath string) ([]byte, error) {
	store.readPaths = append(store.readPaths, relativePath)
	if relativePath == store.failReadPath {
		return nil, testutil.ErrDiskFull
	}
	return store.MemoryFileStore.ReadFile(relativePath)
}

// FileExists records the path and asks memory.
func (store *labelEvalRecordingStore) FileExists(relativePath string) (bool, error) {
	store.checkedPaths = append(store.checkedPaths, relativePath)
	return store.MemoryFileStore.FileExists(relativePath)
}

// WriteFile records the path, then fails or writes to memory.
func (store *labelEvalRecordingStore) WriteFile(relativePath string, data []byte) error {
	store.writtenPaths = append(store.writtenPaths, relativePath)
	if relativePath == store.failWritePath {
		return testutil.ErrDiskFull
	}
	return store.MemoryFileStore.WriteFile(relativePath, data)
}

// AppendFile records the path, then fails or appends in memory.
func (store *labelEvalRecordingStore) AppendFile(relativePath string, data []byte) error {
	store.writtenPaths = append(store.writtenPaths, relativePath)
	if relativePath == store.failWritePath {
		return testutil.ErrDiskFull
	}
	return store.MemoryFileStore.AppendFile(relativePath, data)
}

// DeleteFile records the path as a write and deletes in memory.
func (store *labelEvalRecordingStore) DeleteFile(relativePath string) error {
	store.writtenPaths = append(store.writtenPaths, relativePath)
	return store.MemoryFileStore.DeleteFile(relativePath)
}

// labelEvalCountingNodeInputReader counts FindNodeInputs calls and passes them to the real reader.
type labelEvalCountingNodeInputReader struct {
	inner types.SimulationNodeInputReader
	calls []string
}

// FindNodeInputs records "<simulation run>/<fire run>" and reads through the real reader.
func (reader *labelEvalCountingNodeInputReader) FindNodeInputs(simulationRunID string, fireRunID string) ([]verifymodels.NodeInputRecord, error) {
	reader.calls = append(reader.calls, simulationRunID+"/"+fireRunID)
	return reader.inner.FindNodeInputs(simulationRunID, fireRunID)
}

// labelEvalTestRig is a project and Forge store, a counting node input reader and the captured logs.
type labelEvalTestRig struct {
	projectStore    *labelEvalRecordingStore
	forgeStore      *labelEvalRecordingStore
	nodeInputReader *labelEvalCountingNodeInputReader
	logs            *bytes.Buffer
}

// newLabelEvalTestRig builds empty stores, with specText as spec.yaml when it is not empty.
func newLabelEvalTestRig(t *testing.T, specText string) *labelEvalTestRig {
	t.Helper()

	projectStore := &labelEvalRecordingStore{MemoryFileStore: storage.NewMemoryFileStore()}
	forgeStore := &labelEvalRecordingStore{MemoryFileStore: storage.NewMemoryFileStore()}
	rig := &labelEvalTestRig{
		projectStore:    projectStore,
		forgeStore:      forgeStore,
		nodeInputReader: &labelEvalCountingNodeInputReader{inner: simulaterepositories.NewSimulationNodeInputReader(forgeStore)},
		logs:            &bytes.Buffer{},
	}
	if specText != "" {
		labelEvalWrite(t, forgeStore.MemoryFileStore, designmodels.DefaultSpecPath, specText)
	}
	return rig
}

// newLabelEvalXPostingRig builds the x-posting project with a visible draft eval set holding golden-01.
func newLabelEvalXPostingRig(t *testing.T) *labelEvalTestRig {
	t.Helper()

	rig := newLabelEvalTestRig(t, labelEvalXPostingSpec(t))
	rig.writeVisibleCases(t, labelEvalVisiblePath, labelEvalGoldenCase("golden-01", `{"row":{"row_id":"r7","text":"Launch day"}}`))
	return rig
}

// service builds the real LabelEvalCaseService on the rig's stores, with a real S05 spec service.
func (rig *labelEvalTestRig) service() types.LabelEvalCaseService {
	logger := slog.New(slog.NewTextHandler(rig.logs, nil))
	specService := design.NewSpecService(designrepositories.NewSpecRepository(rig.forgeStore), logger)
	acceptanceRepository := verifyrepositories.NewAcceptanceRepository(rig.forgeStore)
	evalRepository := verifyrepositories.NewEvalRepository(rig.projectStore, rig.forgeStore)
	return verify.NewLabelEvalCaseService(specService, acceptanceRepository, rig.nodeInputReader, evalRepository, shared.NewSecretScanner(), logger)
}

// writeLabels appends labels to acceptance/labels.jsonl with S49's repository, without recording the write.
func (rig *labelEvalTestRig) writeLabels(t *testing.T, labels ...verifymodels.AcceptanceLabel) {
	t.Helper()

	if err := verifyrepositories.NewAcceptanceRepository(rig.forgeStore.MemoryFileStore).AppendAcceptanceLabels(labels); err != nil {
		t.Fatalf("could not write the labels: %v", err)
	}
}

// writeNodeInputs writes judge/sim-inputs/<simulation run>/<fire run>/inputs.jsonl with the given lines.
func (rig *labelEvalTestRig) writeNodeInputs(t *testing.T, simulationRunID string, fireRunID string, lines ...string) {
	t.Helper()

	labelEvalWrite(t, rig.forgeStore.MemoryFileStore, labelEvalNodeInputsPath(simulationRunID, fireRunID), strings.Join(lines, "\n")+"\n")
}

// writeDraftInput records, for one fire, the draft input of a row and the publish input after it.
func (rig *labelEvalTestRig) writeDraftInput(t *testing.T, simulationRunID string, fireRunID string, rowID string) {
	t.Helper()

	rig.writeNodeInputs(t, simulationRunID, fireRunID,
		labelEvalRecordedLine(fireRunID, "draft", labelEvalDraftInputJSON(rowID)),
		labelEvalRecordedLine(fireRunID, "publish", labelEvalShownOutput))
}

// writeVisibleCases saves a visible eval set in the project store without recording the write.
func (rig *labelEvalTestRig) writeVisibleCases(t *testing.T, path string, cases ...verifymodels.EvalCase) {
	t.Helper()

	evalRepository := verifyrepositories.NewEvalRepository(rig.projectStore.MemoryFileStore, rig.forgeStore.MemoryFileStore)
	if err := evalRepository.SaveEvalCases(path, cases); err != nil {
		t.Fatalf("could not write %s: %v", path, err)
	}
}

// writeHeldOutCases saves draft's held-out cases in the Forge store without recording the write.
func (rig *labelEvalTestRig) writeHeldOutCases(t *testing.T, cases ...verifymodels.EvalCase) {
	t.Helper()

	evalRepository := verifyrepositories.NewEvalRepository(rig.projectStore.MemoryFileStore, rig.forgeStore.MemoryFileStore)
	if err := evalRepository.SaveHeldOutCases("draft", cases); err != nil {
		t.Fatalf("could not write the held-out cases: %v", err)
	}
}

// visibleCases reads a visible eval set back.
func (rig *labelEvalTestRig) visibleCases(t *testing.T, path string) []verifymodels.EvalCase {
	t.Helper()

	cases, err := verifyrepositories.NewEvalRepository(rig.projectStore.MemoryFileStore, rig.forgeStore.MemoryFileStore).FindEvalCases(path)
	if err != nil {
		t.Fatalf("could not read %s: %v", path, err)
	}
	return cases
}

// heldOutCases reads draft's held-out cases back.
func (rig *labelEvalTestRig) heldOutCases(t *testing.T) []verifymodels.EvalCase {
	t.Helper()

	cases, err := verifyrepositories.NewEvalRepository(rig.projectStore.MemoryFileStore, rig.forgeStore.MemoryFileStore).FindHeldOutCases("draft")
	if err != nil {
		t.Fatalf("could not read the held-out cases: %v", err)
	}
	return cases
}

// writtenPaths lists every path the service wrote, project store first.
func (rig *labelEvalTestRig) writtenPaths() []string {
	return append(append([]string{}, rig.projectStore.writtenPaths...), rig.forgeStore.writtenPaths...)
}

// forgetWrites clears the recorded writes, so a test can check what a second run writes.
func (rig *labelEvalTestRig) forgetWrites() {
	rig.projectStore.writtenPaths = nil
	rig.forgeStore.writtenPaths = nil
}

// labelEvalRequireNoWrites fails when the service wrote any file.
func labelEvalRequireNoWrites(t *testing.T, rig *labelEvalTestRig) {
	t.Helper()

	if written := rig.writtenPaths(); len(written) != 0 {
		t.Errorf("expected no write, got %v", written)
	}
}

// labelEvalWrite puts a text file into a memory store.
func labelEvalWrite(t *testing.T, store types.FileStore, path string, text string) {
	t.Helper()

	if err := store.WriteFile(path, []byte(text)); err != nil {
		t.Fatalf("could not write %s: %v", path, err)
	}
}

// labelEvalReadText returns a file of a memory store, or "" when it is missing.
func labelEvalReadText(store *labelEvalRecordingStore, path string) string {
	data, err := store.MemoryFileStore.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(data)
}

// labelEvalXPostingSpec is x_posting_valid.yaml (draft's eval set is tests/evals/draft.jsonl).
func labelEvalXPostingSpec(t *testing.T) string {
	t.Helper()

	return string(testutil.SpecTestdata(t, "x_posting_valid.yaml"))
}

// labelEvalSpecWithEvalSet is x_posting_valid.yaml with draft's verify.eval_set replaced (or removed when blank).
func labelEvalSpecWithEvalSet(t *testing.T, evalSetPath string) string {
	t.Helper()

	specText := labelEvalXPostingSpec(t)
	if !strings.Contains(specText, labelEvalEvalSetLine) {
		t.Fatalf("x_posting_valid.yaml no longer has the eval_set line this test changes")
	}
	newLine := ""
	if evalSetPath != "" {
		newLine = "      eval_set: " + evalSetPath + "\n"
	}
	return strings.Replace(specText, labelEvalEvalSetLine, newLine, 1)
}

// labelEvalNodeInputsPath is judge/sim-inputs/<simulation run>/<fire run>/inputs.jsonl.
func labelEvalNodeInputsPath(simulationRunID string, fireRunID string) string {
	return "judge/sim-inputs/" + simulationRunID + "/" + fireRunID + "/inputs.jsonl"
}

// labelEvalFireRunIDFor returns a distinct valid fire run id for a small number (1 to 59).
func labelEvalFireRunIDFor(number int) string {
	return fmt.Sprintf("run-20261204T1300%02d-77ab%02d", number, number)
}

// labelEvalDraftInputJSON is draft's recorded input for a row, keys in the order the runtime wrote them.
func labelEvalDraftInputJSON(rowID string) string {
	return `{"row":{"row_id":"` + rowID + `","text":"Our release-day meme","link":"https://example.com/` + rowID + `","status":"queued"}}`
}

// labelEvalCanonicalDraftInput is the same input as canonical JSON (keys sorted).
func labelEvalCanonicalDraftInput(rowID string) string {
	return `{"row":{"link":"https://example.com/` + rowID + `","row_id":"` + rowID + `","status":"queued","text":"Our release-day meme"}}`
}

// labelEvalExpectedIdentity computes R18 independently: the case id and whether the case is held out.
func labelEvalExpectedIdentity(nodeID string, canonicalInput string) (string, bool) {
	digest := sha256.Sum256([]byte(nodeID + "\n" + canonicalInput))
	return "acceptance-" + hex.EncodeToString(digest[:])[:12], digest[0]%4 == 0
}

// labelEvalInputsHash is a stand-in inputs_hash: the SHA-256 of the inputs text.
func labelEvalInputsHash(inputsJSON string) string {
	digest := sha256.Sum256([]byte(inputsJSON))
	return hex.EncodeToString(digest[:])
}

// labelEvalRecordedLine is one recorded inputs.jsonl line (no newline).
func labelEvalRecordedLine(fireRunID string, nodeID string, inputsJSON string) string {
	return `{"schema_version":1,"run_id":"` + fireRunID + `","node_id":"` + nodeID + `","started_at":"2026-12-04T13:00:00.000Z",` +
		`"inputs_hash":"` + labelEvalInputsHash(inputsJSON) + `","inputs_status":"recorded","inputs":` + inputsJSON + `}`
}

// labelEvalSecret is a fake Anthropic-style key the S13 scanner catches; it is built at run time.
func labelEvalSecret() string {
	return "sk-ant-api03-" + strings.Repeat("a1B2", 10)
}

// labelEvalLabel is the §4.2 example label: the user rejected publish's post of fire fireRunID.
func labelEvalLabel(sampleID string, fireRunID string) verifymodels.AcceptanceLabel {
	return verifymodels.AcceptanceLabel{
		SchemaVersion:   verifymodels.CurrentAcceptanceLabelSchemaVersion,
		SimulationRunID: labelEvalSimulationRunID,
		Session:         1,
		Workflow:        "x-scheduled-posts",
		WorkflowVersion: "v1",
		SampleID:        sampleID,
		OutputID:        "ledger:9",
		Kind:            verifymodels.AcceptanceSampleKindRepresentative,
		FireRunID:       fireRunID,
		NodeID:          "publish",
		Connector:       "x",
		Operation:       "create_post",
		At:              time.Date(2026, 12, 4, 13, 0, 2, 0, time.UTC),
		Output:          labelEvalShownOutput,
		Shown:           "On Fri 04 Dec 13:00 it would post on x",
		Verdict:         verifymodels.AcceptanceVerdictFail,
		Accepted:        false,
		Reason:          labelEvalRejectReason,
		LabeledAt:       testutil.FixedTime,
		LabeledBy:       verifymodels.AcceptanceLabeledByUser,
	}
}

// labelEvalGoldenCase is an S40 golden case of draft with the given input.
func labelEvalGoldenCase(caseID string, inputJSON string) verifymodels.EvalCase {
	return verifymodels.EvalCase{
		SchemaVersion: verifymodels.CurrentEvalCaseSchemaVersion,
		ID:            caseID,
		NodeID:        "draft",
		Category:      verifymodels.EvalCategoryGolden,
		Source:        verifymodels.EvalSourceIntent,
		Input:         []byte(inputJSON),
		Expectation:   "A short post.",
	}
}

// labelEvalSkip builds the skip a test expects.
func labelEvalSkip(simulationRunID string, sampleID string, reason string) verifymodels.LabelEvalCaseSkip {
	return verifymodels.LabelEvalCaseSkip{SimulationRunID: simulationRunID, SampleID: sampleID, Reason: reason}
}

// labelEvalRequireSkips fails unless the result's skips are exactly the expected ones, in order.
func labelEvalRequireSkips(t *testing.T, result verifymodels.LabelEvalCaseResult, expected ...verifymodels.LabelEvalCaseSkip) {
	t.Helper()

	if fmt.Sprint(result.Skipped) != fmt.Sprint(expected) {
		t.Errorf("expected skips %v, got %v", expected, result.Skipped)
	}
}

// labelEvalCaseByID returns the case with the id, failing the test when there is none.
func labelEvalCaseByID(t *testing.T, cases []verifymodels.EvalCase, caseID string) verifymodels.EvalCase {
	t.Helper()

	for _, evalCase := range cases {
		if evalCase.ID == caseID {
			return evalCase
		}
	}
	t.Fatalf("no case %s among %d cases", caseID, len(cases))
	return verifymodels.EvalCase{}
}

// labelEvalCaseIDs lists the case ids in order.
func labelEvalCaseIDs(cases []verifymodels.EvalCase) string {
	identifiers := []string{}
	for _, evalCase := range cases {
		identifiers = append(identifiers, evalCase.ID)
	}
	return strings.Join(identifiers, ",")
}

// labelEvalRequireAs fails unless err holds an error of target's type.
func labelEvalRequireAs(t *testing.T, err error, target any) {
	t.Helper()

	if !errors.As(err, target) {
		t.Fatalf("expected %T, got %v", target, err)
	}
}

// T14 (R08; E01): without labels the service returns an empty result, never reads the spec and writes nothing.
func TestExtendEvalSetsWithoutLabelsDoesNothing(t *testing.T) {
	testCases := []struct {
		name       string
		labelsText string
	}{
		{name: "no labels file"},
		{name: "an empty labels file", labelsText: "empty"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			rig := newLabelEvalTestRig(t, "")
			if testCase.labelsText != "" {
				labelEvalWrite(t, rig.forgeStore.MemoryFileStore, labelEvalLabelsPath, "")
			}

			result, err := rig.service().ExtendEvalSets(context.Background())

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if result.LabelsRead != 0 || result.LabelsUsed != 0 || result.Added != 0 || len(result.Skipped) != 0 || len(result.Nodes) != 0 {
				t.Errorf("expected an empty result, got %+v", result)
			}
			for _, path := range append(append([]string{}, rig.forgeStore.readPaths...), rig.forgeStore.checkedPaths...) {
				if path == designmodels.DefaultSpecPath {
					t.Errorf("expected spec.yaml never to be read, got %v", path)
				}
			}
			labelEvalRequireNoWrites(t, rig)
		})
	}
}

// T15 (R09; E02): a corrupt labels line is ErrAcceptanceLabelsCorrupt; any other read error is
// ErrLoadingLabelEvalInputs. Both exit 1 and write nothing.
func TestExtendEvalSetsWithCorruptLabelsReturnsLabelsCorrupt(t *testing.T) {
	t.Run("line 3 is not JSON", func(t *testing.T) {
		rig := newLabelEvalXPostingRig(t)
		rig.writeLabels(t, labelEvalLabel("S01", labelEvalFireRunID), labelEvalLabel("S02", labelEvalFireRunID))
		if err := rig.forgeStore.MemoryFileStore.AppendFile(labelEvalLabelsPath, []byte("{bad\n")); err != nil {
			t.Fatalf("could not append the bad line: %v", err)
		}

		_, err := rig.service().ExtendEvalSets(context.Background())

		var corruptError *verifyerrors.ErrAcceptanceLabelsCorrupt
		labelEvalRequireAs(t, err, &corruptError)
		if corruptError.Path != labelEvalLabelsPath || corruptError.Line != 3 {
			t.Errorf("expected %s line 3, got %s line %d", labelEvalLabelsPath, corruptError.Path, corruptError.Line)
		}
		requireExitCode(t, err, sharederrors.ExitCodeInternalError)
		labelEvalRequireNoWrites(t, rig)
	})

	t.Run("the labels file cannot be read", func(t *testing.T) {
		rig := newLabelEvalXPostingRig(t)
		rig.writeLabels(t, labelEvalLabel("S01", labelEvalFireRunID))
		rig.forgeStore.failReadPath = labelEvalLabelsPath

		_, err := rig.service().ExtendEvalSets(context.Background())

		var loadingError *verifyerrors.ErrLoadingLabelEvalInputs
		labelEvalRequireAs(t, err, &loadingError)
		if loadingError.What != "acceptance labels" || !errors.Is(err, testutil.ErrDiskFull) {
			t.Errorf("expected What \"acceptance labels\" with the disk error kept, got %q and %v", loadingError.What, err)
		}
		requireExitCode(t, err, sharederrors.ExitCodeInternalError)
		labelEvalRequireNoWrites(t, rig)
	})
}

// T16 (R10; E34): only each run's newest session is used; LabelsRead counts all labels, LabelsUsed the kept ones.
func TestExtendEvalSetsUsesOnlyTheNewestSessionOfEachRun(t *testing.T) {
	rig := newLabelEvalXPostingRig(t)
	sessionOneFirst := labelEvalLabel("S01", labelEvalFireRunIDFor(1))
	sessionOneSecond := labelEvalLabel("S02", labelEvalFireRunIDFor(2))
	otherRunLabel := labelEvalLabel("S01", labelEvalFireRunIDFor(4))
	otherRunLabel.SimulationRunID = labelEvalOtherSimulationRunID
	sessionTwoLabel := labelEvalLabel("S01", labelEvalFireRunIDFor(3))
	sessionTwoLabel.Session = 2
	rig.writeLabels(t, sessionOneFirst, sessionOneSecond, otherRunLabel, sessionTwoLabel)
	rig.writeDraftInput(t, labelEvalSimulationRunID, labelEvalFireRunIDFor(1), "r9")
	rig.writeDraftInput(t, labelEvalSimulationRunID, labelEvalFireRunIDFor(2), "r10")
	rig.writeDraftInput(t, labelEvalSimulationRunID, labelEvalFireRunIDFor(3), "r11")
	rig.writeDraftInput(t, labelEvalOtherSimulationRunID, labelEvalFireRunIDFor(4), "r12")

	result, err := rig.service().ExtendEvalSets(context.Background())

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if result.LabelsRead != 4 || result.LabelsUsed != 2 || result.Added != 2 {
		t.Errorf("expected 4 read, 2 used, 2 added, got %+v", result)
	}
	visibleIDs := labelEvalCaseIDs(rig.visibleCases(t, labelEvalVisiblePath))
	for rowID, expectedPresent := range map[string]bool{"r9": false, "r10": false, "r11": true, "r12": true} {
		caseID, _ := labelEvalExpectedIdentity("draft", labelEvalCanonicalDraftInput(rowID))
		if strings.Contains(visibleIDs, caseID) != expectedPresent {
			t.Errorf("row %s: expected case present=%v, visible ids are %s", rowID, expectedPresent, visibleIDs)
		}
	}
}

// T17 (R11; E03): labels but no spec.yaml gives ErrSpecNotFound (exit 3) unchanged, and nothing is written.
func TestExtendEvalSetsReturnsSpecErrorsUnchanged(t *testing.T) {
	rig := newLabelEvalTestRig(t, "")
	rig.writeLabels(t, labelEvalLabel("S05", labelEvalFireRunID))

	_, err := rig.service().ExtendEvalSets(context.Background())

	var notFoundError *designerrors.ErrSpecNotFound
	labelEvalRequireAs(t, err, &notFoundError)
	requireExitCode(t, err, sharederrors.ExitCodeNotFound)
	labelEvalRequireNoWrites(t, rig)
}

// T40 (R11; finder E03): a malformed spec and an unreadable spec come back as S05's errors, and nothing is written.
func TestExtendEvalSetsReturnsMalformedAndUnreadableSpecErrorsUnchanged(t *testing.T) {
	t.Run("malformed spec", func(t *testing.T) {
		rig := newLabelEvalTestRig(t, string(testutil.SpecTestdata(t, "broken_unknown_field.yaml")))
		rig.writeLabels(t, labelEvalLabel("S05", labelEvalFireRunID))

		_, err := rig.service().ExtendEvalSets(context.Background())

		var malformedError *designerrors.ErrSpecMalformed
		labelEvalRequireAs(t, err, &malformedError)
		labelEvalRequireNoWrites(t, rig)
	})

	t.Run("unreadable spec", func(t *testing.T) {
		rig := newLabelEvalXPostingRig(t)
		rig.writeLabels(t, labelEvalLabel("S05", labelEvalFireRunID))
		rig.forgeStore.failReadPath = designmodels.DefaultSpecPath

		_, err := rig.service().ExtendEvalSets(context.Background())

		var loadingError *designerrors.ErrLoadingSpec
		labelEvalRequireAs(t, err, &loadingError)
		requireExitCode(t, err, sharederrors.ExitCodeInternalError)
		labelEvalRequireNoWrites(t, rig)
	})
}

// T18 (R12, R13; E04, E05, E33): unusable labels are skipped with their reason and no input file is read for them.
func TestExtendEvalSetsSkipsUnusableLabels(t *testing.T) {
	testCases := []struct {
		name           string
		change         func(label *verifymodels.AcceptanceLabel)
		expectedReason string
	}{
		{name: "a failed fire (E04)", change: func(label *verifymodels.AcceptanceLabel) { label.OutputID = "failure:" + labelEvalFireRunID }, expectedReason: verifymodels.LabelSkipNoOutput},
		{name: "a blank node", change: func(label *verifymodels.AcceptanceLabel) { label.NodeID = "" }, expectedReason: verifymodels.LabelSkipNoOutput},
		{name: "a blank fire run id", change: func(label *verifymodels.AcceptanceLabel) { label.FireRunID = "" }, expectedReason: verifymodels.LabelSkipNoOutput},
		{name: "verdict maybe (E33)", change: func(label *verifymodels.AcceptanceLabel) { label.Verdict = "maybe" }, expectedReason: verifymodels.LabelSkipInvalidLabel},
		{name: "kind other (E33)", change: func(label *verifymodels.AcceptanceLabel) { label.Kind = "other" }, expectedReason: verifymodels.LabelSkipInvalidLabel},
		{name: "a traversal fire run id (E05)", change: func(label *verifymodels.AcceptanceLabel) { label.FireRunID = "../../etc" }, expectedReason: verifymodels.LabelSkipInvalidRunID},
		{name: "a bad simulation run id", change: func(label *verifymodels.AcceptanceLabel) { label.SimulationRunID = "sim-1" }, expectedReason: verifymodels.LabelSkipInvalidRunID},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			rig := newLabelEvalXPostingRig(t)
			label := labelEvalLabel("S05", labelEvalFireRunID)
			testCase.change(&label)
			rig.writeLabels(t, label)
			rig.writeDraftInput(t, labelEvalSimulationRunID, labelEvalFireRunID, labelEvalVisibleRowID)

			result, err := rig.service().ExtendEvalSets(context.Background())

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			labelEvalRequireSkips(t, result, labelEvalSkip(label.SimulationRunID, "S05", testCase.expectedReason))
			if result.Added != 0 || len(rig.nodeInputReader.calls) != 0 {
				t.Errorf("expected nothing added and no input read, got %d added and reads %v", result.Added, rig.nodeInputReader.calls)
			}
			labelEvalRequireNoWrites(t, rig)
		})
	}
}

// T19 (R14; E06, E09): a producer gone from the spec, or one with no llm node upstream, is skipped before any read.
func TestExtendEvalSetsSkipsLabelsWhoseNodeIsGoneOrHasNoLLMNode(t *testing.T) {
	testCases := []struct {
		name           string
		producerID     string
		expectedReason string
	}{
		{name: "producer no longer in the spec (E06)", producerID: "post_v1", expectedReason: verifymodels.LabelSkipNodeNotInSpec},
		{name: "no llm node upstream (E09)", producerID: "next_post", expectedReason: verifymodels.LabelSkipNoLLMNode},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			rig := newLabelEvalXPostingRig(t)
			label := labelEvalLabel("S05", labelEvalFireRunID)
			label.NodeID = testCase.producerID
			rig.writeLabels(t, label)
			rig.writeDraftInput(t, labelEvalSimulationRunID, labelEvalFireRunID, labelEvalVisibleRowID)

			result, err := rig.service().ExtendEvalSets(context.Background())

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			labelEvalRequireSkips(t, result, labelEvalSkip(labelEvalSimulationRunID, "S05", testCase.expectedReason))
			if len(rig.nodeInputReader.calls) != 0 {
				t.Errorf("expected no input read, got %v", rig.nodeInputReader.calls)
			}
			labelEvalRequireNoWrites(t, rig)
		})
	}
}

// T20 (R15; E13): an unreadable inputs line comes back unchanged; a storage error is ErrLoadingLabelEvalInputs
// {What: "node inputs"}. Both exit 1 and write nothing.
func TestExtendEvalSetsReturnsNodeInputReadErrors(t *testing.T) {
	t.Run("line 2 has schema_version 2", func(t *testing.T) {
		rig := newLabelEvalXPostingRig(t)
		rig.writeLabels(t, labelEvalLabel("S05", labelEvalFireRunID))
		goodLine := labelEvalRecordedLine(labelEvalFireRunID, "draft", labelEvalDraftInputJSON("r9"))
		rig.writeNodeInputs(t, labelEvalSimulationRunID, labelEvalFireRunID, goodLine, strings.Replace(goodLine, `"schema_version":1`, `"schema_version":2`, 1))

		_, err := rig.service().ExtendEvalSets(context.Background())

		var unreadableError *simulateerrors.ErrSimulationOutputUnreadable
		labelEvalRequireAs(t, err, &unreadableError)
		if unreadableError.File != labelEvalNodeInputsPath(labelEvalSimulationRunID, labelEvalFireRunID) || unreadableError.Line != 2 {
			t.Errorf("expected the inputs file line 2, got %s line %d", unreadableError.File, unreadableError.Line)
		}
		requireExitCode(t, err, sharederrors.ExitCodeInternalError)
		labelEvalRequireNoWrites(t, rig)
	})

	t.Run("the inputs file cannot be read", func(t *testing.T) {
		rig := newLabelEvalXPostingRig(t)
		rig.writeLabels(t, labelEvalLabel("S05", labelEvalFireRunID))
		rig.writeDraftInput(t, labelEvalSimulationRunID, labelEvalFireRunID, labelEvalVisibleRowID)
		rig.forgeStore.failReadPath = labelEvalNodeInputsPath(labelEvalSimulationRunID, labelEvalFireRunID)

		_, err := rig.service().ExtendEvalSets(context.Background())

		var loadingError *verifyerrors.ErrLoadingLabelEvalInputs
		labelEvalRequireAs(t, err, &loadingError)
		if loadingError.What != "node inputs" || !errors.Is(err, testutil.ErrDiskFull) {
			t.Errorf("expected What \"node inputs\" with the disk error kept, got %q and %v", loadingError.What, err)
		}
		requireExitCode(t, err, sharederrors.ExitCodeInternalError)
		labelEvalRequireNoWrites(t, rig)
	})
}

// T21 (R16; E10): a simulation made before S79 has no inputs file, so the label is skipped with no_recorded_input.
func TestExtendEvalSetsSkipsLabelsWithoutARecordedInput(t *testing.T) {
	rig := newLabelEvalXPostingRig(t)
	rig.writeLabels(t, labelEvalLabel("S05", labelEvalFireRunID))

	result, err := rig.service().ExtendEvalSets(context.Background())

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	labelEvalRequireSkips(t, result, labelEvalSkip(labelEvalSimulationRunID, "S05", verifymodels.LabelSkipNoRecordedInput))
	if len(rig.nodeInputReader.calls) != 1 {
		t.Errorf("expected one inputs read, got %v", rig.nodeInputReader.calls)
	}
	labelEvalRequireNoWrites(t, rig)
}

// T22 (R17, R18, R19, R24): the §4.2 example. The rejected publish output becomes one visible case of draft,
// appended after the existing cases of evals/draft/cases.jsonl, byte for byte.
func TestExtendEvalSetsAddsARejectedOutputAsAVisibleCaseOfTheDraftNode(t *testing.T) {
	rig := newLabelEvalTestRig(t, labelEvalSpecWithEvalSet(t, ""))
	rig.writeVisibleCases(t, labelEvalDefaultVisiblePath, labelEvalGoldenCase("golden-01", `{"row":{"row_id":"r7","text":"Launch day"}}`))
	visibleBefore := labelEvalReadText(rig.projectStore, labelEvalDefaultVisiblePath)
	rig.writeLabels(t, labelEvalLabel("S05", labelEvalFireRunID))
	rig.writeNodeInputs(t, labelEvalSimulationRunID, labelEvalFireRunID,
		labelEvalRecordedLine(labelEvalFireRunID, "draft", labelEvalDraftInputJSON("r9")),
		labelEvalRecordedLine(labelEvalFireRunID, "publish", `{"text":"lol this meme is us on release day","link":"https://example.com/r9"}`),
		`{"schema_version":1,"run_id":"`+labelEvalFireRunID+`","node_id":"enrich","started_at":"2026-12-04T13:00:01.000Z","inputs_hash":"`+
			strings.Repeat("9e", 32)+`","inputs_status":"truncated","inputs_bytes":70211}`)

	result, err := rig.service().ExtendEvalSets(context.Background())

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if visibleAfter := labelEvalReadText(rig.projectStore, labelEvalDefaultVisiblePath); visibleAfter != visibleBefore+labelEvalExpectedR9Line+"\n" {
		t.Errorf("unexpected visible file:\n%s\nwant:\n%s", visibleAfter, visibleBefore+labelEvalExpectedR9Line+"\n")
	}
	if labelEvalReadText(rig.forgeStore, labelEvalHeldOutPath) != "" {
		t.Error("expected no held-out file")
	}
	if result.LabelsRead != 1 || result.LabelsUsed != 1 || result.Added != 1 || result.AddedHeldOut != 0 || len(result.Skipped) != 0 {
		t.Errorf("unexpected counts %+v", result)
	}
	expectedNodes := []verifymodels.LabelEvalCaseNodeChange{{NodeID: "draft", VisiblePath: labelEvalDefaultVisiblePath, VisibleAdded: 1}}
	if fmt.Sprint(result.Nodes) != fmt.Sprint(expectedNodes) {
		t.Errorf("expected node changes %v, got %v", expectedNodes, result.Nodes)
	}
}

// T23 (R24; E22): a new case whose digest says held out lands only in judge/draft/held_out.jsonl.
func TestExtendEvalSetsKeepsHeldOutCasesOutOfTheVisibleFile(t *testing.T) {
	rig := newLabelEvalXPostingRig(t)
	rig.writeHeldOutCases(t, labelEvalGoldenCase("golden-04", `{"row":{"row_id":"r4","text":"Held out"}}`))
	visibleBefore := labelEvalReadText(rig.projectStore, labelEvalVisiblePath)
	rig.writeLabels(t, labelEvalLabel("S05", labelEvalFireRunID))
	rig.writeDraftInput(t, labelEvalSimulationRunID, labelEvalFireRunID, labelEvalHeldOutRowID)
	caseID, heldOut := labelEvalExpectedIdentity("draft", labelEvalCanonicalDraftInput(labelEvalHeldOutRowID))
	if !heldOut {
		t.Fatalf("test fixture: row %s must be held out", labelEvalHeldOutRowID)
	}

	result, err := rig.service().ExtendEvalSets(context.Background())

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	heldOutCases := rig.heldOutCases(t)
	if labelEvalCaseIDs(heldOutCases) != "golden-04,"+caseID || !heldOutCases[1].HeldOut {
		t.Errorf("expected the new held-out case after golden-04, got %s", labelEvalCaseIDs(heldOutCases))
	}
	if labelEvalReadText(rig.projectStore, labelEvalVisiblePath) != visibleBefore || len(rig.projectStore.writtenPaths) != 0 {
		t.Errorf("expected the visible file untouched, got writes %v", rig.projectStore.writtenPaths)
	}
	if strings.Contains(labelEvalReadText(rig.projectStore, labelEvalVisiblePath), caseID) {
		t.Error("a held-out case reached the visible file")
	}
	if result.Added != 1 || result.AddedHeldOut != 1 {
		t.Errorf("expected 1 added (1 held out), got %+v", result)
	}
	expectedNodes := []verifymodels.LabelEvalCaseNodeChange{{NodeID: "draft", VisiblePath: labelEvalVisiblePath, HeldOutAdded: 1}}
	if fmt.Sprint(result.Nodes) != fmt.Sprint(expectedNodes) {
		t.Errorf("expected node changes %v, got %v", expectedNodes, result.Nodes)
	}
}

// T24 (R23; E18, finder E34): a second run with the same labels writes nothing, files stay byte-identical and
// every case counts as unchanged, also for a label whose labeled_at has a +05:30 offset.
func TestExtendEvalSetsTwiceWritesNothingTheSecondTime(t *testing.T) {
	rig := newLabelEvalXPostingRig(t)
	visibleLabel := labelEvalLabel("S01", labelEvalFireRunIDFor(1))
	heldOutLabel := labelEvalLabel("S02", labelEvalFireRunIDFor(2))
	heldOutLabel.LabeledAt = time.Date(2026, 11, 28, 14, 30, 0, 0, time.FixedZone("IST", 5*3600+30*60))
	rig.writeLabels(t, visibleLabel, heldOutLabel)
	rig.writeDraftInput(t, labelEvalSimulationRunID, labelEvalFireRunIDFor(1), labelEvalVisibleRowID)
	rig.writeDraftInput(t, labelEvalSimulationRunID, labelEvalFireRunIDFor(2), labelEvalHeldOutRowID)
	if _, err := rig.service().ExtendEvalSets(context.Background()); err != nil {
		t.Fatalf("first run failed: %v", err)
	}
	visibleAfterFirst := labelEvalReadText(rig.projectStore, labelEvalVisiblePath)
	heldOutAfterFirst := labelEvalReadText(rig.forgeStore, labelEvalHeldOutPath)
	rig.forgetWrites()

	result, err := rig.service().ExtendEvalSets(context.Background())

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	labelEvalRequireNoWrites(t, rig)
	if labelEvalReadText(rig.projectStore, labelEvalVisiblePath) != visibleAfterFirst || labelEvalReadText(rig.forgeStore, labelEvalHeldOutPath) != heldOutAfterFirst {
		t.Error("expected both eval files byte-identical after the second run")
	}
	if result.Added != 0 || result.Updated != 0 || result.Unchanged != 2 || len(result.Nodes) != 0 {
		t.Errorf("expected 0 added, 0 updated, 2 unchanged and no node changes, got %+v", result)
	}
}

// T25 (R23; E19, E23): a newer session that changes the verdict updates the case in place, in the file where it
// already is; a case stored in held_out.jsonl stays held out.
func TestExtendEvalSetsUpdatesACaseInPlaceWhenANewerSessionChangesTheVerdict(t *testing.T) {
	caseID, _ := labelEvalExpectedIdentity("draft", labelEvalCanonicalDraftInput(labelEvalVisibleRowID))

	t.Run("a visible case is updated at the same position (E19)", func(t *testing.T) {
		rig := newLabelEvalXPostingRig(t)
		rig.writeLabels(t, labelEvalLabel("S05", labelEvalFireRunID))
		rig.writeDraftInput(t, labelEvalSimulationRunID, labelEvalFireRunID, labelEvalVisibleRowID)
		if _, err := rig.service().ExtendEvalSets(context.Background()); err != nil {
			t.Fatalf("first run failed: %v", err)
		}
		rig.writeVisibleCases(t, labelEvalVisiblePath, append(rig.visibleCases(t, labelEvalVisiblePath),
			labelEvalGoldenCase("golden-02", `{"row":{"row_id":"r2","text":"Later"}}`))...)
		passLabel := labelEvalLabel("S05", labelEvalFireRunID)
		passLabel.Session = 2
		passLabel.Verdict = verifymodels.AcceptanceVerdictPass
		passLabel.Accepted = true
		passLabel.Reason = "fine after all"
		passLabel.LabeledAt = testutil.FixedTime.Add(24 * time.Hour)
		rig.writeLabels(t, passLabel)
		rig.forgetWrites()

		result, err := rig.service().ExtendEvalSets(context.Background())

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		visibleCases := rig.visibleCases(t, labelEvalVisiblePath)
		if labelEvalCaseIDs(visibleCases) != "golden-01,"+caseID+",golden-02" {
			t.Fatalf("expected the case at the same position, got %s", labelEvalCaseIDs(visibleCases))
		}
		updatedCase := visibleCases[1]
		if updatedCase.Label == nil || updatedCase.Label.Verdict != verifymodels.AcceptanceVerdictPass || updatedCase.Label.Session != 2 {
			t.Errorf("expected the session 2 pass label, got %+v", updatedCase.Label)
		}
		if !strings.HasPrefix(updatedCase.Expectation, "User accepted this output: fine after all") {
			t.Errorf("unexpected expectation %q", updatedCase.Expectation)
		}
		if result.Updated != 1 || result.Added != 0 || result.LabelsUsed != 1 {
			t.Errorf("expected 1 updated, 0 added, 1 used, got %+v", result)
		}
		if len(rig.forgeStore.writtenPaths) != 0 {
			t.Errorf("expected no held-out write, got %v", rig.forgeStore.writtenPaths)
		}
	})

	t.Run("a case moved into held_out.jsonl stays held out (E23)", func(t *testing.T) {
		rig := newLabelEvalXPostingRig(t)
		storedLabel := labelEvalLabel("S05", labelEvalFireRunID)
		rig.writeHeldOutCases(t, verifymodels.EvalCase{
			SchemaVersion: verifymodels.CurrentEvalCaseSchemaVersion,
			ID:            caseID,
			NodeID:        "draft",
			Category:      verifymodels.EvalCategoryGolden,
			Source:        verifymodels.EvalSourceUserExample,
			Input:         []byte(labelEvalCanonicalDraftInput(labelEvalVisibleRowID)),
			Expectation:   "User rejected this output: old reason",
			HeldOut:       true,
			Label: &verifymodels.EvalCaseLabel{SimulationRunID: labelEvalSimulationRunID, Session: 1, SampleID: "S05", OutputID: "ledger:9",
				FireRunID: labelEvalFireRunID, ProducerNodeID: "publish", Verdict: "fail", Reason: "old reason", LabeledAt: storedLabel.LabeledAt},
		})
		newerLabel := labelEvalLabel("S05", labelEvalFireRunID)
		newerLabel.Verdict = verifymodels.AcceptanceVerdictPass
		newerLabel.Accepted = true
		newerLabel.Reason = "fine"
		rig.writeLabels(t, newerLabel)
		rig.writeDraftInput(t, labelEvalSimulationRunID, labelEvalFireRunID, labelEvalVisibleRowID)

		result, err := rig.service().ExtendEvalSets(context.Background())

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		heldOutCases := rig.heldOutCases(t)
		if len(heldOutCases) != 1 || heldOutCases[0].ID != caseID || !heldOutCases[0].HeldOut || heldOutCases[0].Label == nil || heldOutCases[0].Label.Verdict != "pass" {
			t.Errorf("expected the updated case to stay held out, got %+v", heldOutCases)
		}
		if len(rig.projectStore.writtenPaths) != 0 || strings.Contains(labelEvalReadText(rig.projectStore, labelEvalVisiblePath), caseID) {
			t.Errorf("expected the visible file untouched, got writes %v", rig.projectStore.writtenPaths)
		}
		expectedNodes := []verifymodels.LabelEvalCaseNodeChange{{NodeID: "draft", VisiblePath: labelEvalVisiblePath, HeldOutUpdated: 1}}
		if result.Updated != 1 || fmt.Sprint(result.Nodes) != fmt.Sprint(expectedNodes) {
			t.Errorf("expected 1 held-out update %v, got %+v", expectedNodes, result)
		}
	})
}

// T26 (R20; E20, finder E34): the same input labelled twice keeps the newest label (labeled_at compared as an
// instant, then session, then file position); the other is superseded.
func TestExtendEvalSetsKeepsTheNewestLabelForTheSameInput(t *testing.T) {
	india := time.FixedZone("IST", 5*3600+30*60)
	testCases := []struct {
		name             string
		firstRunLabel    func(label *verifymodels.AcceptanceLabel) // run A, sample S01
		secondRunLabel   func(label *verifymodels.AcceptanceLabel) // run B, sample S03
		firstRunInFile   bool                                      // run A's label comes first in the file
		expectedWinnerID string
		expectedLoser    verifymodels.LabelEvalCaseSkip
	}{
		{
			name:             "the later labeled_at wins over the later position",
			firstRunLabel:    func(label *verifymodels.AcceptanceLabel) {},
			secondRunLabel:   func(label *verifymodels.AcceptanceLabel) { label.LabeledAt = testutil.FixedTime.Add(24 * time.Hour) },
			firstRunInFile:   false,
			expectedWinnerID: "S03",
			expectedLoser:    labelEvalSkip(labelEvalSimulationRunID, "S01", verifymodels.LabelSkipSuperseded),
		},
		{
			name:             "the same labeled_at: the higher session wins",
			firstRunLabel:    func(label *verifymodels.AcceptanceLabel) { label.Session = 2 },
			secondRunLabel:   func(label *verifymodels.AcceptanceLabel) {},
			firstRunInFile:   true,
			expectedWinnerID: "S01",
			expectedLoser:    labelEvalSkip(labelEvalOtherSimulationRunID, "S03", verifymodels.LabelSkipSuperseded),
		},
		{
			name:             "the same labeled_at and session: the later position wins",
			firstRunLabel:    func(label *verifymodels.AcceptanceLabel) {},
			secondRunLabel:   func(label *verifymodels.AcceptanceLabel) {},
			firstRunInFile:   true,
			expectedWinnerID: "S03",
			expectedLoser:    labelEvalSkip(labelEvalSimulationRunID, "S01", verifymodels.LabelSkipSuperseded),
		},
		{
			name: "labeled_at offsets are compared as instants",
			firstRunLabel: func(label *verifymodels.AcceptanceLabel) {
				label.LabeledAt = time.Date(2026, 11, 28, 14, 0, 0, 0, india)
			},
			secondRunLabel:   func(label *verifymodels.AcceptanceLabel) {},
			firstRunInFile:   false,
			expectedWinnerID: "S03",
			expectedLoser:    labelEvalSkip(labelEvalSimulationRunID, "S01", verifymodels.LabelSkipSuperseded),
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			rig := newLabelEvalXPostingRig(t)
			firstRunLabel := labelEvalLabel("S01", labelEvalFireRunIDFor(1))
			testCase.firstRunLabel(&firstRunLabel)
			secondRunLabel := labelEvalLabel("S03", labelEvalFireRunIDFor(2))
			secondRunLabel.SimulationRunID = labelEvalOtherSimulationRunID
			testCase.secondRunLabel(&secondRunLabel)
			if testCase.firstRunInFile {
				rig.writeLabels(t, firstRunLabel, secondRunLabel)
			} else {
				rig.writeLabels(t, secondRunLabel, firstRunLabel)
			}
			rig.writeDraftInput(t, labelEvalSimulationRunID, labelEvalFireRunIDFor(1), labelEvalVisibleRowID)
			rig.writeDraftInput(t, labelEvalOtherSimulationRunID, labelEvalFireRunIDFor(2), labelEvalVisibleRowID)
			caseID, _ := labelEvalExpectedIdentity("draft", labelEvalCanonicalDraftInput(labelEvalVisibleRowID))

			result, err := rig.service().ExtendEvalSets(context.Background())

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			storedCase := labelEvalCaseByID(t, rig.visibleCases(t, labelEvalVisiblePath), caseID)
			if storedCase.Label == nil || storedCase.Label.SampleID != testCase.expectedWinnerID {
				t.Errorf("expected the label of %s to win, got %+v", testCase.expectedWinnerID, storedCase.Label)
			}
			if result.Added != 1 {
				t.Errorf("expected one case, got %d added", result.Added)
			}
			labelEvalRequireSkips(t, result, testCase.expectedLoser)
		})
	}
}

// T27 (R24; E21): an existing S40 case with the same input makes the label a duplicate_input skip; that case is untouched.
func TestExtendEvalSetsSkipsAnInputThatAnExistingCaseAlreadyHas(t *testing.T) {
	rig := newLabelEvalTestRig(t, labelEvalXPostingSpec(t))
	rig.writeVisibleCases(t, labelEvalVisiblePath, labelEvalGoldenCase("golden-01", labelEvalDraftInputJSON(labelEvalVisibleRowID)))
	visibleBefore := labelEvalReadText(rig.projectStore, labelEvalVisiblePath)
	rig.writeLabels(t, labelEvalLabel("S05", labelEvalFireRunID))
	rig.writeDraftInput(t, labelEvalSimulationRunID, labelEvalFireRunID, labelEvalVisibleRowID)

	result, err := rig.service().ExtendEvalSets(context.Background())

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	labelEvalRequireSkips(t, result, labelEvalSkip(labelEvalSimulationRunID, "S05", verifymodels.LabelSkipDuplicateInput))
	if result.Added != 0 || labelEvalReadText(rig.projectStore, labelEvalVisiblePath) != visibleBefore {
		t.Errorf("expected the golden line untouched and nothing added, got %+v", result)
	}
	labelEvalRequireNoWrites(t, rig)
}

// T28 (R21, R22; E15, E16, E17, finder E39): a missing eval set skips the node without creating it; a bad eval_set
// path is exit 2; a corrupt visible or held-out file is ErrEvalSetCorrupt; a custom eval_set path is used.
func TestExtendEvalSetsHandlesMissingInvalidAndCorruptEvalSets(t *testing.T) {
	t.Run("no visible eval set (E15)", func(t *testing.T) {
		rig := newLabelEvalTestRig(t, labelEvalXPostingSpec(t))
		rig.writeLabels(t, labelEvalLabel("S05", labelEvalFireRunID))
		rig.writeDraftInput(t, labelEvalSimulationRunID, labelEvalFireRunID, labelEvalHeldOutRowID)

		result, err := rig.service().ExtendEvalSets(context.Background())

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		labelEvalRequireSkips(t, result, labelEvalSkip(labelEvalSimulationRunID, "S05", verifymodels.LabelSkipNoEvalSet))
		if exists, _ := rig.projectStore.MemoryFileStore.FileExists(labelEvalVisiblePath); exists {
			t.Error("expected the eval set not to be created")
		}
		labelEvalRequireNoWrites(t, rig)
	})

	t.Run("eval_set ../x.jsonl (E16)", func(t *testing.T) {
		rig := newLabelEvalTestRig(t, labelEvalSpecWithEvalSet(t, "../x.jsonl"))
		rig.writeLabels(t, labelEvalLabel("S05", labelEvalFireRunID))
		rig.writeDraftInput(t, labelEvalSimulationRunID, labelEvalFireRunID, labelEvalVisibleRowID)

		_, err := rig.service().ExtendEvalSets(context.Background())

		var invalidError *sharederrors.ErrInvalidInput
		labelEvalRequireAs(t, err, &invalidError)
		if invalidError.Field != "nodes.draft.verify.eval_set" {
			t.Errorf("expected field nodes.draft.verify.eval_set, got %q", invalidError.Field)
		}
		requireExitCode(t, err, sharederrors.ExitCodeInvalidInput)
		labelEvalRequireNoWrites(t, rig)
	})

	corruptCases := []struct {
		name         string
		arrange      func(t *testing.T, rig *labelEvalTestRig)
		expectedPath string
		expectedLine int
	}{
		{
			name: "visible line 4 is not JSON (E17)",
			arrange: func(t *testing.T, rig *labelEvalTestRig) {
				t.Helper()

				validLine := labelEvalReadText(rig.projectStore, labelEvalVisiblePath)
				labelEvalWrite(t, rig.projectStore.MemoryFileStore, labelEvalVisiblePath, validLine+validLine+validLine+"not json\n")
			},
			expectedPath: labelEvalVisiblePath,
			expectedLine: 4,
		},
		{
			name: "held-out line 1 is not JSON (finder E39)",
			arrange: func(t *testing.T, rig *labelEvalTestRig) {
				t.Helper()

				labelEvalWrite(t, rig.forgeStore.MemoryFileStore, labelEvalHeldOutPath, "{bad\n")
			},
			expectedPath: labelEvalHeldOutPath,
			expectedLine: 1,
		},
	}
	for _, corruptCase := range corruptCases {
		t.Run(corruptCase.name, func(t *testing.T) {
			rig := newLabelEvalXPostingRig(t)
			corruptCase.arrange(t, rig)
			rig.writeLabels(t, labelEvalLabel("S05", labelEvalFireRunID))
			rig.writeDraftInput(t, labelEvalSimulationRunID, labelEvalFireRunID, labelEvalVisibleRowID)

			_, err := rig.service().ExtendEvalSets(context.Background())

			var corruptError *verifyerrors.ErrEvalSetCorrupt
			labelEvalRequireAs(t, err, &corruptError)
			if !strings.HasSuffix(corruptError.Path, corruptCase.expectedPath) || corruptError.Line != corruptCase.expectedLine {
				t.Errorf("expected %s line %d, got %s line %d", corruptCase.expectedPath, corruptCase.expectedLine, corruptError.Path, corruptError.Line)
			}
			requireExitCode(t, err, sharederrors.ExitCodeInvalidInput)
			labelEvalRequireNoWrites(t, rig)
		})
	}

	t.Run("a custom verify.eval_set path is used", func(t *testing.T) {
		rig := newLabelEvalXPostingRig(t)
		rig.writeLabels(t, labelEvalLabel("S05", labelEvalFireRunID))
		rig.writeDraftInput(t, labelEvalSimulationRunID, labelEvalFireRunID, labelEvalVisibleRowID)

		result, err := rig.service().ExtendEvalSets(context.Background())

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if fmt.Sprint(rig.projectStore.writtenPaths) != fmt.Sprint([]string{labelEvalVisiblePath}) {
			t.Errorf("expected one write of %s, got %v", labelEvalVisiblePath, rig.projectStore.writtenPaths)
		}
		if exists, _ := rig.projectStore.MemoryFileStore.FileExists(labelEvalDefaultVisiblePath); exists {
			t.Error("expected the default eval set path not to be created")
		}
		if len(result.Nodes) != 1 || result.Nodes[0].VisiblePath != labelEvalVisiblePath {
			t.Errorf("expected the node change to name %s, got %+v", labelEvalVisiblePath, result.Nodes)
		}
	})
}

// T29 (R25; E25): a cancelled context stops the run before the first write with exit 10.
func TestExtendEvalSetsWithCancelledContextWritesNothing(t *testing.T) {
	rig := newLabelEvalXPostingRig(t)
	rig.writeLabels(t, labelEvalLabel("S05", labelEvalFireRunID))
	rig.writeDraftInput(t, labelEvalSimulationRunID, labelEvalFireRunID, labelEvalVisibleRowID)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := rig.service().ExtendEvalSets(ctx)

	var cancelledError *verifyerrors.ErrLabelEvalCasesCancelled
	labelEvalRequireAs(t, err, &cancelledError)
	requireExitCode(t, err, sharederrors.ExitCodeCancelled)
	labelEvalRequireNoWrites(t, rig)
}

// T30 (R26; E24): a failed save is logged and returned as ErrSavingLabelEvalCases{NodeID: "draft"} (exit 1) with
// its cause; the visible file is written before the held-out file; a file already saved stays saved and a
// re-run finishes the rest.
func TestExtendEvalSetsReturnsSavingErrorWhenTheEvalSetCannotBeWritten(t *testing.T) {
	arrange := func(t *testing.T) *labelEvalTestRig {
		t.Helper()

		rig := newLabelEvalXPostingRig(t)
		rig.writeLabels(t, labelEvalLabel("S01", labelEvalFireRunIDFor(1)), labelEvalLabel("S02", labelEvalFireRunIDFor(2)))
		rig.writeDraftInput(t, labelEvalSimulationRunID, labelEvalFireRunIDFor(1), labelEvalVisibleRowID)
		rig.writeDraftInput(t, labelEvalSimulationRunID, labelEvalFireRunIDFor(2), labelEvalHeldOutRowID)
		return rig
	}
	requireSavingError := func(t *testing.T, rig *labelEvalTestRig, err error) {
		t.Helper()

		var savingError *verifyerrors.ErrSavingLabelEvalCases
		labelEvalRequireAs(t, err, &savingError)
		if savingError.NodeID != "draft" || !errors.Is(err, testutil.ErrDiskFull) {
			t.Errorf("expected node draft with the disk error kept, got %q and %v", savingError.NodeID, err)
		}
		requireExitCode(t, err, sharederrors.ExitCodeInternalError)
		if !strings.Contains(rig.logs.String(), "level=ERROR") {
			t.Errorf("expected an error log, got %s", rig.logs.String())
		}
	}

	t.Run("the visible file fails first and the held-out file is not written", func(t *testing.T) {
		rig := arrange(t)
		rig.projectStore.failWritePath = labelEvalVisiblePath

		_, err := rig.service().ExtendEvalSets(context.Background())

		requireSavingError(t, rig, err)
		if len(rig.forgeStore.writtenPaths) != 0 {
			t.Errorf("expected no held-out write after the visible failure, got %v", rig.forgeStore.writtenPaths)
		}
	})

	t.Run("the held-out file fails; the visible file stays saved and a re-run finishes", func(t *testing.T) {
		rig := arrange(t)
		rig.forgeStore.failWritePath = labelEvalHeldOutPath
		visibleCaseID, _ := labelEvalExpectedIdentity("draft", labelEvalCanonicalDraftInput(labelEvalVisibleRowID))
		heldOutCaseID, _ := labelEvalExpectedIdentity("draft", labelEvalCanonicalDraftInput(labelEvalHeldOutRowID))

		_, firstErr := rig.service().ExtendEvalSets(context.Background())
		visibleAfterFailure := labelEvalReadText(rig.projectStore, labelEvalVisiblePath)
		rig.forgeStore.failWritePath = ""
		rerunResult, rerunErr := rig.service().ExtendEvalSets(context.Background())

		requireSavingError(t, rig, firstErr)
		if !strings.Contains(visibleAfterFailure, visibleCaseID) {
			t.Error("expected the visible file saved before the held-out failure to stay saved")
		}
		if rerunErr != nil {
			t.Fatalf("expected the re-run to succeed, got %v", rerunErr)
		}
		if rerunResult.Added != 1 || rerunResult.AddedHeldOut != 1 || rerunResult.Unchanged != 1 {
			t.Errorf("expected the re-run to add the held-out case only, got %+v", rerunResult)
		}
		labelEvalCaseByID(t, rig.heldOutCases(t), heldOutCaseID)
	})
}

// T31 (R27): one info line with the counts; no input, output, reason or case id text in the logs.
func TestExtendEvalSetsLogsCountsButNoText(t *testing.T) {
	rig := newLabelEvalXPostingRig(t)
	secretLabel := labelEvalLabel("S01", labelEvalFireRunIDFor(1))
	secretLabel.Reason = "leaked " + labelEvalSecret()
	failedFireLabel := labelEvalLabel("S03", labelEvalFireRunIDFor(3))
	failedFireLabel.OutputID = "failure:" + labelEvalFireRunIDFor(3)
	rig.writeLabels(t, secretLabel, labelEvalLabel("S02", labelEvalFireRunIDFor(2)), failedFireLabel)
	rig.writeDraftInput(t, labelEvalSimulationRunID, labelEvalFireRunIDFor(1), labelEvalVisibleRowID)
	rig.writeDraftInput(t, labelEvalSimulationRunID, labelEvalFireRunIDFor(2), labelEvalHeldOutRowID)

	_, err := rig.service().ExtendEvalSets(context.Background())

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	countLines := []string{}
	for _, line := range strings.Split(rig.logs.String(), "\n") {
		if strings.Contains(line, "labels_read=") {
			countLines = append(countLines, line)
		}
	}
	if len(countLines) != 1 || !strings.Contains(countLines[0], "level=INFO") {
		t.Fatalf("expected one info line with the counts, got %q", countLines)
	}
	for _, expectedCount := range []string{"simulation_runs=1", "labels_read=3", "labels_used=3", "added=2", "added_held_out=1", "updated=0", "unchanged=0", "skipped=1"} {
		if !strings.Contains(countLines[0], expectedCount) {
			t.Errorf("expected %s in %q", expectedCount, countLines[0])
		}
	}
	for _, privateText := range []string{"Our release-day meme", "example.com", labelEvalRejectReason, "lol this meme", "leaked", labelEvalSecret(), "acceptance-"} {
		if strings.Contains(rig.logs.String(), privateText) {
			t.Errorf("logs hold %q:\n%s", privateText, rig.logs.String())
		}
	}
}

// T32 (R28): skips come in label file order, node changes in spec node order, and only changed nodes are listed.
func TestExtendEvalSetsReportsSkipsAndNodeChangesInOrder(t *testing.T) {
	rig := newLabelEvalTestRig(t, labelEvalTwoLLMSpecYAML)
	for _, nodeID := range []string{"draft", "headline", "quiet"} {
		rig.writeVisibleCases(t, "evals/"+nodeID+"/cases.jsonl", labelEvalGoldenCase("golden-01", `{"row":{"row_id":"g1"}}`))
	}
	headlineLabel := labelEvalLabel("S01", labelEvalFireRunIDFor(1))
	headlineLabel.NodeID = "publish_headline"
	failedFireLabel := labelEvalLabel("S02", labelEvalFireRunIDFor(5))
	failedFireLabel.OutputID = "failure:" + labelEvalFireRunIDFor(5)
	draftLabel := labelEvalLabel("S03", labelEvalFireRunIDFor(2))
	draftLabel.NodeID = "publish_draft"
	goneLabel := labelEvalLabel("S04", labelEvalFireRunIDFor(3))
	goneLabel.NodeID = "gone"
	rig.writeLabels(t, headlineLabel, failedFireLabel, draftLabel, goneLabel)
	rig.writeNodeInputs(t, labelEvalSimulationRunID, labelEvalFireRunIDFor(1), labelEvalRecordedLine(labelEvalFireRunIDFor(1), "headline", `{"row":{"row_id":"h1","text":"Headline"}}`))
	rig.writeNodeInputs(t, labelEvalSimulationRunID, labelEvalFireRunIDFor(2), labelEvalRecordedLine(labelEvalFireRunIDFor(2), "draft", labelEvalDraftInputJSON(labelEvalVisibleRowID)))

	result, err := rig.service().ExtendEvalSets(context.Background())

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	labelEvalRequireSkips(t, result,
		labelEvalSkip(labelEvalSimulationRunID, "S02", verifymodels.LabelSkipNoOutput),
		labelEvalSkip(labelEvalSimulationRunID, "S04", verifymodels.LabelSkipNodeNotInSpec))
	if len(result.Nodes) != 2 || result.Nodes[0].NodeID != "draft" || result.Nodes[1].NodeID != "headline" {
		t.Fatalf("expected node changes for draft then headline only, got %+v", result.Nodes)
	}
	for _, nodeChange := range result.Nodes {
		if nodeChange.VisiblePath != "evals/"+nodeChange.NodeID+"/cases.jsonl" || nodeChange.VisibleAdded+nodeChange.HeldOutAdded != 1 {
			t.Errorf("unexpected node change %+v", nodeChange)
		}
	}
	if result.Added != 2 {
		t.Errorf("expected 2 added, got %+v", result)
	}
}

// T33 (R22): a read error of the visible or held-out eval set is ErrLoadingLabelEvalInputs{What: <path>} (exit 1).
func TestExtendEvalSetsReturnsLoadingErrorWhenTheEvalSetCannotBeRead(t *testing.T) {
	testCases := []struct {
		name         string
		failingStore func(rig *labelEvalTestRig) *labelEvalRecordingStore
		failingPath  string
	}{
		{name: "the visible file", failingStore: func(rig *labelEvalTestRig) *labelEvalRecordingStore { return rig.projectStore }, failingPath: labelEvalVisiblePath},
		{name: "the held-out file", failingStore: func(rig *labelEvalTestRig) *labelEvalRecordingStore { return rig.forgeStore }, failingPath: labelEvalHeldOutPath},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			rig := newLabelEvalXPostingRig(t)
			rig.writeHeldOutCases(t, labelEvalGoldenCase("golden-04", `{"row":{"row_id":"r4"}}`))
			rig.writeLabels(t, labelEvalLabel("S05", labelEvalFireRunID))
			rig.writeDraftInput(t, labelEvalSimulationRunID, labelEvalFireRunID, labelEvalVisibleRowID)
			testCase.failingStore(rig).failReadPath = testCase.failingPath

			_, err := rig.service().ExtendEvalSets(context.Background())

			var loadingError *verifyerrors.ErrLoadingLabelEvalInputs
			labelEvalRequireAs(t, err, &loadingError)
			if loadingError.What != testCase.failingPath || !errors.Is(err, testutil.ErrDiskFull) {
				t.Errorf("expected What %q with the disk error kept, got %q and %v", testCase.failingPath, loadingError.What, err)
			}
			requireExitCode(t, err, sharederrors.ExitCodeInternalError)
			labelEvalRequireNoWrites(t, rig)
		})
	}
}

// T33a (R03, R06, D18; E37): S08's real builder profile cannot Read or Grep the recorded node inputs, because they
// live under .forge/judge/. Moving models.SimulationNodeInputsFolder out of judge/ fails this test.
func TestBuilderProfileCannotReadRecordedNodeInputs(t *testing.T) {
	profileService := newTestProfileService(storage.NewMemoryFileStore())
	inputsPath := ".forge/" + verifymodels.SimulationNodeInputsFolder + "/" + labelEvalSimulationRunID + "/" + labelEvalFireRunID + "/" + verifymodels.SimulationNodeInputsFileName
	testCases := []gateDecisionCase{
		{name: "Read", request: toolCallForTest("build", "builder", "Read", `{"file_path":"`+inputsPath+`"}`), expectedRule: sharedmodels.RuleReadDenied},
		{name: "Grep", request: toolCallForTest("build", "builder", "Grep", `{"pattern":"meme","path":"`+inputsPath+`"}`), expectedRule: sharedmodels.RuleReadDenied},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			testCase.profileService = profileService

			decision := decideForTest(testCase)

			assertDecisionForTest(t, decision, false, false, sharedmodels.RuleReadDenied)
		})
	}
}

// T46 (R22, R24; finder E38): an existing but empty eval set, or one without a final newline, gets the case
// appended as a whole new line.
func TestExtendEvalSetsAddsToAnEmptyOrUnterminatedEvalSet(t *testing.T) {
	goldenLine := `{"schema_version":1,"id":"golden-01","node_id":"draft","category":"golden","source":"intent","input":{"row":{"row_id":"r7"}},"expectation":"A short post."}`
	testCases := []struct {
		name            string
		visibleText     string
		expectedVisible string
	}{
		{name: "an empty file", visibleText: "", expectedVisible: labelEvalExpectedR9Line + "\n"},
		{name: "no final newline", visibleText: goldenLine, expectedVisible: goldenLine + "\n" + labelEvalExpectedR9Line + "\n"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			rig := newLabelEvalTestRig(t, labelEvalXPostingSpec(t))
			labelEvalWrite(t, rig.projectStore.MemoryFileStore, labelEvalVisiblePath, testCase.visibleText)
			rig.writeLabels(t, labelEvalLabel("S05", labelEvalFireRunID))
			rig.writeDraftInput(t, labelEvalSimulationRunID, labelEvalFireRunID, labelEvalVisibleRowID)

			result, err := rig.service().ExtendEvalSets(context.Background())

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if visible := labelEvalReadText(rig.projectStore, labelEvalVisiblePath); visible != testCase.expectedVisible {
				t.Errorf("unexpected visible file:\n%s\nwant:\n%s", visible, testCase.expectedVisible)
			}
			if result.Added != 1 || len(result.Skipped) != 0 {
				t.Errorf("expected one case added, got %+v", result)
			}
		})
	}
}
