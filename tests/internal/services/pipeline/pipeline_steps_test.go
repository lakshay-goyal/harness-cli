package pipeline_test

import (
	"strings"
	"testing"

	pipeline "harness_cli/internal/services/pipeline"

	"harness_cli/internal/models/sharedmodels"
)

// pipelineStatesWith returns a state whose six pipeline phases have the given statuses, in order;
// deploy and monitor stay pending.
func pipelineStatesWith(statuses ...sharedmodels.PhaseStatus) *sharedmodels.ProjectState {
	phases := map[sharedmodels.ProjectPhase]sharedmodels.PhaseRecord{
		sharedmodels.PhaseDeploy:  {Status: sharedmodels.PhaseStatusPending},
		sharedmodels.PhaseMonitor: {Status: sharedmodels.PhaseStatusPending},
	}
	for index, phase := range pipelineTestOrderedPhases {
		status := sharedmodels.PhaseStatusPending
		if index < len(statuses) {
			status = statuses[index]
		}
		phases[phase] = sharedmodels.PhaseRecord{Status: status}
	}
	return &sharedmodels.ProjectState{Name: "demo", Phases: phases}
}

// T01 (S69 R02, E03, E04): a folder path becomes a simple project name, "workflow" when nothing is left.
func TestPipelineProjectNameMakesASimpleName(t *testing.T) {
	testCases := []struct {
		name             string
		projectDirectory string
		expectedName     string
	}{
		{name: "spaces and punctuation (E03)", projectDirectory: "/home/a/My Weekly Posts!", expectedName: "my-weekly-posts"},
		{name: "root folder (E04)", projectDirectory: "/", expectedName: "workflow"},
		{name: "only non-ascii letters (E04)", projectDirectory: "/tmp/日本", expectedName: "workflow"},
		{name: "non-ascii letters then ascii", projectDirectory: "/tmp/日本x", expectedName: "x"},
		{name: "trailing slash", projectDirectory: "/a/b/", expectedName: "b"},
		{name: "upper case", projectDirectory: "/work/ABC", expectedName: "abc"},
		{name: "relative path with underscore", projectDirectory: "projects/Demo_2", expectedName: "demo-2"},
		{name: "empty path", projectDirectory: "", expectedName: "workflow"},
		{name: "dot", projectDirectory: ".", expectedName: "workflow"},
		{name: "dot dot", projectDirectory: "..", expectedName: "workflow"},
		{name: "long name cut to 60", projectDirectory: "/x/" + strings.Repeat("a", 80), expectedName: strings.Repeat("a", 60)},
		{name: "cut that ends in a dash is trimmed again", projectDirectory: "/x/" + strings.Repeat("a", 59) + " " + strings.Repeat("b", 20), expectedName: strings.Repeat("a", 59)},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			projectName := pipeline.PipelineProjectName(testCase.projectDirectory)

			if projectName != testCase.expectedName {
				t.Errorf("expected %q, got %q", testCase.expectedName, projectName)
			}
		})
	}
}

// T02 (S69 R05, R06, D02): resume starts at the first of the six phases that has not passed.
func TestNextPipelinePhaseReturnsFirstPhaseNotPassed(t *testing.T) {
	passed := sharedmodels.PhaseStatusPassed
	testCases := []struct {
		name          string
		state         *sharedmodels.ProjectState
		expectedPhase sharedmodels.ProjectPhase
		expectedFound bool
	}{
		{name: "all pending", state: pipelineStatesWith(), expectedPhase: sharedmodels.PhaseIntake, expectedFound: true},
		{name: "stale research", state: pipelineStatesWith(passed, sharedmodels.PhaseStatusStale), expectedPhase: sharedmodels.PhaseResearch, expectedFound: true},
		{name: "blocked design", state: pipelineStatesWith(passed, passed, sharedmodels.PhaseStatusBlocked), expectedPhase: sharedmodels.PhaseDesign, expectedFound: true},
		{name: "running build", state: pipelineStatesWith(passed, passed, passed, sharedmodels.PhaseStatusRunning), expectedPhase: sharedmodels.PhaseBuild, expectedFound: true},
		{name: "pending simulate", state: pipelineStatesWith(passed, passed, passed, passed, passed), expectedPhase: sharedmodels.PhaseSimulate, expectedFound: true},
		{name: "all six passed, deploy pending", state: pipelineStatesWith(passed, passed, passed, passed, passed, passed), expectedFound: false},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			phase, found := pipeline.NextPipelinePhase(testCase.state)

			if found != testCase.expectedFound {
				t.Fatalf("expected found %t, got %t (phase %q)", testCase.expectedFound, found, phase)
			}
			if found && phase != testCase.expectedPhase {
				t.Errorf("expected phase %q, got %q", testCase.expectedPhase, phase)
			}
		})
	}
}

// T29 (S69 R05, R14, D03; edge cases EC02, EC03): a nil state, a missing phase record or a status the code
// does not know never counts as passed.
func TestNextPipelinePhaseTreatsMissingOrUnknownStatusAsNotPassed(t *testing.T) {
	passed := sharedmodels.PhaseStatusPassed
	missingResearch := pipelineStatesWith(passed, passed, passed)
	delete(missingResearch.Phases, sharedmodels.PhaseResearch)
	testCases := []struct {
		name          string
		state         *sharedmodels.ProjectState
		expectedPhase sharedmodels.ProjectPhase
	}{
		{name: "nil state", state: nil, expectedPhase: sharedmodels.PhaseIntake},
		{name: "nil phases map", state: &sharedmodels.ProjectState{Name: "demo"}, expectedPhase: sharedmodels.PhaseIntake},
		{name: "missing research record", state: missingResearch, expectedPhase: sharedmodels.PhaseResearch},
		{name: "upper-case PASSED", state: pipelineStatesWith(passed, "PASSED"), expectedPhase: sharedmodels.PhaseResearch},
		{name: "unknown status", state: pipelineStatesWith(passed, passed, "done"), expectedPhase: sharedmodels.PhaseDesign},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			phase, found := pipeline.NextPipelinePhase(testCase.state)

			if !found || phase != testCase.expectedPhase {
				t.Errorf("expected (%q, true), got (%q, %t)", testCase.expectedPhase, phase, found)
			}
		})
	}
}

// T03 (S69 R15, §4.5): each paused phase names the command that approves its gate.
func TestPipelineResumeHintNamesTheCommandForEachPhase(t *testing.T) {
	testCases := []struct {
		phase        sharedmodels.ProjectPhase
		expectedHint string
	}{
		{phase: sharedmodels.PhaseIntake, expectedHint: `sign the intent with "forge intent sign", then run "forge resume"`},
		{phase: sharedmodels.PhaseResearch, expectedHint: `decide the open gaps with "forge gaps decide", then run "forge resume"`},
		{phase: sharedmodels.PhaseDesign, expectedHint: `pick a variant with "forge design pick <a|b|c>", then run "forge resume"`},
		{phase: sharedmodels.PhaseBuild, expectedHint: `run "forge resume"`},
		{phase: sharedmodels.PhaseVerify, expectedHint: `run "forge resume"`},
		{phase: sharedmodels.PhaseSimulate, expectedHint: `review the samples with "forge accept", then run "forge resume"`},
	}
	for _, testCase := range testCases {
		t.Run(string(testCase.phase), func(t *testing.T) {
			hint := pipeline.PipelineResumeHint(testCase.phase)

			if hint != testCase.expectedHint {
				t.Errorf("expected %q, got %q", testCase.expectedHint, hint)
			}
		})
	}
}
