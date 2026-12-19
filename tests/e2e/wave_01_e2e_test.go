//go:build e2e

package e2e

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"harness_cli/internal/config"
	"harness_cli/internal/testutil"
)

// stateVersionOneJSON is a hand-written v1 state.json whose phase is research.
const stateVersionOneJSON = `{"schema_version": 1, "name": "demo", "goal": "post to X", "phase": "research",
 "created_at": "2026-11-28T09:00:00Z", "updated_at": "2026-11-28T09:00:00Z"}`

// stateVersionNinetyNineJSON is a state.json from a future forge.
const stateVersionNinetyNineJSON = `{"schema_version": 99, "name": "demo"}`

// forgeEnvironment returns the parent environment without inherited FORGE_* variables,
// plus FORGE_DIR=<workingDirectory>/.forge, plus offlinePriceEnvironment, plus extraVariables ("NAME=value").
func forgeEnvironment(workingDirectory string, extraVariables ...string) []string {
	environment := []string{}
	for _, entry := range os.Environ() {
		if strings.HasPrefix(entry, "FORGE_") {
			continue
		}
		environment = append(environment, entry)
	}
	environment = append(environment, "FORGE_DIR="+filepath.Join(workingDirectory, ".forge"))
	environment = append(environment, offlinePriceEnvironment(workingDirectory)...)
	return append(environment, extraVariables...)
}

// offlinePriceEnvironment keeps an e2e run away from the network and from the person's own files: no price list
// download, and a global Forge folder inside workingDirectory.
func offlinePriceEnvironment(workingDirectory string) []string {
	return []string{
		config.ModelPricesAPIBaseURLEnvName + "=" + config.ModelPricesOffValue,
		config.ForgeHomeEnvName + "=" + filepath.Join(workingDirectory, ".forge-home"),
	}
}

// withInternalCommands adds the harness-internal switch to an environment. Existing e2e tests exercise the
// phase and scripting commands the way the harness itself runs them (scheduler, bench, old scripts).
func withInternalCommands(environment []string) []string {
	return withEnvironmentEntry(environment, config.InternalCommandsEnvName+"="+config.InternalCommandsEnvValue)
}

// withoutInternalCommands removes the harness-internal switch, so the binary sees the user-facing CLI only.
func withoutInternalCommands(environment []string) []string {
	kept := []string{}
	prefix := config.InternalCommandsEnvName + "="
	for _, entry := range environment {
		if !strings.HasPrefix(entry, prefix) {
			kept = append(kept, entry)
		}
	}
	return kept
}

// withEnvironmentEntry replaces any existing entry of the same name with entry.
func withEnvironmentEntry(environment []string, entry string) []string {
	name, _, _ := strings.Cut(entry, "=")
	kept := []string{}
	for _, existing := range environment {
		if existingName, _, found := strings.Cut(existing, "="); found && existingName == name {
			continue
		}
		kept = append(kept, existing)
	}
	return append(kept, entry)
}

// runForgeWithEnvironment runs the built binary as the harness does: as an internal process with the internal
// command switch on.
func runForgeWithEnvironment(t *testing.T, workingDirectory string, environment []string, arguments ...string) (string, string, int) {
	t.Helper()
	return runForgeWithRawEnvironment(t, workingDirectory, withInternalCommands(environment), arguments...)
}

// runForgeAsUser runs the built binary as a person does, with only the user-facing CLI available.
func runForgeAsUser(t *testing.T, workingDirectory string, environment []string, arguments ...string) (string, string, int) {
	t.Helper()
	return runForgeWithRawEnvironment(t, workingDirectory, withoutInternalCommands(environment), arguments...)
}

