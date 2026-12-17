package pythoncheck_test

import (
	"context"
	"errors"
	"testing"

	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/researchrepositories"
	research "harness_cli/internal/services/research"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

const signedHash = "9f2c4a7e1b3d5f60718293a4b5c6d7e8f9012345678901234567890abcdef012"

// approvedPhaseService has the intent_signed gate approved. Every other method is the embedded nil interface.
type approvedPhaseService struct{ types.PhaseService }

// CurrentState returns a project with the approved gate.
func (service approvedPhaseService) CurrentState() (*sharedmodels.ProjectState, error) {
	return &sharedmodels.ProjectState{
		Phase: sharedmodels.PhaseResearch,
		Gates: []sharedmodels.GateRecord{{Gate: sharedmodels.GateIntentSigned, Decision: sharedmodels.GateDecisionApproved, DecidedBy: sharedmodels.GateDeciderUser, DecidedAt: testutil.FixedTime}},
	}, nil
}

// fixedHashIntentService returns the signed hash for every intent.
type fixedHashIntentService struct{ types.IntentService }

// IntentHash returns the signed hash.
func (service fixedHashIntentService) IntentHash(*intakemodels.IntentContract) (string, error) {
	return signedHash, nil
}

// refusingProfileService fails the test's research when research goes on to the profile: the Python check must
// come first, so a lookup that fails stops everything before this.
type refusingProfileService struct{ types.ProfileService }

// GetProfile answers with an error; reaching it means research went on.
func (service refusingProfileService) GetProfile(string) (*sharedmodels.AgentProfile, error) {
	return nil, errors.New("the profile was loaded: research went on after the Python check")
}

// countingCore counts agent runs: each one is a model call.
type countingCore struct {
	types.CoreAdapter
	runs int
}

// Run counts the call and fails it.
func (core *countingCore) Run(context.Context, types.AgentRunRequest, types.EventSink) (types.AgentRunResult, error) {
	core.runs++
	return types.AgentRunResult{}, errors.New("no model call is allowed here")
}

// stoppingPythonFinder has no fitting Python.
type stoppingPythonFinder struct {
	err   error
	asked []string
}

// FindPythonFor records the framework and returns the error.
func (finder *stoppingPythonFinder) FindPythonFor(ctx context.Context, framework string) (types.FoundPython, error) {
	finder.asked = append(finder.asked, framework)
	return types.FoundPython{}, finder.err
}

// T2 (S01-026, S01-132, S01-119): research looks up the Python of the chosen framework before it starts. When none
// fits, the error comes back unchanged, no profile is loaded and not one model call is made.
func TestRunFacetsForCrewAIWithoutAFittingPythonMakesNoModelCall(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	core := &countingCore{}
	finder := &stoppingPythonFinder{err: errors.New("stand-in for ErrFrameworkRuntimeMissing")}
	service := research.NewResearchFacetService(types.ResearchFacetDependencies{
		PhaseService:            approvedPhaseService{},
		IntentService:           fixedHashIntentService{},
		ProfileService:          refusingProfileService{},
		CoreAdapter:             core,
		EventSink:               &testutil.RecordingEventSink{},
		ResearchRepository:      researchrepositories.NewResearchRepository(fileStore),
		FacetProgressRepository: researchrepositories.NewFacetProgressRepository(fileStore),
		PythonFinder:            finder,
	}, types.ResearchFacetSettings{WorkingDirectory: "/work/demo"}, testutil.DiscardLogger(), testutil.FixedClock())
	intent := testutil.NewJobSearchIntent()
	intent.Signature = &intakemodels.IntentSignature{SignedBy: "user", SignedAt: testutil.FixedTime, ContentHash: signedHash}
	intent.Target = &sharedmodels.ProductTarget{Framework: "crewai", Hosting: sharedmodels.HostingThisComputer}

	_, err := service.RunFacets(context.Background(), intent)

	if !errors.Is(err, finder.err) {
		t.Errorf("expected the finder's error, got %v", err)
	}
	if len(finder.asked) != 1 || finder.asked[0] != "crewai" {
		t.Errorf("expected one lookup for crewai, got %v", finder.asked)
	}
	if core.runs != 0 {
		t.Errorf("expected no model call before the Python check, got %d", core.runs)
	}
}
