package sharedcommands_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	sharedcommands "harness_cli/internal/cli/sharedcommands"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/dtos/shareddtos"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// statusFourOldLines are the lines `forge status` printed before this spec, word for word (D16).
const statusFourOldLines = "Project: demo\nGoal:    post to X\nPhase:   intake\nCreated: 2026-11-28 09:00 UTC\n"

// resumeHint ends every Running: line (spec §4.6).
const resumeHint = "If no forge command is still running, it stopped early; run the phase command again to resume."

// newStatusTestStore returns a memory store with a project made by `forge init`.
func newStatusTestStore(t *testing.T) *storage.MemoryFileStore {
	t.Helper()

	fileStore := storage.NewMemoryFileStore()
	if _, err := newTestProjectService(fileStore).InitProject(context.Background(), requests.InitProjectRequest{Name: "demo", Goal: "post to X"}); err != nil {
		t.Fatalf("init failed: %v", err)
	}
	return fileStore
}

// newStatusTestPhaseService builds a real phase service on the store, to move the project through phases.
func newStatusTestPhaseService(fileStore types.FileStore) types.PhaseService {
	projectRepository := sharedrepositories.NewProjectRepository(fileStore)
	auditRepository := sharedrepositories.NewAuditRepository(fileStore)
	return shared.NewPhaseService(projectRepository, auditRepository, testutil.DiscardLogger(), testutil.FixedClock())
}

// runStatus runs a fresh `forge status` command on the store.
func runStatus(t *testing.T, fileStore types.FileStore, arguments ...string) commandTestResult {
	t.Helper()

	return runCommandForTest(t, sharedcommands.NewStatusCommand(newTestProjectService(fileStore)), "", arguments...)
}

// tableRows returns the header row and the rows below it, each split into words.
func tableRows(t *testing.T, output string) [][]string {
	t.Helper()

	lines := strings.Split(output, "\n")
	for index, line := range lines {
		if !strings.HasPrefix(line, "PHASE ") {
			continue
		}
		rows := [][]string{}
		for _, rowLine := range lines[index:] {
			if strings.TrimSpace(rowLine) == "" || strings.HasPrefix(rowLine, "Blocked: ") || strings.HasPrefix(rowLine, "Running: ") {
				break
			}
			rows = append(rows, strings.Fields(rowLine))
		}
		return rows
	}
	t.Fatalf("no table header in output:\n%s", output)
	return nil
}

// requireNoControlCharacters fails when the text holds a control character other than "\n".
func requireNoControlCharacters(t *testing.T, text string) {
	t.Helper()

	for _, character := range text {
		isControl := character < 0x20 || character == 0x7f || (character >= 0x80 && character <= 0x9f)
		if isControl && character != '\n' {
			t.Fatalf("output holds control character %U:\n%q", character, text)
		}
	}
}

// T43 (R25, D16): status keeps the four old lines, then the cost and a table of all eight phases.
func TestStatusPrintsPhaseTableGatesAndBuildCost(t *testing.T) {
	fileStore := newStatusTestStore(t)
	phaseService := newStatusTestPhaseService(fileStore)
	if err := phaseService.StartPhase(sharedmodels.PhaseIntake); err != nil {
		t.Fatalf("start failed: %v", err)
	}
	approval := sharedmodels.GateRecord{Gate: sharedmodels.GateIntentSigned, Decision: sharedmodels.GateDecisionApproved, DecidedBy: sharedmodels.GateDeciderUser}
	if err := phaseService.RecordGate(approval); err != nil {
		t.Fatalf("record gate failed: %v", err)
	}
	if err := phaseService.CompletePhase(sharedmodels.PhaseIntake); err != nil {
		t.Fatalf("complete failed: %v", err)
	}
	if err := phaseService.AddBuildCost(0.75, false); err != nil {
		t.Fatalf("add cost failed: %v", err)
	}

	result := runStatus(t, fileStore)

	if result.ExitCode != sharederrors.ExitCodeSuccess || result.Stderr != "" {
		t.Fatalf("expected success, got exit %d and stderr %q", result.ExitCode, result.Stderr)
	}
	if !strings.HasPrefix(result.Stdout, statusFourOldLines+"Build cost: $0.75\n") {
		t.Errorf("expected the four old lines then the build cost, got\n%s", result.Stdout)
	}
	expectedRows := [][]string{
		{"PHASE", "STATUS", "ATTEMPTS", "GATE", "LATEST", "DECISION"},
		{"intake", "passed", "1", "intent_signed", "approved", "by", "user"},
		{"research", "pending", "0", "gaps_acknowledged", "none"},
		{"design", "pending", "0", "variant_picked", "none"},
		{"build", "pending", "0", "build_compiled", "none"},
		{"verify", "pending", "0", "verify_thresholds", "none"},
		{"simulate", "pending", "0", "simulation_accepted", "none"},
		{"deploy", "pending", "0", "canary_slo", "none"},
		{"monitor", "pending", "0", "-", "-"},
	}
	rows := tableRows(t, result.Stdout)
	if len(rows) != len(expectedRows) {
		t.Fatalf("expected %d table rows, got %d:\n%s", len(expectedRows), len(rows), result.Stdout)
	}
	for index, expectedRow := range expectedRows {
		if strings.Join(rows[index], " ") != strings.Join(expectedRow, " ") {
			t.Errorf("row %d: expected %q, got %q", index, expectedRow, rows[index])
		}
	}
}

