package sharedrepositories

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strconv"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
)

// schemaVersionField is the key of the schema version in every state.json.
const schemaVersionField = "schema_version"

// oldestProjectStateSchemaVersion is the first version of state.json ever written.
const oldestProjectStateSchemaVersion = 1

// versionOnePhaseNames is the phase order schema version 1 knew. It is a literal on purpose (D07):
// a merged migration must never change, even when the models constants do.
func versionOnePhaseNames() []string {
	return []string{"intake", "research", "design", "build", "verify", "simulate", "deploy"}
}

// versionTwoPhaseNames is every phase schema version 2 knows, in order. Also a literal (D07).
func versionTwoPhaseNames() []string {
	return []string{"intake", "research", "design", "build", "verify", "simulate", "deploy", "monitor"}
}

// UpgradeProjectState turns the bytes of any supported state.json into current-version JSON.
// A current-version file is returned unchanged. It never writes anything.
func UpgradeProjectState(data []byte) ([]byte, error) {
	// 1. Read the file as a JSON object and find its version.
	document, err := decodeStateDocument(data)
	if err != nil {
		return nil, err
	}
	fileVersion, err := readSchemaVersion(document)
	if err != nil {
		return nil, err
	}

	// 2. Refuse a version this forge does not know yet.
	if fileVersion > sharedmodels.CurrentProjectStateSchemaVersion {
		return nil, sharederrors.NewErrUnsupportedProjectStateVersion(fileVersion, sharedmodels.CurrentProjectStateSchemaVersion)
	}

	// 3. A current file passes through byte for byte.
	if fileVersion == sharedmodels.CurrentProjectStateSchemaVersion {
		return data, nil
	}

	// 4. Run every one-step upgrade from the file's version up to the current one.
	for version := fileVersion; version < sharedmodels.CurrentProjectStateSchemaVersion; version++ {
		if err := upgradeProjectStateOneStep(document, version); err != nil {
			return nil, err
		}
	}
	return json.Marshal(document)
}

// decodeStateDocument reads the bytes as one JSON object. Numbers stay as written, so the
// version check can tell 2 from 2.0.
func decodeStateDocument(data []byte) (map[string]any, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()

	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, sharederrors.NewErrProjectStateCorrupt(fmt.Sprintf("not valid JSON: %v", err))
	}
	// Anything after the first value (a second value or a stray brace) makes the file invalid.
	if _, err := decoder.Token(); err != io.EOF {
		return nil, sharederrors.NewErrProjectStateCorrupt("not valid JSON: extra data after the first value")
	}
	document, isObject := value.(map[string]any)
	if !isObject {
		return nil, sharederrors.NewErrProjectStateCorrupt("not a JSON object")
	}
	return document, nil
}

// readSchemaVersion returns schema_version when it is a whole-number literal of at least 1 (D05).
func readSchemaVersion(document map[string]any) (int, error) {
	versionNumber, isNumber := document[schemaVersionField].(json.Number)
	if !isNumber || !isDigitsOnly(versionNumber.String()) {
		return 0, sharederrors.NewErrProjectStateCorrupt("schema_version is missing or not a whole number")
	}
	version, err := strconv.Atoi(versionNumber.String())
	if err != nil {
		return 0, sharederrors.NewErrProjectStateCorrupt("schema_version is missing or not a whole number")
	}
	if version < oldestProjectStateSchemaVersion {
		return 0, sharederrors.NewErrProjectStateCorrupt(fmt.Sprintf("schema_version %d is below 1", version))
	}
	return version, nil
}

// isDigitsOnly reports whether text is one or more ASCII digits (no sign, point or exponent).
func isDigitsOnly(text string) bool {
	if text == "" {
		return false
	}
	for _, character := range text {
		if character < '0' || character > '9' {
			return false
		}
	}
	return true
}

// upgradeProjectStateOneStep changes the document from fromVersion to fromVersion+1.
// Steps are never edited or removed once merged; a new version adds a new step.
func upgradeProjectStateOneStep(document map[string]any, fromVersion int) error {
	if fromVersion == 1 {
		return upgradeProjectStateFromV1ToV2(document)
	}
	if fromVersion == 2 {
		return upgradeProjectStateFromV2ToV3(document)
	}
	return sharederrors.NewErrProjectStateCorrupt(fmt.Sprintf("no upgrade from schema_version %d", fromVersion))
}

// upgradeProjectStateFromV1ToV2 adds one record per phase, an empty gate list and a zero build cost.
// Phases before the v1 phase become passed; the v1 phase and later ones become pending (Q02).
// Nothing is invented: no timestamps and no gate records.
func upgradeProjectStateFromV1ToV2(document map[string]any) error {
	currentPhase, isText := document["phase"].(string)
	currentPhaseIndex := indexOfName(versionOnePhaseNames(), currentPhase)
	if !isText || currentPhaseIndex < 0 {
		return sharederrors.NewErrProjectStateCorrupt(fmt.Sprintf("version 1 phase %q is unknown", fmt.Sprint(document["phase"])))
	}

	phaseRecords := map[string]any{}
	for index, phaseName := range versionTwoPhaseNames() {
		status := "pending"
		if index < currentPhaseIndex {
			status = "passed"
		}
		phaseRecords[phaseName] = map[string]any{"status": status, "attempts": 0}
	}

	document["phases"] = phaseRecords
	document["gates"] = []any{}
	document["build_cost_usd"] = 0
	document[schemaVersionField] = 2
	return nil
}

// upgradeProjectStateFromV2ToV3 moves the old build cost to its own field and starts the new one at zero. The old
// amount came from the Agent SDK's own figure (cost source legacy_sdk), so it is never mixed with new costs.
func upgradeProjectStateFromV2ToV3(document map[string]any) error {
	switch oldBuildCost := document["build_cost_usd"].(type) {
	case nil:
		document["legacy_build_cost_usd"] = 0
	case int, json.Number: // an int comes from the version 1 to 2 step
		document["legacy_build_cost_usd"] = oldBuildCost
	default:
		return sharederrors.NewErrProjectStateCorrupt("build_cost_usd is not a number")
	}
	document["build_cost_usd"] = 0
	document["unknown_cost_tokens"] = 0
	document[schemaVersionField] = 3
	return nil
}

// indexOfName returns the place of name in names, or -1 when it is not there.
func indexOfName(names []string, name string) int {
	for index, candidate := range names {
		if candidate == name {
			return index
		}
	}
	return -1
}