// runForgeWithRawEnvironment runs the built binary with exactly the environment it is given.
func runForgeWithRawEnvironment(t *testing.T, workingDirectory string, environment []string, arguments ...string) (string, string, int) {
	t.Helper()

	command := exec.CommandContext(t.Context(), forgeBinaryPath, arguments...)
	command.Dir = workingDirectory
	command.Env = environment

	var standardOutput, errorOutput bytes.Buffer
	command.Stdout = &standardOutput
	command.Stderr = &errorOutput

	err := command.Run()
	exitCode := 0
	if err != nil {
		var exitError *exec.ExitError
		if !errors.As(err, &exitError) {
			t.Fatalf("could not run forge: %v", err)
		}
		exitCode = exitError.ExitCode()
	}
	return standardOutput.String(), errorOutput.String(), exitCode
}

// writeForgeFile writes content to <workingDirectory>/.forge/<fileName>, creating the folder.
func writeForgeFile(t *testing.T, workingDirectory string, fileName string, content []byte) {
	t.Helper()

	forgeFolder := filepath.Join(workingDirectory, ".forge")
	if err := os.MkdirAll(forgeFolder, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(forgeFolder, fileName), content, 0o644); err != nil {
		t.Fatal(err)
	}
}

// readForgeFile returns the bytes of <workingDirectory>/.forge/<fileName>, or of the newest run work file
// at the same relative path when the old top-level path is gone (the clean .forge layout).
func readForgeFile(t *testing.T, workingDirectory string, fileName string) []byte {
	t.Helper()
	if fileName == "events.jsonl" {
		return readAllForgeEvents(t, workingDirectory)
	}
	if content, found := readForgeFileAt(workingDirectory, fileName); found {
		return content
	}
	content, err := os.ReadFile(filepath.Join(workingDirectory, ".forge", fileName))
	if err != nil {
		t.Fatalf("could not read .forge/%s: %v", fileName, err)
	}
	return content
}

// readForgeFileAt reads the old root file or the newest runs/<id>/work file of a moved relative path.
func readForgeFileAt(workingDirectory string, fileName string) ([]byte, bool) {
	newestPath, newestTime := "", int64(0)
	matches, _ := filepath.Glob(filepath.Join(workingDirectory, ".forge", "runs", "*", "work", fileName))
	for _, match := range matches {
		info, err := os.Stat(match)
		if err == nil && info.ModTime().UnixNano() >= newestTime {
			newestTime = info.ModTime().UnixNano()
			newestPath = match
		}
	}
	if newestPath != "" {
		if content, err := os.ReadFile(newestPath); err == nil {
			return content, true
		}
	}
	rootPath := filepath.Join(workingDirectory, ".forge", fileName)
	if content, err := os.ReadFile(rootPath); err == nil {
		return content, true
	}
	if fileName == "research/brief.md" {
		if content, err := os.ReadFile(filepath.Join(workingDirectory, ".forge", "research.md")); err == nil {
			return content, true
		}
	}
	return nil, false
}

// forgeFileExists reports whether a forge file exists at the old path or at a new run work path.
func forgeFileExists(workingDirectory string, fileName string) bool {
	if fileName == "research/brief.md" {
		if _, err := os.Stat(filepath.Join(workingDirectory, ".forge", "research.md")); err == nil {
			return true
		}
	}
	if _, err := os.Stat(filepath.Join(workingDirectory, ".forge", fileName)); err == nil {
		return true
	}
	matches, _ := filepath.Glob(filepath.Join(workingDirectory, ".forge", "runs", "*", "work", fileName))
	return len(matches) > 0
}