// T44 (R26, R28, E20): blocked and running phases get their own lines, and control characters print as "?".
func TestStatusShowsBlockedReasonAndResumeHint(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	createdAt := testutil.FixedTime
	researchStartedAt := testutil.FixedTime.Add(6 * time.Minute)
	state := &sharedmodels.ProjectState{
		SchemaVersion: 2,
		Name:          "demo",
		Goal:          "post \x1b[2J to X",
		Phase:         sharedmodels.PhaseResearch,
		Phases: map[sharedmodels.ProjectPhase]sharedmodels.PhaseRecord{
			sharedmodels.PhaseIntake:   {Status: sharedmodels.PhaseStatusPassed, Attempts: 1},
			sharedmodels.PhaseResearch: {Status: sharedmodels.PhaseStatusRunning, Attempts: 2, StartedAt: &researchStartedAt},
			sharedmodels.PhaseVerify:   {Status: sharedmodels.PhaseStatusBlocked, Attempts: 1, BlockedReason: "fix budget spent\x1b[2J on node draft"},
		},
		Gates:     []sharedmodels.GateRecord{},
		CreatedAt: createdAt,
		UpdatedAt: createdAt,
	}
	if err := sharedrepositories.NewProjectRepository(fileStore).SaveProjectState(state); err != nil {
		t.Fatalf("save failed: %v", err)
	}

	result := runStatus(t, fileStore)

	if result.ExitCode != sharederrors.ExitCodeSuccess {
		t.Fatalf("expected success, got exit %d and stderr %q", result.ExitCode, result.Stderr)
	}
	expectedBlockedLine := "Blocked: verify - fix budget spent?[2J on node draft\n"
	if !strings.Contains(result.Stdout, expectedBlockedLine) {
		t.Errorf("expected %q in\n%s", expectedBlockedLine, result.Stdout)
	}
	expectedRunningLine := "Running: research since 2026-11-28 09:06 UTC (attempt 2). " + resumeHint + "\n"
	if !strings.Contains(result.Stdout, expectedRunningLine) {
		t.Errorf("expected %q in\n%s", expectedRunningLine, result.Stdout)
	}
	if !strings.Contains(result.Stdout, "Goal:    post ?[2J to X\n") {
		t.Errorf("expected the goal cleaned of control characters, got\n%s", result.Stdout)
	}
	requireNoControlCharacters(t, result.Stdout)
}

// T44, extended (R26): a running phase without a start time (a hand edit) says "an unknown time".
func TestStatusShowsUnknownTimeForARunningPhaseWithoutStart(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	state := &sharedmodels.ProjectState{
		SchemaVersion: 2,
		Name:          "demo",
		Goal:          "post to X",
		Phase:         sharedmodels.PhaseIntake,
		Phases: map[sharedmodels.ProjectPhase]sharedmodels.PhaseRecord{
			sharedmodels.PhaseIntake: {Status: sharedmodels.PhaseStatusRunning, Attempts: 1, StartedAt: nil},
		},
		Gates:     []sharedmodels.GateRecord{},
		CreatedAt: testutil.FixedTime,
		UpdatedAt: testutil.FixedTime,
	}
	if err := sharedrepositories.NewProjectRepository(fileStore).SaveProjectState(state); err != nil {
		t.Fatalf("save failed: %v", err)
	}

	result := runStatus(t, fileStore)

	if result.ExitCode != sharederrors.ExitCodeSuccess {
		t.Fatalf("expected success, got exit %d and stderr %q", result.ExitCode, result.Stderr)
	}
	expectedRunningLine := "Running: intake since an unknown time (attempt 1). " + resumeHint + "\n"
	if !strings.Contains(result.Stdout, expectedRunningLine) {
		t.Errorf("expected %q in\n%s", expectedRunningLine, result.Stdout)
	}
}

