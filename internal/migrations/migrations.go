// Package migrations upgrades stored Forge JSON from older schema versions on load.
package migrations

import (
	"bytes"
	"encoding/json"
)

// Stored schema versions handled here.
const (
	claimSchemaVersionV1       = 1
	claimSchemaVersionV2       = 2
	facetOutputSchemaVersionV1 = 1
	facetOutputSchemaVersionV2 = 2
)

// UpgradeClaims turns every version-1 claim line in a claims.jsonl body into version 2.
// Lines that are not old JSON objects are left untouched, so the repository can report the corrupt line.
func UpgradeClaims(data []byte) ([]byte, error) {
	var upgraded bytes.Buffer
	lines := bytes.Split(data, []byte("\n"))
	for index, line := range lines {
		if index > 0 {
			upgraded.WriteByte('\n')
		}
		newLine, err := UpgradeClaimLine(line)
		if err != nil {
			return nil, err
		}
		upgraded.Write(newLine)
	}
	return upgraded.Bytes(), nil
}

// UpgradeClaimLine turns one version-1 claim JSON line into version 2, moving "claim" into "fact".
func UpgradeClaimLine(line []byte) ([]byte, error) {
	claimMap, migratable, err := readMigratableJSONObject(line, claimSchemaVersionV1)
	if err != nil || !migratable {
		return line, err
	}
	migrateClaimMap(claimMap)
	return encodeCompactJSON(claimMap)
}

// UpgradeFacetOutput turns a version-1 staged facet output into version 2 with migrated claims.
func UpgradeFacetOutput(data []byte) ([]byte, error) {
	outputMap, migratable, err := readMigratableJSONObject(data, facetOutputSchemaVersionV1)
	if err != nil || !migratable {
		return data, err
	}
	if claims, ok := outputMap["claims"].([]any); ok {
		for _, claim := range claims {
			if claimMap, isObject := claim.(map[string]any); isObject {
				migrateClaimMap(claimMap)
			}
		}
	}
	outputMap["schema_version"] = facetOutputSchemaVersionV2
	return encodeCompactJSON(outputMap)
}

// readMigratableJSONObject reads one JSON object and says whether its schema_version is at most oldVersion.
func readMigratableJSONObject(data []byte, oldVersion int) (map[string]any, bool, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, false, nil
	}
	var object map[string]any
	if err := json.Unmarshal(trimmed, &object); err != nil {
		return nil, false, nil // let the repository report the exact corrupt JSON
	}
	version, ok := storedSchemaVersion(object)
	if !ok || version > oldVersion {
		return object, false, nil
	}
	return object, true, nil
}

// storedSchemaVersion returns a whole non-negative schema_version, or false when it is missing, null or invalid.
func storedSchemaVersion(object map[string]any) (int, bool) {
	rawVersion, found := object["schema_version"]
	if !found || rawVersion == nil {
		return 0, true
	}
	versionFloat, isNumber := rawVersion.(float64)
	if !isNumber || versionFloat < 0 || versionFloat != float64(int(versionFloat)) {
		return 0, false
	}
	return int(versionFloat), true
}

// migrateClaimMap moves the old "claim" field into "fact" and stamps schema version 2.
func migrateClaimMap(claimMap map[string]any) {
	if _, hasFact := claimMap["fact"]; !hasFact {
		if oldClaim, ok := claimMap["claim"].(string); ok {
			claimMap["fact"] = oldClaim
		}
	}
	delete(claimMap, "claim")
	claimMap["schema_version"] = claimSchemaVersionV2
}

// encodeCompactJSON writes one JSON object compactly without HTML escaping.
func encodeCompactJSON(object map[string]any) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(object); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buffer.Bytes(), []byte("\n")), nil
}