// readAllForgeEvents merges the old events.jsonl and every runs/<id>/events.jsonl in seq order.
func readAllForgeEvents(t *testing.T, workingDirectory string) []byte {
	t.Helper()
	type eventLine struct {
		line string
		seq  int64
	}
	lines := []eventLine{}
	paths := []string{filepath.Join(workingDirectory, ".forge", "events.jsonl")}
	runPaths, _ := filepath.Glob(filepath.Join(workingDirectory, ".forge", "runs", "*", "events.jsonl"))
	paths = append(paths, runPaths...)
	for _, onePath := range paths {
		data, err := os.ReadFile(onePath)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
			if strings.TrimSpace(line) == "" {
				continue
			}
			var header struct {
				Seq int64 `json:"seq"`
			}
			_ = json.Unmarshal([]byte(line), &header)
			lines = append(lines, eventLine{line: line, seq: header.Seq})
		}
	}
	sort.SliceStable(lines, func(first int, second int) bool { return lines[first].seq < lines[second].seq })
	var buffer bytes.Buffer
	for _, entry := range lines {
		buffer.WriteString(entry.line + "\n")
	}
	if buffer.Len() == 0 {
		t.Fatalf("could not read any .forge events log")
	}
	return buffer.Bytes()
}

// T06 (R06, E03): inherited FORGE_* variables are dropped, FORGE_DIR is set once, extras are kept.
func TestForgeEnvironmentDropsInheritedForgeVariables(t *testing.T) {
	t.Setenv("FORGE_CORE", "nope")
	t.Setenv("FORGE_DIR", "/elsewhere")
	workingDirectory := t.TempDir()

	environment := forgeEnvironment(workingDirectory, "FORGE_CORE=scripted")

	forgeDirectoryCount := 0
	coreEntries := []string{}
	for _, entry := range environment {
		if strings.HasPrefix(entry, "FORGE_DIR=") {
			forgeDirectoryCount++
			if entry != "FORGE_DIR="+filepath.Join(workingDirectory, ".forge") {
				t.Errorf("unexpected FORGE_DIR entry %q", entry)
			}
		}
		if strings.HasPrefix(entry, "FORGE_CORE=") {
			coreEntries = append(coreEntries, entry)
		}
	}
	if forgeDirectoryCount != 1 {
		t.Errorf("expected FORGE_DIR once, got %d", forgeDirectoryCount)
	}
	if len(coreEntries) != 1 || coreEntries[0] != "FORGE_CORE=scripted" {
		t.Errorf("expected only the extra FORGE_CORE, got %v", coreEntries)
	}
}

// T18 (E37): only names starting with FORGE_ are dropped; look-alikes stay.
func TestForgeEnvironmentKeepsNamesThatOnlyLookLikeForgeVariables(t *testing.T) {
	t.Setenv("FORGERY", "1")
	t.Setenv("forge_lower", "1")

	environment := forgeEnvironment(t.TempDir())

	foundForgery, foundLower := false, false
	for _, entry := range environment {
		foundForgery = foundForgery || entry == "FORGERY=1"
		foundLower = foundLower || entry == "forge_lower=1"
	}
	if !foundForgery || !foundLower {
		t.Errorf("look-alike variables were removed (FORGERY kept: %v, forge_lower kept: %v)", foundForgery, foundLower)
	}
}

// T07 (R04, R07, E04): S02 T39 with FORGE_PROJECT_DIR pointing at a missing folder; changed by 004 T20: the folder is now created by FORGE.md.
func TestInitWithProjectDirectoryOutsideStillWritesStateIntoForgeDir(t *testing.T) {
	workingDirectory := t.TempDir()
	missingProjectDirectory := filepath.Join(t.TempDir(), "missing")
	environment := forgeEnvironment(workingDirectory, "FORGE_PROJECT_DIR="+missingProjectDirectory)

	standardOutput, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "init", "demo", "--goal", "post to X")

	if exitCode != 0 {
		t.Fatalf("init exited with %d: %s", exitCode, errorOutput)
	}
	if !strings.Contains(standardOutput, `Created forge project "demo" (phase: intake)`) {
		t.Errorf("unexpected output %q", standardOutput)
	}
	if _, err := os.Stat(filepath.Join(workingDirectory, ".forge", "state.json")); err != nil {
		t.Errorf("expected .forge/state.json: %v", err)
	}
	// T20 (004 R04, R03, E17, D60): FORGE.md is written into the missing folder, which creates it; git cannot start there.
	if _, err := os.Stat(filepath.Join(missingProjectDirectory, "FORGE.md")); err != nil {
		t.Errorf("expected FORGE.md in the project directory: %v", err)
	}
	if !strings.Contains(standardOutput, "FORGE.md: written (15 lines)") {
		t.Errorf("expected the FORGE.md line, got %q", standardOutput)
	}
	if !hasLineWithPrefix(standardOutput, "Warning: git skipped (") {
		t.Errorf("expected a line starting with \"Warning: git skipped (\", got %q", standardOutput)
	}
}