// Branch review B14: a running deploy phase is the canary, so its Running: line says so instead of the resume hint.
func TestStatusShowsTheCanaryForARunningDeployPhase(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	startedAt := testutil.FixedTime
	state := &sharedmodels.ProjectState{
		SchemaVersion: 2,
		Name:          "demo",
		Goal:          "post to X",
		Phase:         sharedmodels.PhaseDeploy,
		Phases: map[sharedmodels.ProjectPhase]sharedmodels.PhaseRecord{
			sharedmodels.PhaseDeploy: {Status: sharedmodels.PhaseStatusRunning, Attempts: 1, StartedAt: &startedAt},
		},
		Gates:     []sharedmodels.GateRecord{},
		CreatedAt: testutil.FixedTime,
		UpdatedAt: testutil.FixedTime,
	}
	if err := sharedrepositories.NewProjectRepository(fileStore).SaveProjectState(state); err != nil {
		t.Fatalf("save failed: %v", err)
	}

	result := runStatus(t, fileStore)

	if result.ExitCode != sharederrors.ExitCodeSuccess {
		t.Fatalf("expected success, got exit %d and stderr %q", result.ExitCode, result.Stderr)
	}
	if !strings.Contains(result.Stdout, "Running: deploy since") || !strings.Contains(result.Stdout, "The canary is running") {
		t.Errorf("expected the canary line in\n%s", result.Stdout)
	}
	if strings.Contains(result.Stdout, resumeHint) {
		t.Errorf("expected no resume hint for deploy in\n%s", result.Stdout)
	}
}

// T45 (R27, E25): --json prints only the status DTO as JSON, with 8 phases and "gates": [].
func TestStatusJSONPrintsOnlyTheStatusDTO(t *testing.T) {
	fileStore := newStatusTestStore(t)

	result := runStatus(t, fileStore, "--json")

	if result.ExitCode != sharederrors.ExitCodeSuccess || result.Stderr != "" {
		t.Fatalf("expected success and no stderr, got exit %d and %q", result.ExitCode, result.Stderr)
	}
	var statusDTO shareddtos.ProjectStatusDTO
	if err := json.Unmarshal([]byte(result.Stdout), &statusDTO); err != nil {
		t.Fatalf("stdout is not only the DTO as JSON: %v\n%s", err, result.Stdout)
	}
	if statusDTO.Name != "demo" || len(statusDTO.Phases) != 8 || statusDTO.Phases[7].Phase != "monitor" {
		t.Errorf("expected demo with 8 phases ending in monitor, got %+v", statusDTO)
	}
	if !strings.Contains(result.Stdout, "\"gates\": []") {
		t.Errorf("expected \"gates\": [] in the JSON, got\n%s", result.Stdout)
	}
	if !strings.HasPrefix(result.Stdout, "{\n  \"name\": \"demo\"") || !strings.HasSuffix(result.Stdout, "}\n") {
		t.Errorf("expected indented JSON ending in a newline, got\n%s", result.Stdout)
	}
}

// T46 (R23, R24, E03): no project exits 3; a newer schema exits 1 with the version message.
func TestStatusExitCodesForMissingAndUnreadableState(t *testing.T) {
	testCases := []struct {
		name             string
		stateFileContent string
		expectedExitCode int
		expectedStderr   string
	}{
		{name: "no project", stateFileContent: "", expectedExitCode: sharederrors.ExitCodeNotFound},
		{
			name:             "newer schema version",
			stateFileContent: `{"schema_version": 99, "name": "demo"}`,
			expectedExitCode: sharederrors.ExitCodeInternalError,
			expectedStderr:   "Error: could not load the project: state.json has schema_version 99, but this forge reads versions up to 3; install a newer forge\n",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := storage.NewMemoryFileStore()
			if testCase.stateFileContent != "" {
				_ = fileStore.WriteFile("state.json", []byte(testCase.stateFileContent))
			}

			result := runStatus(t, fileStore)

			if result.ExitCode != testCase.expectedExitCode {
				t.Errorf("expected exit code %d, got %d (stderr %q)", testCase.expectedExitCode, result.ExitCode, result.Stderr)
			}
			if result.Stdout != "" {
				t.Errorf("expected no stdout, got %q", result.Stdout)
			}
			if testCase.expectedStderr != "" && result.Stderr != testCase.expectedStderr {
				t.Errorf("expected stderr %q, got %q", testCase.expectedStderr, result.Stderr)
			}
		})
	}
}

