package design_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	design "harness_cli/internal/services/design"

	"harness_cli/internal/apperrors/researcherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/repositories/researchrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// traceabilityGapsUnreadableFileStore is a memory store whose read of research/gaps.json fails with ErrDiskFull.
type traceabilityGapsUnreadableFileStore struct {
	*storage.MemoryFileStore
}

// ReadFile fails only for the gap list.
func (store traceabilityGapsUnreadableFileStore) ReadFile(relativePath string) ([]byte, error) {
	if relativePath == researchrepositories.ResearchGapsFile {
		return nil, testutil.ErrDiskFull
	}
	return store.MemoryFileStore.ReadFile(relativePath)
}

// traceabilityAdoptedGap returns an adopted gap G1 that cites the given claims.
func traceabilityAdoptedGap(claimIDs []string) researchmodels.Gap {
	gap := testutil.NewTestGap("G1", researchmodels.GapSeverityMust, researchmodels.GapDecisionAdopted)
	gap.ClaimIDs = claimIDs
	return gap
}

// traceabilityScoreGaps saves the two-criteria intent, the changed fixture spec and the gaps, then scores the matrix.
func traceabilityScoreGaps(t *testing.T, gaps []researchmodels.Gap, changeSpec func(spec *designmodels.WorkflowSpec), changeEvidence func(evidence *design.TraceabilityEvidence)) design.TraceabilityOutcome {
	t.Helper()

	fileStore := storage.NewMemoryFileStore()
	spec := newTraceabilityTestSpec()
	if changeSpec != nil {
		changeSpec(spec)
	}
	traceabilitySaveInputs(t, fileStore, traceabilityTwoCriteriaIntent(), spec)
	traceabilitySaveGaps(t, fileStore, gaps)
	evidence := traceabilityPassingEvidence()
	if changeEvidence != nil {
		changeEvidence(&evidence)
	}
	service := newTraceabilityTestService(t, fileStore)

	outcome, err := service.ScoreMatrix(context.Background(), evidence)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	return outcome
}

// traceabilityCheckGapCheck compares one gap check field by field; NodeIDs are compared as a joined list so that
// nil and empty both mean "no node".
func traceabilityCheckGapCheck(t *testing.T, got design.GapCheck, want design.GapCheck) {
	t.Helper()

	if got.GapID != want.GapID || got.Status != want.Status || got.Note != want.Note {
		t.Errorf("expected gap check %s %q %q, got %s %q %q", want.GapID, want.Status, want.Note, got.GapID, got.Status, got.Note)
	}
	if strings.Join(got.NodeIDs, ", ") != strings.Join(want.NodeIDs, ", ") {
		t.Errorf("expected implementing nodes %v, got %v", want.NodeIDs, got.NodeIDs)
	}
}

// traceabilityExpectedGapNotes is the layer notes a single gap check gives: its note, or none when it is empty.
func traceabilityExpectedGapNotes(gapCheck design.GapCheck) []string {
	if gapCheck.Note == "" {
		return []string{}
	}
	return []string{gapCheck.Note}
}

