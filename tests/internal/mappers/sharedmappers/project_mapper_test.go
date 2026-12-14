package sharedmappers_test

import (
	"testing"
	"time"

	sharedmappers "harness_cli/internal/mappers/sharedmappers"

	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/requests"
)

// T11 (R02): a new project is version 2, in intake, with eight pending phases, no gates and no cost.
func TestToNewProjectStateStartsInTheIntakePhase(t *testing.T) {
	createdAt := time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)
	request := requests.InitProjectRequest{Name: "demo", Goal: "a goal"}

	state := sharedmappers.ToNewProjectState(request, createdAt)

	if state.Phase != sharedmodels.PhaseIntake {
		t.Errorf("expected phase %q, got %q", sharedmodels.PhaseIntake, state.Phase)
	}
	if state.SchemaVersion != 2 {
		t.Errorf("expected schema version 2, got %d", state.SchemaVersion)
	}
	if !state.CreatedAt.Equal(createdAt) || !state.UpdatedAt.Equal(createdAt) {
		t.Error("expected created and updated time to be the given time")
	}
	if len(state.Phases) != 8 {
		t.Fatalf("expected 8 phase records, got %d", len(state.Phases))
	}
	for _, phaseGate := range sharedmodels.PipelinePhases() {
		record, found := state.Phases[phaseGate.Phase]
		if !found || record.Status != sharedmodels.PhaseStatusPending || record.Attempts != 0 || record.StartedAt != nil {
			t.Errorf("phase %s: expected a pending record with 0 attempts, got %+v (found %v)", phaseGate.Phase, record, found)
		}
	}
	if state.Gates == nil || len(state.Gates) != 0 {
		t.Errorf("expected an empty, non-nil gate list, got %#v", state.Gates)
	}
	if state.BuildCostUSD != 0 {
		t.Errorf("expected build cost 0, got %v", state.BuildCostUSD)
	}
}

// T12 (R25, E07, E08): the DTO lists all eight phases in pipeline order with the newest decision per gate.
func TestToProjectStatusDTOListsEveryPhaseInPipelineOrder(t *testing.T) {
	decidedAt := time.Date(2026, 11, 28, 9, 4, 0, 0, time.UTC)
	state := &sharedmodels.ProjectState{
		Name:  "demo",
		Phase: sharedmodels.PhaseResearch,
		Phases: map[sharedmodels.ProjectPhase]sharedmodels.PhaseRecord{
			sharedmodels.PhaseIntake:   {Status: sharedmodels.PhaseStatusPassed, Attempts: 1},
			sharedmodels.PhaseResearch: {Status: sharedmodels.PhaseStatusRunning, Attempts: 2},
			sharedmodels.PhaseBuild:    {Status: sharedmodels.PhaseStatus("done"), Attempts: 1},
		},
		Gates: []sharedmodels.GateRecord{
			{Gate: sharedmodels.GateIntentSigned, Decision: sharedmodels.GateDecisionApproved, DecidedBy: sharedmodels.GateDeciderUser, DecidedAt: decidedAt},
			{Gate: sharedmodels.GateGapsAcknowledged, Decision: sharedmodels.GateDecisionApproved, DecidedBy: sharedmodels.GateDeciderUser, DecidedAt: decidedAt},
			{Gate: sharedmodels.GateGapsAcknowledged, Decision: sharedmodels.GateDecisionRejected, DecidedBy: sharedmodels.GateDeciderVerifier, DecidedAt: decidedAt},
		},
	}

	statusDTO := sharedmappers.ToProjectStatusDTO(state)

	expectedRows := []struct {
		phase          string
		status         string
		attempts       int
		gate           string
		latestDecision string
	}{
		{"intake", "passed", 1, "intent_signed", "approved by user"},
		{"research", "running", 2, "gaps_acknowledged", "rejected by verifier"},
		{"design", "pending", 0, "variant_picked", "none"},
		{"build", "done", 1, "build_compiled", "none"},
		{"verify", "pending", 0, "verify_thresholds", "none"},
		{"simulate", "pending", 0, "simulation_accepted", "none"},
		{"deploy", "pending", 0, "canary_slo", "none"},
		{"monitor", "pending", 0, "", ""},
	}
	if len(statusDTO.Phases) != len(expectedRows) {
		t.Fatalf("expected %d rows, got %d", len(expectedRows), len(statusDTO.Phases))
	}
	for index, expectedRow := range expectedRows {
		row := statusDTO.Phases[index]
		if row.Phase != expectedRow.phase || row.Status != expectedRow.status || row.Attempts != expectedRow.attempts || row.Gate != expectedRow.gate || row.LatestDecision != expectedRow.latestDecision {
			t.Errorf("row %d: expected %+v, got %+v", index, expectedRow, row)
		}
	}
	if len(statusDTO.Gates) != 3 || statusDTO.Gates[2].Decision != "rejected" || statusDTO.Gates[2].DecidedBy != "verifier" {
		t.Errorf("expected every gate record, oldest first, got %+v", statusDTO.Gates)
	}
}

