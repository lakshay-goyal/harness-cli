package sharedrepositories_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	sharedrepositories "harness_cli/internal/repositories/sharedrepositories"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
)

// versionOneStateFixture is a state.json exactly as `forge init` wrote it before schema version 2 (D03).
// The %s is the v1 phase.
const versionOneStateFixture = `{
  "schema_version": 1,
  "name": "demo",
  "goal": "post to X",
  "phase": "%s",
  "created_at": "2026-11-28T09:00:00Z",
  "updated_at": "2026-11-28T09:30:00Z"
}`

// versionTwoStateExample is the version 2 example of spec §4.3.
const versionTwoStateExample = `{
  "schema_version": 2,
  "name": "demo",
  "goal": "post to X",
  "phase": "research",
  "phases": {
    "build": { "status": "pending", "attempts": 0 },
    "deploy": { "status": "pending", "attempts": 0 },
    "design": { "status": "pending", "attempts": 0 },
    "intake": { "status": "passed", "attempts": 1, "started_at": "2026-11-28T09:00:00Z", "finished_at": "2026-11-28T09:05:00Z" },
    "monitor": { "status": "pending", "attempts": 0 },
    "research": { "status": "running", "attempts": 2, "started_at": "2026-11-28T09:06:00Z", "resumed_at": "2026-11-28T09:40:00Z" },
    "simulate": { "status": "pending", "attempts": 0 },
    "verify": { "status": "pending", "attempts": 0 }
  },
  "gates": [
    { "gate": "intent_signed", "decision": "approved", "decided_by": "user", "decided_at": "2026-11-28T09:04:00Z" }
  ],
  "build_cost_usd": 0.42,
  "created_at": "2026-11-28T09:00:00Z",
  "updated_at": "2026-11-28T09:40:00Z"
}`

// versionOneState returns the v1 fixture with the given phase filled in.
func versionOneState(phase string) []byte {
	return []byte(fmt.Sprintf(versionOneStateFixture, phase))
}

// upgradeAndDecode runs the upgrade and turns the result into a model, failing the test on any error.
func upgradeAndDecode(t *testing.T, data []byte) *sharedmodels.ProjectState {
	t.Helper()

	upgradedData, err := sharedrepositories.UpgradeProjectState(data)
	if err != nil {
		t.Fatalf("expected the upgrade to work, got %v", err)
	}
	var state sharedmodels.ProjectState
	if err := json.Unmarshal(upgradedData, &state); err != nil {
		t.Fatalf("upgraded bytes are not a version 2 state: %v\n%s", err, upgradedData)
	}
	return &state
}

// requireProjectStateCorrupt fails the test unless err is an ErrProjectStateCorrupt with exit code 1.
func requireProjectStateCorrupt(t *testing.T, err error) *sharederrors.ErrProjectStateCorrupt {
	t.Helper()

	var corruptError *sharederrors.ErrProjectStateCorrupt
	if !errors.As(err, &corruptError) {
		t.Fatalf("expected ErrProjectStateCorrupt, got %v", err)
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
		t.Errorf("expected exit code %d, got %d", sharederrors.ExitCodeInternalError, sharederrors.ExitCodeFor(err))
	}
	return corruptError
}