// T12 (R08, R09, R10, E13–E16, E29 of the edge list): an adopted gap passes only when a node cites one of its claims,
// has a verify block and its node test passes; otherwise the gap, and so the layer, fails with the §4.4 note.
func TestScoreMatrixFailsL4ForAnAdoptedGapWithoutAnImplementingTestedNode(t *testing.T) {
	testCases := []struct {
		name           string
		claimIDs       []string
		changeSpec     func(spec *designmodels.WorkflowSpec)
		changeEvidence func(evidence *design.TraceabilityEvidence)
		wantGapCheck   design.GapCheck
		wantLayer      sharedmodels.CheckStatus
	}{
		{
			name:         "E16 implemented by publish whose node test passes",
			claimIDs:     []string{"C7"},
			wantGapCheck: design.GapCheck{GapID: "G1", Status: sharedmodels.CheckStatusPass, NodeIDs: []string{"publish"}},
			wantLayer:    sharedmodels.CheckStatusPass,
		},
		{
			name:     "E13 C12 is not C1",
			claimIDs: []string{"C1"},
			changeSpec: func(spec *designmodels.WorkflowSpec) {
				spec.Nodes[1].Rules = []string{"respect research://claims/C12 limits"}
			},
			wantGapCheck: design.GapCheck{
				GapID: "G1", Status: sharedmodels.CheckStatusFail,
				Note: "adopted gap G1 is not implemented: no node cites research://claims/C1 (C1)",
			},
			wantLayer: sharedmodels.CheckStatusFail,
		},
		{
			name:     "E14 cites no claim",
			claimIDs: []string{},
			wantGapCheck: design.GapCheck{
				GapID: "G1", Status: sharedmodels.CheckStatusFail,
				Note: "adopted gap G1 cites no claim, so no node can be traced to it",
			},
			wantLayer: sharedmodels.CheckStatusFail,
		},
		{
			name:       "E15 implemented only by a node with an empty verify block",
			claimIDs:   []string{"C3"},
			changeSpec: func(spec *designmodels.WorkflowSpec) { spec.Nodes[3].RateLimit = "research://claims/C3" },
			wantGapCheck: design.GapCheck{
				GapID: "G1", Status: sharedmodels.CheckStatusFail, NodeIDs: []string{"notify"},
				Note: "adopted gap G1 is implemented by notify but no test exercises it",
			},
			wantLayer: sharedmodels.CheckStatusFail,
		},
		{
			name:     "implementing node test fails",
			claimIDs: []string{"C7"},
			changeEvidence: func(evidence *design.TraceabilityEvidence) {
				traceabilitySetNodeTestStatus(evidence, "publish", sharedmodels.CheckStatusFail)
			},
			wantGapCheck: design.GapCheck{
				GapID: "G1", Status: sharedmodels.CheckStatusFail, NodeIDs: []string{"publish"},
				Note: "adopted gap G1: the node tests of publish are fail",
			},
			wantLayer: sharedmodels.CheckStatusFail,
		},
		{
			name:     "several claims and none implemented shows the first claim",
			claimIDs: []string{"C5", "C6"},
			wantGapCheck: design.GapCheck{
				GapID: "G1", Status: sharedmodels.CheckStatusFail,
				Note: "adopted gap G1 is not implemented: no node cites research://claims/C5 (C5, C6)",
			},
			wantLayer: sharedmodels.CheckStatusFail,
		},
		{
			name:     "a node citing two claims of the gap is listed once, in spec order",
			claimIDs: []string{"C7", "C8"},
			changeSpec: func(spec *designmodels.WorkflowSpec) {
				spec.Nodes[1].Rules = []string{"tone rule from research://claims/C8"}
				spec.Nodes[2].Rules = []string{"see research://claims/C8"}
			},
			wantGapCheck: design.GapCheck{GapID: "G1", Status: sharedmodels.CheckStatusPass, NodeIDs: []string{"draft", "publish"}},
			wantLayer:    sharedmodels.CheckStatusPass,
		},
		{
			name:     "several implementing nodes with one failing test",
			claimIDs: []string{"C7", "C8"},
			changeSpec: func(spec *designmodels.WorkflowSpec) {
				spec.Nodes[1].Rules = []string{"tone rule from research://claims/C8"}
			},
			changeEvidence: func(evidence *design.TraceabilityEvidence) {
				traceabilitySetNodeTestStatus(evidence, "publish", sharedmodels.CheckStatusFail)
			},
			wantGapCheck: design.GapCheck{
				GapID: "G1", Status: sharedmodels.CheckStatusFail, NodeIDs: []string{"draft", "publish"},
				Note: "adopted gap G1: the node tests of draft, publish are fail",
			},
			wantLayer: sharedmodels.CheckStatusFail,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			gaps := []researchmodels.Gap{traceabilityAdoptedGap(testCase.claimIDs)}

			outcome := traceabilityScoreGaps(t, gaps, testCase.changeSpec, testCase.changeEvidence)

			if len(outcome.GapChecks) != 1 {
				t.Fatalf("expected one gap check, got %+v", outcome.GapChecks)
			}
			traceabilityCheckGapCheck(t, outcome.GapChecks[0], testCase.wantGapCheck)
			if outcome.Layer.Status != testCase.wantLayer {
				t.Errorf("expected the layer %q, got %q", testCase.wantLayer, outcome.Layer.Status)
			}
			wantNotes := traceabilityExpectedGapNotes(testCase.wantGapCheck)
			if len(outcome.Layer.Notes) != len(wantNotes) || (len(wantNotes) > 0 && !reflect.DeepEqual(outcome.Layer.Notes, wantNotes)) {
				t.Errorf("expected layer notes %q, got %q", wantNotes, outcome.Layer.Notes)
			}
		})
	}
}