// T75 (R28, edge cases E06, E32): control characters in the name, phase and a status string never reach the terminal.
func TestStatusCleansControlCharactersFromEveryStoredField(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	stateFileContent := `{"schema_version": 2, "name": "de\u001bmo", "goal": "post to X", "phase": "intake\u0007",
  "phases": {"intake": {"status": "done\u001b[31m", "attempts": 1}},
  "gates": [], "build_cost_usd": 0, "created_at": "2026-11-28T09:00:00Z", "updated_at": "2026-11-28T09:00:00Z"}`
	_ = fileStore.WriteFile("state.json", []byte(stateFileContent))

	result := runStatus(t, fileStore)

	if result.ExitCode != sharederrors.ExitCodeSuccess {
		t.Fatalf("expected success, got exit %d and stderr %q", result.ExitCode, result.Stderr)
	}
	if !strings.Contains(result.Stdout, "Project: de?mo\n") || !strings.Contains(result.Stdout, "Phase:   intake?\n") {
		t.Errorf("expected the name and phase cleaned, got\n%s", result.Stdout)
	}
	if !strings.Contains(result.Stdout, "done?[31m") {
		t.Errorf("expected the unknown status cleaned, got\n%s", result.Stdout)
	}
	requireNoControlCharacters(t, result.Stdout)
}

// T76 (§4.6, edge case E34): extra arguments or a bad --json value fail with nothing on stdout; --json=false prints text.
func TestStatusRejectsExtraArgumentsAndBadJSONFlagValues(t *testing.T) {
	testCases := []struct {
		name      string
		arguments []string
	}{
		{name: "extra argument", arguments: []string{"extra"}},
		{name: "json flag is not a bool", arguments: []string{"--json=yes"}},
		{name: "unknown flag", arguments: []string{"--yaml"}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := newStatusTestStore(t)

			result := runStatus(t, fileStore, testCase.arguments...)

			if result.ExitCode == sharederrors.ExitCodeSuccess {
				t.Errorf("expected a failure exit code, got 0")
			}
			if result.Stdout != "" || !strings.HasPrefix(result.Stderr, "Error: ") {
				t.Errorf("expected no stdout and an error line, got stdout %q stderr %q", result.Stdout, result.Stderr)
			}
		})
	}

	t.Run("json=false prints the text view", func(t *testing.T) {
		fileStore := newStatusTestStore(t)

		result := runStatus(t, fileStore, "--json=false")

		if result.ExitCode != sharederrors.ExitCodeSuccess || !strings.HasPrefix(result.Stdout, statusFourOldLines+"Build cost: $0.00\n") {
			t.Errorf("expected the text view, got exit %d and\n%s\n(stderr %q)", result.ExitCode, result.Stdout, result.Stderr)
		}
	})
}

// T77 (R27, edge case E35): --json with a load failure prints nothing on stdout and one error line on stderr.
func TestStatusJSONWithLoadFailurePrintsOnlyTheError(t *testing.T) {
	testCases := []struct {
		name             string
		stateFileContent string
		expectedExitCode int
	}{
		{name: "no project", stateFileContent: "", expectedExitCode: sharederrors.ExitCodeNotFound},
		{name: "newer schema version", stateFileContent: `{"schema_version": 99, "name": "demo"}`, expectedExitCode: sharederrors.ExitCodeInternalError},
		{name: "corrupt file", stateFileContent: `{"schema_version": 2, "na`, expectedExitCode: sharederrors.ExitCodeInternalError},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := storage.NewMemoryFileStore()
			if testCase.stateFileContent != "" {
				_ = fileStore.WriteFile("state.json", []byte(testCase.stateFileContent))
			}

			result := runStatus(t, fileStore, "--json")

			if result.ExitCode != testCase.expectedExitCode {
				t.Errorf("expected exit code %d, got %d (stderr %q)", testCase.expectedExitCode, result.ExitCode, result.Stderr)
			}
			if result.Stdout != "" {
				t.Errorf("expected no stdout, got %q", result.Stdout)
			}
			if !strings.HasPrefix(result.Stderr, "Error: ") || strings.Count(result.Stderr, "\n") != 1 {
				t.Errorf("expected exactly one error line, got %q", result.Stderr)
			}
		})
	}
}