// hasLineWithPrefix reports whether some line of the output starts with prefix.
func hasLineWithPrefix(output string, prefix string) bool {
	for _, line := range strings.Split(output, "\n") {
		if strings.HasPrefix(line, prefix) {
			return true
		}
	}
	return false
}

// rowStartsWith reports whether some output line has fields that start with the given words.
func rowStartsWith(output string, words ...string) bool {
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(line)
		if len(fields) < len(words) {
			continue
		}
		matches := true
		for index, word := range words {
			if fields[index] != word {
				matches = false
			}
		}
		if matches {
			return true
		}
	}
	return false
}

// T08 (R07, E05, E06): S03 T47, the phase table, the upgrade of an old state file and a too-new one.
func TestStatusShowsPhaseTableAndUpgradesOldStateFile(t *testing.T) {
	freshDirectory := t.TempDir()
	freshEnvironment := forgeEnvironment(freshDirectory)
	runForgeWithEnvironment(t, freshDirectory, freshEnvironment, "init", "demo", "--goal", "x")

	jsonOutput, jsonErrors, jsonExitCode := runForgeWithEnvironment(t, freshDirectory, freshEnvironment, "status", "--json")

	var statusJSON struct {
		Phases []map[string]any `json:"phases"`
	}
	if jsonExitCode != 0 || jsonErrors != "" {
		t.Fatalf("status --json exit %d, stderr %q", jsonExitCode, jsonErrors)
	}
	if err := json.Unmarshal([]byte(jsonOutput), &statusJSON); err != nil || len(statusJSON.Phases) != 8 {
		t.Errorf("expected 8 phases (err %v):\n%s", err, jsonOutput)
	}

	oldDirectory := t.TempDir()
	writeForgeFile(t, oldDirectory, "state.json", []byte(stateVersionOneJSON))
	oldOutput, oldErrors, oldExitCode := runForgeWithEnvironment(t, oldDirectory, forgeEnvironment(oldDirectory), "status")
	if oldExitCode != 0 {
		t.Fatalf("status of a v1 file exited %d: %s", oldExitCode, oldErrors)
	}
	if !rowStartsWith(oldOutput, "intake", "passed") || !rowStartsWith(oldOutput, "research", "pending") {
		t.Errorf("unexpected phase table:\n%s", oldOutput)
	}
	if !bytes.Equal(readForgeFile(t, oldDirectory, "state.json"), []byte(stateVersionOneJSON)) {
		t.Errorf("status must not rewrite a v1 state.json")
	}

	futureDirectory := t.TempDir()
	writeForgeFile(t, futureDirectory, "state.json", []byte(stateVersionNinetyNineJSON))
	_, futureErrors, futureExitCode := runForgeWithEnvironment(t, futureDirectory, forgeEnvironment(futureDirectory), "status")
	if futureExitCode != 1 {
		t.Errorf("expected exit 1 for schema_version 99, got %d", futureExitCode)
	}
	if !strings.Contains(futureErrors, "schema_version 99") || !strings.Contains(futureErrors, "install a newer forge") {
		t.Errorf("unexpected message %q", futureErrors)
	}
	if !bytes.Equal(readForgeFile(t, futureDirectory, "state.json"), []byte(stateVersionNinetyNineJSON)) {
		t.Errorf("status must not rewrite a v99 state.json")
	}
}