// T13 (R08, R11, E17, E18, E34 of the edge list): rejected, deferred and unknown decisions give no gap check; a
// pending gap is unknown, so the layer is unknown even when every criterion passes.
func TestScoreMatrixSkipsDecidedGapsAndHoldsPendingGapsAsUnknown(t *testing.T) {
	gaps := []researchmodels.Gap{
		testutil.NewTestGap("G1", researchmodels.GapSeverityShould, researchmodels.GapDecisionRejected),
		testutil.NewTestGap("G2", researchmodels.GapSeverityCould, researchmodels.GapDecisionDeferred),
		testutil.NewTestGap("G3", researchmodels.GapSeverityMust, researchmodels.GapDecisionPending),
		testutil.NewTestGap("G4", researchmodels.GapSeverityMust, ""),
		testutil.NewTestGap("G5", researchmodels.GapSeverityMust, "maybe"),
	}

	outcome := traceabilityScoreGaps(t, gaps, nil, nil)

	if len(outcome.GapChecks) != 1 {
		t.Fatalf("expected only the pending gap to be checked, got %+v", outcome.GapChecks)
	}
	pendingCheck := outcome.GapChecks[0]
	if pendingCheck.GapID != "G3" || pendingCheck.Status != sharedmodels.CheckStatusUnknown || pendingCheck.Note != "gap G3 is still pending a decision" {
		t.Errorf("expected G3 unknown and pending, got %+v", pendingCheck)
	}
	if !reflect.DeepEqual(outcome.Layer.Notes, []string{"gap G3 is still pending a decision"}) {
		t.Errorf("expected the pending note only, got %q", outcome.Layer.Notes)
	}
	for _, criterionID := range []string{"SC1", "SC2"} {
		if result := traceabilityFindResult(t, outcome.Layer, criterionID); result.Status != sharedmodels.CheckStatusPass {
			t.Errorf("expected %s pass, got %+v", criterionID, result)
		}
	}
	if outcome.Layer.Status != sharedmodels.CheckStatusUnknown {
		t.Errorf("expected the layer unknown with a pending gap, got %q", outcome.Layer.Status)
	}
}