// T13 (R25): dates use the display format, and an unset time is "".
func TestToProjectStatusDTOFormatsTheDate(t *testing.T) {
	startedAt := time.Date(2026, 11, 28, 9, 6, 0, 0, time.UTC)
	finishedAt := time.Date(2026, 11, 28, 9, 50, 0, 0, time.UTC)
	state := &sharedmodels.ProjectState{
		Name:      "demo",
		Phase:     sharedmodels.PhaseDesign,
		CreatedAt: time.Date(2026, 11, 28, 9, 30, 0, 0, time.UTC),
		UpdatedAt: time.Date(2026, 11, 28, 10, 15, 0, 0, time.UTC),
		Phases: map[sharedmodels.ProjectPhase]sharedmodels.PhaseRecord{
			sharedmodels.PhaseIntake: {Status: sharedmodels.PhaseStatusBlocked, Attempts: 1, StartedAt: &startedAt, FinishedAt: &finishedAt, BlockedReason: "no sources"},
		},
		Gates: []sharedmodels.GateRecord{
			{Gate: sharedmodels.GateIntentSigned, Decision: sharedmodels.GateDecisionRejected, DecidedBy: sharedmodels.GateDeciderUser, DecidedAt: finishedAt, Note: "too vague"},
		},
	}

	statusDTO := sharedmappers.ToProjectStatusDTO(state)

	if statusDTO.CreatedAt != "2026-11-28 09:30 UTC" {
		t.Errorf("unexpected date format: %q", statusDTO.CreatedAt)
	}
	if statusDTO.UpdatedAt != "2026-11-28 10:15 UTC" {
		t.Errorf("unexpected updated date: %q", statusDTO.UpdatedAt)
	}
	if statusDTO.Phase != "design" {
		t.Errorf("expected phase design, got %q", statusDTO.Phase)
	}
	if len(statusDTO.Phases) != 8 {
		t.Fatalf("expected 8 phase rows, got %d", len(statusDTO.Phases))
	}
	intakeRow := statusDTO.Phases[0]
	if intakeRow.StartedAt != "2026-11-28 09:06 UTC" || intakeRow.FinishedAt != "2026-11-28 09:50 UTC" || intakeRow.ResumedAt != "" {
		t.Errorf("unexpected intake times %+v", intakeRow)
	}
	if intakeRow.BlockedReason != "no sources" {
		t.Errorf("expected the blocked reason, got %q", intakeRow.BlockedReason)
	}
	if statusDTO.Phases[1].StartedAt != "" || statusDTO.Phases[1].FinishedAt != "" {
		t.Errorf("expected unset times to be empty, got %+v", statusDTO.Phases[1])
	}
	if len(statusDTO.Gates) != 1 || statusDTO.Gates[0].DecidedAt != "2026-11-28 09:50 UTC" || statusDTO.Gates[0].Note != "too vague" {
		t.Errorf("unexpected gate rows %+v", statusDTO.Gates)
	}
}