// T01 (R03, E01, E02): a v1 file becomes v2; phases before the v1 phase are passed, the rest pending.
func TestUpgradeProjectStateFromVersionOneMarksEarlierPhasesPassed(t *testing.T) {
	testCases := []struct {
		name            string
		versionOnePhase string
		passedPhases    []sharedmodels.ProjectPhase
	}{
		{name: "intake", versionOnePhase: "intake", passedPhases: nil},
		{name: "design", versionOnePhase: "design", passedPhases: []sharedmodels.ProjectPhase{sharedmodels.PhaseIntake, sharedmodels.PhaseResearch}},
		{name: "deploy", versionOnePhase: "deploy", passedPhases: []sharedmodels.ProjectPhase{
			sharedmodels.PhaseIntake, sharedmodels.PhaseResearch, sharedmodels.PhaseDesign, sharedmodels.PhaseBuild, sharedmodels.PhaseVerify, sharedmodels.PhaseSimulate,
		}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			data := versionOneState(testCase.versionOnePhase)

			state := upgradeAndDecode(t, data)

			if state.SchemaVersion != 3 {
				t.Errorf("expected schema version 3, got %d", state.SchemaVersion)
			}
			if state.Name != "demo" || state.Goal != "post to X" || string(state.Phase) != testCase.versionOnePhase {
				t.Errorf("expected name, goal and phase kept, got %q %q %q", state.Name, state.Goal, state.Phase)
			}
			if !state.CreatedAt.Equal(time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)) || !state.UpdatedAt.Equal(time.Date(2026, 11, 28, 9, 30, 0, 0, time.UTC)) {
				t.Errorf("expected both times kept, got %v and %v", state.CreatedAt, state.UpdatedAt)
			}
			if state.Gates == nil || len(state.Gates) != 0 {
				t.Errorf("expected an empty gate list, got %#v", state.Gates)
			}
			if state.BuildCostUSD != 0 {
				t.Errorf("expected build cost 0, got %v", state.BuildCostUSD)
			}
			if len(state.Phases) != len(sharedmodels.PipelinePhases()) {
				t.Fatalf("expected %d phase records, got %d", len(sharedmodels.PipelinePhases()), len(state.Phases))
			}
			for _, phaseGate := range sharedmodels.PipelinePhases() {
				record := state.Phases[phaseGate.Phase]
				expectedStatus := sharedmodels.PhaseStatusPending
				if containsPhase(testCase.passedPhases, phaseGate.Phase) {
					expectedStatus = sharedmodels.PhaseStatusPassed
				}
				if record.Status != expectedStatus {
					t.Errorf("phase %s: expected %s, got %s", phaseGate.Phase, expectedStatus, record.Status)
				}
				if record.StartedAt != nil || record.FinishedAt != nil {
					t.Errorf("phase %s: expected no invented timestamps, got %+v", phaseGate.Phase, record)
				}
			}
		})
	}
}

// containsPhase reports whether the phase is in the list.
func containsPhase(phases []sharedmodels.ProjectPhase, wanted sharedmodels.ProjectPhase) bool {
	for _, phase := range phases {
		if phase == wanted {
			return true
		}
	}
	return false
}

// T02 (R04): a file of the current version (3) passes through the upgrade byte for byte.
func TestUpgradeProjectStateLeavesTheCurrentVersionUnchanged(t *testing.T) {
	data := []byte(strings.Replace(versionTwoStateExample, `"schema_version": 2`, `"schema_version": 3`, 1))

	upgradedData, err := sharedrepositories.UpgradeProjectState(data)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if !bytes.Equal(upgradedData, data) {
		t.Errorf("expected the bytes unchanged, got\n%s", upgradedData)
	}
}

// T03 (R05, E03): a newer version than the code knows fails with a typed error naming both versions.
func TestUpgradeProjectStateRejectsANewerVersion(t *testing.T) {
	data := []byte(`{"schema_version": 4, "name": "demo"}`)

	_, err := sharedrepositories.UpgradeProjectState(data)

	var unsupportedError *sharederrors.ErrUnsupportedProjectStateVersion
	if !errors.As(err, &unsupportedError) {
		t.Fatalf("expected ErrUnsupportedProjectStateVersion, got %v", err)
	}
	if unsupportedError.FoundVersion != 4 || unsupportedError.SupportedVersion != 3 {
		t.Errorf("expected found 4 and supported 3, got %d and %d", unsupportedError.FoundVersion, unsupportedError.SupportedVersion)
	}
	expectedMessage := "state.json has schema_version 4, but this forge reads versions up to 3; install a newer forge"
	if err.Error() != expectedMessage {
		t.Errorf("expected message %q, got %q", expectedMessage, err.Error())
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
		t.Errorf("expected exit code 1, got %d", sharederrors.ExitCodeFor(err))
	}
}