// T14 (R12, R14, R16, E19, E20, E21): a missing gap list is a warn note placed before the orphan notes; a corrupt or
// newer gap list comes back unchanged and any other read error becomes ErrLoadingResearch; nothing is saved then.
func TestScoreMatrixHandlesMissingAndUnreadableGapLists(t *testing.T) {
	t.Run("E19 missing gap list", func(t *testing.T) {
		fileStore := storage.NewMemoryFileStore()
		spec := newTraceabilityTestSpec()
		spec.Nodes[2].Covers = []string{"SC1", "SC9"}
		traceabilitySaveInputs(t, fileStore, traceabilityTwoCriteriaIntent(), spec)
		service := newTraceabilityTestService(t, fileStore)

		outcome, err := service.ScoreMatrix(context.Background(), traceabilityPassingEvidence())

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if len(outcome.GapChecks) != 0 {
			t.Errorf("expected no gap checks, got %+v", outcome.GapChecks)
		}
		expectedNotes := []string{
			"research/gaps.json is missing, so adopted gaps were not re-checked",
			"node publish covers SC9, which the intent does not define",
		}
		if !reflect.DeepEqual(outcome.Layer.Notes, expectedNotes) {
			t.Errorf("expected notes %q, got %q", expectedNotes, outcome.Layer.Notes)
		}
		if outcome.Layer.Status != sharedmodels.CheckStatusWarn {
			t.Errorf("expected the layer warn, got %q", outcome.Layer.Status)
		}
	})

	errorCases := []struct {
		name        string
		gapFileData string
		unreadable  bool
		checkError  func(t *testing.T, err error)
	}{
		{
			name:        "E20 corrupt gap list",
			gapFileData: `{bad`,
			checkError: func(t *testing.T, err error) {
				t.Helper()

				var corruptError *researcherrors.ErrResearchFileCorrupt
				if !errors.As(err, &corruptError) {
					t.Fatalf("expected ErrResearchFileCorrupt, got %v", err)
				}
			},
		},
		{
			name:        "E20 newer gap list",
			gapFileData: `{"schema_version": 2, "gaps": []}`,
			checkError: func(t *testing.T, err error) {
				t.Helper()

				var unsupportedError *researcherrors.ErrUnsupportedResearchVersion
				if !errors.As(err, &unsupportedError) || unsupportedError.FoundVersion != 2 {
					t.Fatalf("expected ErrUnsupportedResearchVersion for 2, got %v", err)
				}
			},
		},
		{
			name:       "E21 raw read error",
			unreadable: true,
			checkError: func(t *testing.T, err error) {
				t.Helper()

				var loadingError *researcherrors.ErrLoadingResearch
				if !errors.As(err, &loadingError) || loadingError.FileName != researchrepositories.ResearchGapsFile {
					t.Fatalf("expected ErrLoadingResearch naming research/gaps.json, got %v", err)
				}
				if !errors.Is(err, testutil.ErrDiskFull) {
					t.Errorf("expected the store error to be kept, got %v", err)
				}
			},
		},
	}

	for _, testCase := range errorCases {
		t.Run(testCase.name, func(t *testing.T) {
			memoryStore := storage.NewMemoryFileStore()
			traceabilitySaveInputs(t, memoryStore, traceabilityTwoCriteriaIntent(), newTraceabilityTestSpec())
			var fileStore storage.FileStore = memoryStore
			if testCase.unreadable {
				fileStore = traceabilityGapsUnreadableFileStore{MemoryFileStore: memoryStore}
			} else if err := memoryStore.WriteFile(researchrepositories.ResearchGapsFile, []byte(testCase.gapFileData)); err != nil {
				t.Fatalf("could not write the gap list: %v", err)
			}
			service := newTraceabilityTestService(t, fileStore)

			_, err := service.ScoreMatrix(context.Background(), traceabilityPassingEvidence())

			testCase.checkError(t, err)
			if !testCase.unreadable {
				var loadingError *researcherrors.ErrLoadingResearch
				if errors.As(err, &loadingError) {
					t.Errorf("expected the S06 error unchanged, not wrapped in ErrLoadingResearch: %v", err)
				}
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
				t.Errorf("expected exit code 1, got %d", sharederrors.ExitCodeFor(err))
			}
			if exists, _ := memoryStore.FileExists(designrepositories.TraceabilityFile); exists {
				t.Error("expected traceability.json not to be written")
			}
		})
	}
}

// T24 (R09, E27, E28, E30 of the edge list): a rule cites a claim when research://claims/<id> is not followed by a
// letter or digit (case-sensitive, any occurrence); rate_limit must equal the reference exactly.
func TestScoreMatrixMatchesClaimReferencesOnlyAtTheEndOfTheClaimID(t *testing.T) {
	testCases := []struct {
		name            string
		rule            string
		rateLimit       string
		wantImplemented bool
	}{
		{name: "rule ends with the reference", rule: "limit posts per research://claims/C1", wantImplemented: true},
		{name: "rule reference followed by a full stop", rule: "see research://claims/C1.", wantImplemented: true},
		{name: "rule reference followed by a comma", rule: "research://claims/C1, research://claims/C2", wantImplemented: true},
		{name: "rule reference followed by a space", rule: "research://claims/C1 says so", wantImplemented: true},
		{name: "rule reference followed by a hyphen", rule: "research://claims/C1-x", wantImplemented: true},
		{name: "rule reference followed by an underscore", rule: "research://claims/C1_x", wantImplemented: true},
		{name: "rule reference continues with a digit", rule: "research://claims/C12", wantImplemented: false},
		{name: "rule reference continues with a letter", rule: "research://claims/C1a", wantImplemented: false},
		{name: "rule reference in lower case", rule: "research://claims/c1", wantImplemented: false},
		{name: "a later occurrence matches", rule: "research://claims/C12 and research://claims/C1", wantImplemented: true},
		{name: "rate limit equals the reference", rateLimit: "research://claims/C1", wantImplemented: true},
		{name: "rate limit with a trailing space", rateLimit: "research://claims/C1 ", wantImplemented: false},
		{name: "rate limit with a longer id", rateLimit: "research://claims/C12", wantImplemented: false},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			changeSpec := func(spec *designmodels.WorkflowSpec) {
				if testCase.rule != "" {
					spec.Nodes[1].Rules = []string{testCase.rule}
				}
				spec.Nodes[1].RateLimit = testCase.rateLimit
			}

			outcome := traceabilityScoreGaps(t, []researchmodels.Gap{traceabilityAdoptedGap([]string{"C1"})}, changeSpec, nil)

			if len(outcome.GapChecks) != 1 {
				t.Fatalf("expected one gap check, got %+v", outcome.GapChecks)
			}
			gapCheck := outcome.GapChecks[0]
			implemented := reflect.DeepEqual(gapCheck.NodeIDs, []string{"draft"}) && gapCheck.Status == sharedmodels.CheckStatusPass
			if implemented != testCase.wantImplemented {
				t.Errorf("expected implemented by draft %v, got %+v", testCase.wantImplemented, gapCheck)
			}
			if !testCase.wantImplemented && gapCheck.Note != "adopted gap G1 is not implemented: no node cites research://claims/C1 (C1)" {
				t.Errorf("expected the not-implemented note, got %q", gapCheck.Note)
			}
		})
	}
}