// T01 (R10): the init outcome becomes the contents of the three printed lines.
func TestToProjectInitDTOBuildsTheGitAndForgeIndexLines(t *testing.T) {
	testCases := []struct {
		name                   string
		gitResult              sharedmodels.GitSetupResult
		forgeIndexResult       sharedmodels.ForgeIndexWriteResult
		expectedGitLine        string
		expectedForgeIndexLine string
	}{
		{
			name:                   "initialized and written",
			gitResult:              sharedmodels.GitSetupResult{Status: sharedmodels.GitInitialized, Directory: "/home/me/my demo"},
			forgeIndexResult:       sharedmodels.ForgeIndexWriteResult{Status: sharedmodels.ForgeIndexWritten, LineCount: 15},
			expectedGitLine:        "Git: initialized a new repository in /home/me/my demo",
			expectedForgeIndexLine: "FORGE.md: written (15 lines)",
		},
		{
			name:                   "initialized and kept",
			gitResult:              sharedmodels.GitSetupResult{Status: sharedmodels.GitInitialized, Directory: "/home/me/demo"},
			forgeIndexResult:       sharedmodels.ForgeIndexWriteResult{Status: sharedmodels.ForgeIndexKept},
			expectedGitLine:        "Git: initialized a new repository in /home/me/demo",
			expectedForgeIndexLine: "FORGE.md: kept your existing file",
		},
		{
			name:                   "already a repository and written",
			gitResult:              sharedmodels.GitSetupResult{Status: sharedmodels.GitAlreadyRepository, Directory: "/home/me/demo"},
			forgeIndexResult:       sharedmodels.ForgeIndexWriteResult{Status: sharedmodels.ForgeIndexWritten, LineCount: 15},
			expectedGitLine:        "Git: already inside a repository, left alone",
			expectedForgeIndexLine: "FORGE.md: written (15 lines)",
		},
		{
			name:                   "already a repository and kept",
			gitResult:              sharedmodels.GitSetupResult{Status: sharedmodels.GitAlreadyRepository, Directory: "/home/me/demo"},
			forgeIndexResult:       sharedmodels.ForgeIndexWriteResult{Status: sharedmodels.ForgeIndexKept},
			expectedGitLine:        "Git: already inside a repository, left alone",
			expectedForgeIndexLine: "FORGE.md: kept your existing file",
		},
		{
			name:                   "skipped and written",
			gitResult:              sharedmodels.GitSetupResult{Status: sharedmodels.GitSkipped, Directory: "/home/me/demo", Warning: "git is missing"},
			forgeIndexResult:       sharedmodels.ForgeIndexWriteResult{Status: sharedmodels.ForgeIndexWritten, LineCount: 15},
			expectedGitLine:        `Warning: git skipped (git is missing); run "git init" yourself`,
			expectedForgeIndexLine: "FORGE.md: written (15 lines)",
		},
		{
			name:                   "skipped and kept",
			gitResult:              sharedmodels.GitSetupResult{Status: sharedmodels.GitSkipped, Directory: "/home/me/demo", Warning: "git is missing"},
			forgeIndexResult:       sharedmodels.ForgeIndexWriteResult{Status: sharedmodels.ForgeIndexKept},
			expectedGitLine:        `Warning: git skipped (git is missing); run "git init" yourself`,
			expectedForgeIndexLine: "FORGE.md: kept your existing file",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			outcome := sharedmodels.ProjectInitOutcome{
				State:      &sharedmodels.ProjectState{Name: "demo", Phase: sharedmodels.PhaseIntake},
				Git:        testCase.gitResult,
				ForgeIndex: testCase.forgeIndexResult,
			}

			initDTO := sharedmappers.ToProjectInitDTO(outcome)

			if initDTO.Name != "demo" || initDTO.Phase != "intake" {
				t.Errorf("expected name demo and phase intake, got %q and %q", initDTO.Name, initDTO.Phase)
			}
			if initDTO.GitLine != testCase.expectedGitLine {
				t.Errorf("expected git line %q, got %q", testCase.expectedGitLine, initDTO.GitLine)
			}
			if initDTO.ForgeIndexLine != testCase.expectedForgeIndexLine {
				t.Errorf("expected FORGE.md line %q, got %q", testCase.expectedForgeIndexLine, initDTO.ForgeIndexLine)
			}
		})
	}
}

// T01 (R10): a nil state gives an empty name and phase.
func TestToProjectInitDTOWithANilStateGivesAnEmptyNameAndPhase(t *testing.T) {
	outcome := sharedmodels.ProjectInitOutcome{
		Git:        sharedmodels.GitSetupResult{Status: sharedmodels.GitAlreadyRepository},
		ForgeIndex: sharedmodels.ForgeIndexWriteResult{Status: sharedmodels.ForgeIndexWritten, LineCount: 15},
	}

	initDTO := sharedmappers.ToProjectInitDTO(outcome)

	if initDTO.Name != "" || initDTO.Phase != "" {
		t.Errorf("expected an empty name and phase, got %q and %q", initDTO.Name, initDTO.Phase)
	}
}