// T04 (R06, E04, E05, E06): files that are not a valid state of a known version are corrupt.
func TestUpgradeProjectStateRejectsCorruptFiles(t *testing.T) {
	testCases := []struct {
		name               string
		data               string
		expectedReasonPart string
	}{
		{name: "not JSON", data: `{"schema_version": 2, "na`, expectedReasonPart: "not valid JSON"},
		{name: "JSON array", data: `[{"schema_version": 2}]`},
		{name: "two JSON values", data: `{"schema_version": 2} {}`, expectedReasonPart: "extra data after the first value"},
		{name: "stray closing brace", data: `{"schema_version": 2, "name": "d"}}`, expectedReasonPart: "extra data after the first value"},
		{name: "missing version", data: `{"name": "demo"}`},
		{name: "version zero", data: `{"schema_version": 0, "name": "demo"}`},
		{name: "version as text", data: `{"schema_version": "1", "name": "demo"}`},
		{name: "fractional version", data: `{"schema_version": 1.5, "name": "demo"}`},
		{name: "v1 monitor", data: string(versionOneState("monitor")), expectedReasonPart: `version 1 phase "monitor" is unknown`},
		{name: "v1 foo", data: string(versionOneState("foo")), expectedReasonPart: `version 1 phase "foo" is unknown`},
		{name: "v1 without phase", data: `{"schema_version": 1, "name": "demo", "goal": "post to X"}`},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := sharedrepositories.UpgradeProjectState([]byte(testCase.data))

			corruptError := requireProjectStateCorrupt(t, err)
			if corruptError.Reason == "" {
				t.Error("expected the error to say why the file is corrupt")
			}
			if !strings.Contains(corruptError.Reason, testCase.expectedReasonPart) {
				t.Errorf("expected the reason to contain %q, got %q", testCase.expectedReasonPart, corruptError.Reason)
			}
		})
	}
}

// T48 (R06, edge case E01): an empty, blank or BOM-prefixed file is corrupt, never a raw decode error.
func TestUpgradeProjectStateRejectsEmptyBlankAndBOMPrefixedFiles(t *testing.T) {
	testCases := []struct {
		name string
		data string
	}{
		{name: "empty", data: ""},
		{name: "only whitespace", data: "  \n\t "},
		{name: "byte order mark before the JSON", data: "\xef\xbb\xbf" + versionTwoStateExample},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := sharedrepositories.UpgradeProjectState([]byte(testCase.data))

			_ = requireProjectStateCorrupt(t, err)
		})
	}
}

// T49 (R06, edge cases E02, E40): schema_version must be a whole-number literal that fits an int and is at least 1.
func TestUpgradeProjectStateRejectsVersionsThatAreNotWholeNumbers(t *testing.T) {
	testCases := []struct {
		name    string
		version string
	}{
		{name: "null", version: "null"},
		{name: "true", version: "true"},
		{name: "negative", version: "-1"},
		{name: "exponent one", version: "1e0"},
		{name: "two point zero", version: "2.0"},
		{name: "exponent too large for a number", version: "1e999"},
		{name: "too large for an int", version: "99999999999999999999"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			data := []byte(`{"schema_version": ` + testCase.version + `, "name": "demo", "phase": "intake"}`)

			_, err := sharedrepositories.UpgradeProjectState(data)

			_ = requireProjectStateCorrupt(t, err)
		})
	}
}

// T50 (R03, R06, edge case E05): odd v1 shapes: a blank or non-text phase is corrupt; extra fields and a
// missing created_at still upgrade.
func TestUpgradeProjectStateHandlesOddVersionOneShapes(t *testing.T) {
	t.Run("blank phase is corrupt", func(t *testing.T) {
		_, err := sharedrepositories.UpgradeProjectState(versionOneState(""))

		_ = requireProjectStateCorrupt(t, err)
	})

	t.Run("non-text phase is corrupt", func(t *testing.T) {
		data := []byte(`{"schema_version": 1, "name": "demo", "phase": 3}`)

		_, err := sharedrepositories.UpgradeProjectState(data)

		_ = requireProjectStateCorrupt(t, err)
	})

	t.Run("extra fields and no created_at still upgrade", func(t *testing.T) {
		data := []byte(`{"schema_version": 1, "name": "demo", "goal": "post to X", "phase": "research", "owner": "someone"}`)

		state := upgradeAndDecode(t, data)

		if state.SchemaVersion != 3 || state.Name != "demo" {
			t.Errorf("expected a version 3 state named demo, got %+v", state)
		}
		if !state.CreatedAt.IsZero() {
			t.Errorf("expected no invented created_at, got %v", state.CreatedAt)
		}
		if state.Phases[sharedmodels.PhaseIntake].Status != sharedmodels.PhaseStatusPassed {
			t.Errorf("expected intake passed, got %q", state.Phases[sharedmodels.PhaseIntake].Status)
		}
	})
}