// T09 (R02, R07): S04 T29, show and validate a hand-written intent without changing it.
func TestUserCanShowAndValidateAHandWrittenIntent(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := forgeEnvironment(workingDirectory)
	writeForgeFile(t, workingDirectory, "intent.yaml", []byte(testutil.JobSearchIntentYAML))

	showOutput, showErrors, showExitCode := runForgeWithEnvironment(t, workingDirectory, environment, "intent", "show")
	validateOutput, validateErrors, validateExitCode := runForgeWithEnvironment(t, workingDirectory, environment, "intent", "validate")

	if showExitCode != 0 || !strings.Contains(showOutput, "Autonomy: L1") {
		t.Errorf("intent show exit %d: %s\n%s", showExitCode, showErrors, showOutput)
	}
	if validateExitCode != 0 || !strings.HasPrefix(validateOutput, "Intent contract is valid (content hash ") {
		t.Errorf("intent validate exit %d: %s\n%s", validateExitCode, validateErrors, validateOutput)
	}
	if !bytes.Equal(readForgeFile(t, workingDirectory, "intent.yaml"), []byte(testutil.JobSearchIntentYAML)) {
		t.Errorf("show and validate must not change intent.yaml")
	}
}

// T10 (R07, E07, E08): S04 T30, exit codes of intent validate.
func TestIntentValidateExitCodesWithTheRealBinary(t *testing.T) {
	missingDirectory := t.TempDir()
	_, _, missingExitCode := runForgeWithEnvironment(t, missingDirectory, forgeEnvironment(missingDirectory), "intent", "validate")

	financialDirectory := t.TempDir()
	financialIntent := strings.Replace(testutil.JobSearchIntentYAML, "autonomy: L1", "autonomy: L3", 1)
	financialIntent += "irreversible_actions:\n  - { action: \"submit an application\", financial: true }\n"
	writeForgeFile(t, financialDirectory, "intent.yaml", []byte(financialIntent))
	financialOutput, _, financialExitCode := runForgeWithEnvironment(t, financialDirectory, forgeEnvironment(financialDirectory), "intent", "validate")

	if missingExitCode != 3 {
		t.Errorf("expected exit 3 without intent.yaml, got %d", missingExitCode)
	}
	expectedLine := `autonomy: L3 is not allowed for irreversible financial actions ("submit an application"); use L1 or L2`
	if financialExitCode != 2 || !strings.Contains(financialOutput, expectedLine) {
		t.Errorf("expected exit 2 with the V14 line, got %d:\n%s", financialExitCode, financialOutput)
	}
}

// T11 (R02, R07): S05 T28, show and validate the X posting spec without changing it.
func TestUserCanShowAndValidateTheXPostingSpec(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := forgeEnvironment(workingDirectory)
	specBytes := testutil.SpecTestdata(t, "x_posting_valid.yaml")
	writeForgeFile(t, workingDirectory, "spec.yaml", specBytes)

	showOutput, showErrors, showExitCode := runForgeWithEnvironment(t, workingDirectory, environment, "spec", "show")
	validateOutput, validateErrors, validateExitCode := runForgeWithEnvironment(t, workingDirectory, environment, "spec", "validate")

	if showExitCode != 0 || !strings.Contains(showOutput, "Nodes:    6") {
		t.Errorf("spec show exit %d: %s\n%s", showExitCode, showErrors, showOutput)
	}
	if validateExitCode != 0 || !strings.HasPrefix(validateOutput, "Spec is valid: spec.yaml (content hash ") {
		t.Errorf("spec validate exit %d: %s\n%s", validateExitCode, validateErrors, validateOutput)
	}
	if !bytes.Equal(readForgeFile(t, workingDirectory, "spec.yaml"), specBytes) {
		t.Errorf("show and validate must not change spec.yaml")
	}
}