// T25 (R05, R10, E33 of the edge list): when the implementing node's test gave no clear verdict the gap takes that
// status (missing, skipped and unknown are unknown) with the §4.4 node-tests note.
func TestScoreMatrixHoldsAnAdoptedGapToItsNodeTestStatus(t *testing.T) {
	testCases := []struct {
		name           string
		changeEvidence func(evidence *design.TraceabilityEvidence)
		wantStatus     sharedmodels.CheckStatus
	}{
		{
			name:           "no node tests at all",
			changeEvidence: func(evidence *design.TraceabilityEvidence) { evidence.NodeTests = nil },
			wantStatus:     sharedmodels.CheckStatusUnknown,
		},
		{
			name: "node test skipped",
			changeEvidence: func(evidence *design.TraceabilityEvidence) {
				traceabilitySetNodeTestStatus(evidence, "publish", sharedmodels.CheckStatusSkipped)
			},
			wantStatus: sharedmodels.CheckStatusUnknown,
		},
		{
			name: "node missing from the results",
			changeEvidence: func(evidence *design.TraceabilityEvidence) {
				evidence.NodeTests.Nodes = []verifymodels.NodeResult{{ID: "draft", Status: sharedmodels.CheckStatusPass}}
			},
			wantStatus: sharedmodels.CheckStatusUnknown,
		},
		{
			name: "node test unknown",
			changeEvidence: func(evidence *design.TraceabilityEvidence) {
				traceabilitySetNodeTestStatus(evidence, "publish", sharedmodels.CheckStatusUnknown)
			},
			wantStatus: sharedmodels.CheckStatusUnknown,
		},
		{
			name: "node test could not run",
			changeEvidence: func(evidence *design.TraceabilityEvidence) {
				traceabilitySetNodeTestStatus(evidence, "publish", sharedmodels.CheckStatusErrorInfra)
			},
			wantStatus: sharedmodels.CheckStatusErrorInfra,
		},
		{
			name: "node test passed with warnings",
			changeEvidence: func(evidence *design.TraceabilityEvidence) {
				traceabilitySetNodeTestStatus(evidence, "publish", sharedmodels.CheckStatusWarn)
			},
			wantStatus: sharedmodels.CheckStatusWarn,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			gaps := []researchmodels.Gap{traceabilityAdoptedGap([]string{"C7"})}

			outcome := traceabilityScoreGaps(t, gaps, nil, testCase.changeEvidence)

			if len(outcome.GapChecks) != 1 {
				t.Fatalf("expected one gap check, got %+v", outcome.GapChecks)
			}
			traceabilityCheckGapCheck(t, outcome.GapChecks[0], design.GapCheck{
				GapID: "G1", Status: testCase.wantStatus, NodeIDs: []string{"publish"},
				Note: "adopted gap G1: the node tests of publish are " + string(testCase.wantStatus),
			})
			if outcome.Layer.Status == sharedmodels.CheckStatusPass {
				t.Errorf("expected the layer never to pass, got pass")
			}
		})
	}
}