// T12 (R07, E09, E10): S05 T29, schema output and exit codes of spec validate.
func TestSpecSchemaAndValidateExitCodesWithTheRealBinary(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := forgeEnvironment(workingDirectory)

	schemaOutput, _, schemaExitCode := runForgeWithEnvironment(t, workingDirectory, environment, "spec", "schema")
	_, _, missingExitCode := runForgeWithEnvironment(t, workingDirectory, environment, "spec", "validate")
	writeForgeFile(t, workingDirectory, "broken_version.yaml", testutil.SpecTestdata(t, "broken_version.yaml"))
	brokenOutput, _, brokenExitCode := runForgeWithEnvironment(t, workingDirectory, environment, "spec", "validate", "--file", "broken_version.yaml")

	if schemaExitCode != 0 || !json.Valid([]byte(schemaOutput)) {
		t.Errorf("spec schema exit %d, valid JSON: %v", schemaExitCode, json.Valid([]byte(schemaOutput)))
	}
	if missingExitCode != 3 {
		t.Errorf("expected exit 3 without spec.yaml, got %d", missingExitCode)
	}
	expectedLine := "version: unsupported spec version 2 (this Forge reads version 1)"
	if brokenExitCode != 2 || !strings.Contains(brokenOutput, expectedLine) {
		t.Errorf("expected exit 2 with the W01 line, got %d:\n%s", brokenExitCode, brokenOutput)
	}
}

// T19 (E34): --json output keeps stderr empty for intent show and spec show.
func TestIntentAndSpecShowJSONLeaveStandardErrorEmpty(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := forgeEnvironment(workingDirectory)
	writeForgeFile(t, workingDirectory, "intent.yaml", []byte(testutil.JobSearchIntentYAML))
	writeForgeFile(t, workingDirectory, "spec.yaml", testutil.SpecTestdata(t, "x_posting_valid.yaml"))

	for _, arguments := range [][]string{{"intent", "show", "--json"}, {"spec", "show", "--json"}} {
		standardOutput, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, arguments...)

		if exitCode != 0 || errorOutput != "" {
			t.Errorf("%v: exit %d, stderr %q", arguments, exitCode, errorOutput)
		}
		if !json.Valid([]byte(standardOutput)) {
			t.Errorf("%v: stdout is not JSON:\n%s", arguments, standardOutput)
		}
	}
}

// T13 (R05, R07, E01, E02): S07 T33 (wave 1 part), a bad core setting breaks no wave 1 command.
func TestInvalidCoreSettingDoesNotBreakVersion(t *testing.T) {
	testCases := []struct {
		name      string
		variables []string
		arguments []string
	}{
		{"bad core, version", []string{"FORGE_CORE=nope"}, []string{"version"}},
		{"bad core, init", []string{"FORGE_CORE=nope"}, []string{"init", "demo", "--goal", "x"}},
		{"scripted without script, version", []string{"FORGE_CORE=scripted"}, []string{"version"}},
	}

	for _, testCase := range testCases {
		workingDirectory := t.TempDir()
		environment := forgeEnvironment(workingDirectory, testCase.variables...)

		_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, testCase.arguments...)

		if exitCode != 0 || errorOutput != "" {
			t.Errorf("%s: exit %d, stderr %q", testCase.name, exitCode, errorOutput)
		}
	}

	statusDirectory := t.TempDir()
	statusEnvironment := forgeEnvironment(statusDirectory, "FORGE_CORE=nope")
	runForgeWithEnvironment(t, statusDirectory, statusEnvironment, "init", "demo", "--goal", "x")
	_, statusErrors, statusExitCode := runForgeWithEnvironment(t, statusDirectory, statusEnvironment, "status")
	if statusExitCode != 0 || statusErrors != "" {
		t.Errorf("status with a bad core: exit %d, stderr %q", statusExitCode, statusErrors)
	}
}
