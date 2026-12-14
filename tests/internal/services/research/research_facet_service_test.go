package research_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	research "harness_cli/internal/services/research"

	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/apperrors/researcherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/testutil"
)

// researchFacetRunIDPattern is the run id contract for the fixed clock: run-<UTC yyyymmddThhmmss>-<6 hex>.
var researchFacetRunIDPattern = regexp.MustCompile(`^run-20261128T090000-[0-9a-f]{6}$`)

// researchFacetRequireNoResearchFileTouched fails when any path under research/ was read or written.
func researchFacetRequireNoResearchFileTouched(t *testing.T, touchedPaths []string) {
	t.Helper()
	for _, touchedPath := range touchedPaths {
		if strings.HasPrefix(touchedPath, "research") {
			t.Errorf("expected no research file to be touched, but %q was", touchedPath)
		}
	}
}

// T04
func TestRunFacetsWithUnsignedIntentReturnsNotSigned(t *testing.T) {
	testCases := []struct {
		name           string
		intent         func() *intakemodels.IntentContract
		hash           string
		gates          []sharedmodels.GateRecord
		expectedReason string
	}{
		{
			name:           "nil intent",
			intent:         func() *intakemodels.IntentContract { return nil },
			hash:           researchFacetTestHash,
			gates:          researchFacetApprovedGates(),
			expectedReason: "no intent",
		},
		{
			name: "intent without a signature",
			intent: func() *intakemodels.IntentContract {
				intent := researchFacetSignedIntent()
				intent.Signature = nil
				return intent
			},
			hash:           researchFacetTestHash,
			gates:          researchFacetApprovedGates(),
			expectedReason: "intent has no signature",
		},
		{
			name: "signature with a blank content hash",
			intent: func() *intakemodels.IntentContract {
				intent := researchFacetSignedIntent()
				intent.Signature.ContentHash = "   "
				return intent
			},
			hash:           researchFacetTestHash,
			gates:          researchFacetApprovedGates(),
			expectedReason: "signature has no content hash",
		},
		{
			name:           "intent edited after signing",
			intent:         researchFacetSignedIntent,
			hash:           researchFacetTestOtherHash,
			gates:          researchFacetApprovedGates(),
			expectedReason: "intent changed after it was signed",
		},
		{
			name:           "no intent_signed gate at all",
			intent:         researchFacetSignedIntent,
			hash:           researchFacetTestHash,
			gates:          []sharedmodels.GateRecord{},
			expectedReason: "gate intent_signed is not approved",
		},
		{
			name:   "latest intent_signed decision is rejected after an older approval",
			intent: researchFacetSignedIntent,
			hash:   researchFacetTestHash,
			gates: []sharedmodels.GateRecord{
				researchFacetGate(sharedmodels.GateIntentSigned, sharedmodels.GateDecisionApproved),
				researchFacetGate(sharedmodels.GateIntentSigned, sharedmodels.GateDecisionRejected),
			},
			expectedReason: "gate intent_signed is not approved",
		},
		{
			name:           "only another gate is approved",
			intent:         researchFacetSignedIntent,
			hash:           researchFacetTestHash,
			gates:          []sharedmodels.GateRecord{researchFacetGate(sharedmodels.GateGapsAcknowledged, sharedmodels.GateDecisionApproved)},
			expectedReason: "gate intent_signed is not approved",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newResearchFacetTestFixture()
			touchedPaths := []string{}
			fixture.fileStore = facetTouchRecordingStore{FileStore: fixture.memoryStore, touchedPaths: &touchedPaths}
			fixture.intentService.hash = testCase.hash
			fixture.phase.gates = testCase.gates

			claims, err := fixture.service().RunFacets(context.Background(), testCase.intent())

			researchFacetRequireNotSigned(t, err, testCase.expectedReason)
			if claims != nil {
				t.Errorf("expected no claims, got %v", claims)
			}
			if fixture.core.totalCalls() != 0 {
				t.Errorf("expected no agent call, got %d", fixture.core.totalCalls())
			}
			researchFacetRequireNoResearchFileTouched(t, touchedPaths)
		})
	}
}

// T27
func TestRunFacetsUsesTheLatestIntentSignedGateDecision(t *testing.T) {
	fixture := newResearchFacetTestFixture()
	fixture.phase.gates = []sharedmodels.GateRecord{
		researchFacetGate(sharedmodels.GateIntentSigned, sharedmodels.GateDecisionRejected),
		researchFacetGate(sharedmodels.GateGapsAcknowledged, sharedmodels.GateDecisionRejected),
		researchFacetGate(sharedmodels.GateIntentSigned, sharedmodels.GateDecisionApproved),
	}

	claims, err := fixture.runFacets()

	if err != nil {
		t.Fatalf("expected the later approval to count, got %v", err)
	}
	if len(claims) != 12 {
		t.Errorf("expected 12 claims, got %d", len(claims))
	}
}

// T28
func TestRunFacetsReturnsLookupErrorsBeforeTouchingResearchFiles(t *testing.T) {
	stateError := sharederrors.NewErrProjectNotFound(".forge")
	hashError := errors.New("intent cannot be hashed")
	testCases := []struct {
		name          string
		arrange       func(fixture *researchFacetTestFixture)
		expectedError error
	}{
		{
			name:          "project state cannot be read",
			arrange:       func(fixture *researchFacetTestFixture) { fixture.phase.err = stateError },
			expectedError: stateError,
		},
		{
			name:          "intent hash cannot be computed",
			arrange:       func(fixture *researchFacetTestFixture) { fixture.intentService.err = hashError },
			expectedError: hashError,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newResearchFacetTestFixture()
			touchedPaths := []string{}
			fixture.fileStore = facetTouchRecordingStore{FileStore: fixture.memoryStore, touchedPaths: &touchedPaths}
			testCase.arrange(fixture)

			_, err := fixture.runFacets()

			if !errors.Is(err, testCase.expectedError) {
				t.Fatalf("expected the lookup error unchanged, got %v", err)
			}
			if err.Error() != testCase.expectedError.Error() {
				t.Errorf("expected message %q, got %q", testCase.expectedError.Error(), err.Error())
			}
			if fixture.core.totalCalls() != 0 {
				t.Errorf("expected no agent call, got %d", fixture.core.totalCalls())
			}
			researchFacetRequireNoResearchFileTouched(t, touchedPaths)
		})
	}
}

// T05
func TestRunFacetsWithUnsafeProfileRunsNothing(t *testing.T) {
	testCases := []struct {
		name            string
		arrange         func(fixture *researchFacetTestFixture)
		expectedProblem string // "" means any non-empty problem
	}{
		{
			name: "allowed tools lack WebSearch",
			arrange: func(fixture *researchFacetTestFixture) {
				fixture.profiles.profile.AllowedTools = []string{"WebFetch", "Read"}
			},
			expectedProblem: "allowed tools must include WebSearch",
		},
		{
			name: "allowed tools lack WebFetch",
			arrange: func(fixture *researchFacetTestFixture) {
				fixture.profiles.profile.AllowedTools = []string{"WebSearch", "Read", "Write"}
			},
			expectedProblem: "allowed tools must include WebFetch",
		},
		{
			name: "allowlist entry outside the research folder",
			arrange: func(fixture *researchFacetTestFixture) {
				fixture.profiles.profile.WriteAllowlist = []string{researchFacetTestAllowlistEntry, "src/**"}
			},
			expectedProblem: `write allowlist entry "src/**" is outside .forge/research/`,
		},
		{
			name: "allowlist entry climbing out with dot-dot",
			arrange: func(fixture *researchFacetTestFixture) {
				fixture.profiles.profile.WriteAllowlist = []string{".forge/research/../../src/**"}
			},
		},
		{
			name: "allowlist entry with a look-alike folder name",
			arrange: func(fixture *researchFacetTestFixture) {
				fixture.profiles.profile.WriteAllowlist = []string{".forge/researchX/**"}
			},
			expectedProblem: `write allowlist entry ".forge/researchX/**" is outside .forge/research/`,
		},
		{
			name: "allowlist entry without the trailing slash",
			arrange: func(fixture *researchFacetTestFixture) {
				fixture.profiles.profile.WriteAllowlist = []string{".forge/research"}
			},
			expectedProblem: `write allowlist entry ".forge/research" is outside .forge/research/`,
		},
		{
			name: "profile budget 0 and no settings budget",
			arrange: func(fixture *researchFacetTestFixture) {
				fixture.profiles.profile.TokenBudget = 0
			},
		},
		{
			name: "negative settings budget",
			arrange: func(fixture *researchFacetTestFixture) {
				fixture.settings.FacetTokenBudget = -1
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newResearchFacetTestFixture()
			touchedPaths := []string{}
			fixture.fileStore = facetTouchRecordingStore{FileStore: fixture.memoryStore, touchedPaths: &touchedPaths}
			testCase.arrange(fixture)

			_, err := fixture.runFacets()

			problem := researchFacetRequireProfileUnsafe(t, err)
			if testCase.expectedProblem != "" && problem != testCase.expectedProblem {
				t.Errorf("expected problem %q, got %q", testCase.expectedProblem, problem)
			}
			if strings.TrimSpace(problem) == "" {
				t.Error("expected the problem to be named")
			}
			if !strings.Contains(err.Error(), "the researcher profile cannot be used for research: ") {
				t.Errorf("unexpected message %q", err.Error())
			}
			if fixture.core.totalCalls() != 0 {
				t.Errorf("expected no agent call, got %d", fixture.core.totalCalls())
			}
			researchFacetRequireNoResearchFileTouched(t, touchedPaths)
		})
	}
}

// T44
func TestRunFacetsPassesProfileErrorsThroughUnchanged(t *testing.T) {
	profileError := sharederrors.NewErrProfileNotFound(sharedmodels.ProfileResearcher)
	promptError := sharederrors.NewErrLoadingSystemPrompt(sharedmodels.ProfileResearcher, "researcher.md", testutil.ErrDiskFull)
	testCases := []struct {
		name          string
		arrange       func(fixture *researchFacetTestFixture)
		expectedError error
	}{
		{name: "profile cannot be loaded", arrange: func(fixture *researchFacetTestFixture) { fixture.profiles.profileErr = profileError }, expectedError: profileError},
		{name: "system prompt cannot be loaded", arrange: func(fixture *researchFacetTestFixture) { fixture.profiles.promptErr = promptError }, expectedError: promptError},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newResearchFacetTestFixture()
			testCase.arrange(fixture)

			_, err := fixture.runFacets()

			if !errors.Is(err, testCase.expectedError) || err.Error() != testCase.expectedError.Error() {
				t.Fatalf("expected the S08 error unchanged, got %v", err)
			}
			if fixture.core.totalCalls() != 0 {
				t.Errorf("expected no agent call, got %d", fixture.core.totalCalls())
			}
			if researchFacetFileExists(t, fixture.memoryStore, researchFacetProgressPath) {
				t.Error("expected no facets.json")
			}
		})
	}
}

// T06
func TestRunFacetsRunsSixFacetsWithResearcherSettings(t *testing.T) {
	testCases := []struct {
		name           string
		settingsBudget int
		expectedBudget int
	}{
		{name: "profile budget when settings say 0", settingsBudget: 0, expectedBudget: researchFacetTestTokenBudget},
		{name: "settings budget wins when set", settingsBudget: 5000, expectedBudget: 5000},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newResearchFacetTestFixture()
			fixture.settings.FacetCallTimeout = 0
			fixture.settings.FacetTokenBudget = testCase.settingsBudget

			_, err := fixture.runFacets()

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if strings.Join(fixture.profiles.requestedNames, ",") != sharedmodels.ProfileResearcher {
				t.Errorf("expected one GetProfile(researcher), got %v", fixture.profiles.requestedNames)
			}
			seenRunIDs := map[string]bool{}
			for index, facet := range researchFacetTestOrder() {
				if fixture.core.calls[index] != 1 {
					t.Fatalf("expected one run for %s, got %d", facet, fixture.core.calls[index])
				}
				request := fixture.core.requests[index]
				researchFacetRequireRequestSettings(t, facet, request, testCase.expectedBudget)
				if seenRunIDs[request.RunID] {
					t.Errorf("run id %q is used twice", request.RunID)
				}
				seenRunIDs[request.RunID] = true
				if !fixture.core.hadDeadline[index] {
					t.Errorf("expected %s to run with a deadline", facet)
				}
				timeLeft := fixture.core.timeLeftAtStart[index]
				if timeLeft > 20*time.Minute || timeLeft < 19*time.Minute {
					t.Errorf("expected %s to get about 20 minutes, got %v", facet, timeLeft)
				}
			}
		})
	}
}

// researchFacetRequireRequestSettings checks every field of one facet request that comes from the profile and settings.
func researchFacetRequireRequestSettings(t *testing.T, facet string, request coreadapters.AgentRunRequest, expectedBudget int) {
	t.Helper()
	if request.ProfileName != sharedmodels.ProfileResearcher {
		t.Errorf("%s: expected profile researcher, got %q", facet, request.ProfileName)
	}
	if request.Model != researchFacetTestModel {
		t.Errorf("%s: expected model %q, got %q", facet, researchFacetTestModel, request.Model)
	}
	if request.SystemPrompt != researchFacetTestSystemPrompt {
		t.Errorf("%s: expected the researcher system prompt, got %q", facet, request.SystemPrompt)
	}
	expectedTools := []string{"WebSearch", "WebFetch", "Read", "Glob", "Grep"}
	if !reflect.DeepEqual(request.AllowedTools, expectedTools) {
		t.Errorf("%s: expected tools %v, got %v", facet, expectedTools, request.AllowedTools)
	}
	if !reflect.DeepEqual(request.WriteAllowlist, []string{researchFacetTestAllowlistEntry}) {
		t.Errorf("%s: expected allowlist [%s], got %v", facet, researchFacetTestAllowlistEntry, request.WriteAllowlist)
	}
	if request.MaxTurns != researchFacetTestMaxTurns {
		t.Errorf("%s: expected max turns %d, got %d", facet, researchFacetTestMaxTurns, request.MaxTurns)
	}
	if request.TokenBudget != expectedBudget {
		t.Errorf("%s: expected token budget %d, got %d", facet, expectedBudget, request.TokenBudget)
	}
	if !bytes.Equal(request.OutputSchemaJSON, assets.FacetClaimsSchemaJSON) {
		t.Errorf("%s: expected the embedded facet claims schema as output schema", facet)
	}
	if !researchFacetRunIDPattern.MatchString(request.RunID) {
		t.Errorf("%s: run id %q does not match %s", facet, request.RunID, researchFacetRunIDPattern)
	}
	if request.WorkingDirectory != researchFacetTestWorkingDirectory {
		t.Errorf("%s: expected working directory %q, got %q", facet, researchFacetTestWorkingDirectory, request.WorkingDirectory)
	}
	if request.ResumeSessionID != "" {
		t.Errorf("%s: expected a fresh session, got resume %q", facet, request.ResumeSessionID)
	}
}

// T29
func TestRunFacetsWithNegativeCallTimeoutUsesTheDefault(t *testing.T) {
	fixture := newResearchFacetTestFixture()
	fixture.settings.FacetCallTimeout = -time.Second

	_, err := fixture.runFacets()

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	for index, facet := range researchFacetTestOrder() {
		timeLeft := fixture.core.timeLeftAtStart[index]
		if !fixture.core.hadDeadline[index] || timeLeft < 19*time.Minute || timeLeft > 20*time.Minute {
			t.Errorf("expected %s to get the 20 minute default, got %v", facet, timeLeft)
		}
	}
}

// T08
func TestRunFacetsAppendsUnverifiedClaimsInFacetOrder(t *testing.T) {
	fixture := newResearchFacetTestFixture()

	claims, err := fixture.runFacets()

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if !reflect.DeepEqual(researchFacetClaimIDs(claims), researchFacetClaimIDRange(1, 12)) {
		t.Fatalf("expected ids C1…C12, got %v", researchFacetClaimIDs(claims))
	}
	for index, claim := range claims {
		expectedFacet := researchFacetTestOrder()[index/2]
		expected := researchFacetStagedClaims(expectedFacet, 2)[index%2]
		expected.ID = claim.ID
		if !reflect.DeepEqual(claim, expected) {
			t.Errorf("claim %d:\nexpected %+v\ngot      %+v", index, expected, claim)
		}
	}
	if fileClaims := researchFacetClaimsInFile(t, fixture.memoryStore); !reflect.DeepEqual(fileClaims, claims) {
		t.Errorf("expected the returned claims to equal claims.jsonl\nfile:     %+v\nreturned: %+v", fileClaims, claims)
	}
	progress := researchFacetRequireProgress(t, fixture.memoryStore)
	if progress.SchemaVersion != 1 || progress.IntentHash != researchFacetTestHash {
		t.Errorf("unexpected progress header: version %d, hash %q", progress.SchemaVersion, progress.IntentHash)
	}
	for index, facet := range researchFacetTestOrder() {
		record := researchFacetRecord(t, progress, facet)
		expectedIDs := researchFacetClaimIDRange(2*index+1, 2*index+2)
		if record.Status != researchmodels.FacetStatusAppended || record.ClaimCount != 2 || !reflect.DeepEqual(record.PlannedClaimIDs, expectedIDs) {
			t.Errorf("%s: expected appended with 2 claims %v, got %+v", facet, expectedIDs, record)
		}
		if record.Attempts != 1 || record.SessionID != "session-"+facet {
			t.Errorf("%s: expected attempt 1 in session-%s, got %+v", facet, facet, record)
		}
		if !researchFacetFileExists(t, fixture.memoryStore, researchFacetOutputPath(facet)) {
			t.Errorf("expected the staged output of %s to be kept", facet)
		}
	}
}

// T09
func TestRunFacetsContinuesClaimIDsAfterExistingClaims(t *testing.T) {
	fixture := newResearchFacetTestFixture()
	existingClaims := []researchmodels.Claim{}
	for _, identifier := range researchFacetClaimIDRange(1, 14) {
		existingClaims = append(existingClaims, testutil.NewTestClaim(identifier, researchmodels.ClaimFacetPlatform, researchmodels.ClaimLevelMust))
	}
	researchFacetSeedClaims(t, fixture, existingClaims)

	claims, err := fixture.runFacets()

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if !reflect.DeepEqual(researchFacetClaimIDs(claims), researchFacetClaimIDRange(15, 26)) {
		t.Errorf("expected this run's ids C15…C26, got %v", researchFacetClaimIDs(claims))
	}
	if fileIDs := researchFacetClaimIDs(researchFacetClaimsInFile(t, fixture.memoryStore)); !reflect.DeepEqual(fileIDs, researchFacetClaimIDRange(1, 26)) {
		t.Errorf("expected C1…C26 in the file, got %v", fileIDs)
	}
}

// researchFacetSeedClaims appends claims to claims.jsonl through the real S06 repository.
func researchFacetSeedClaims(t *testing.T, fixture *researchFacetTestFixture, claims []researchmodels.Claim) {
	t.Helper()
	if err := fixture.repositoryForSeeding().AppendClaims(claims); err != nil {
		t.Fatalf("seed claims failed: %v", err)
	}
}

// T35
func TestRunFacetsNumbersClaimsAfterTheHighestValidClaimID(t *testing.T) {
	testCases := []struct {
		name            string
		existingLines   string
		expectedFirstID string
	}{
		{
			name:            "gaps, foreign ids, C0, letters and an id too large for an int",
			existingLines:   `{"id":"C3"}` + "\n" + `{"id":"X7"}` + "\n" + `{"id":"C0"}` + "\n" + `{"id":"C10"}` + "\n" + `{"id":"Cabc"}` + "\n" + `{"id":"C99999999999999999999"}` + "\n",
			expectedFirstID: "C11",
		},
		{
			name:            "a large id that still fits",
			existingLines:   `{"id":"C99999999999"}` + "\n",
			expectedFirstID: "C100000000000",
		},
		{
			name:            "an empty claims file",
			existingLines:   "",
			expectedFirstID: "C1",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newResearchFacetTestFixture()
			if err := fixture.memoryStore.WriteFile(researchFacetClaimsPath, []byte(testCase.existingLines)); err != nil {
				t.Fatalf("seed claims failed: %v", err)
			}

			claims, err := fixture.runFacets()

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if len(claims) != 12 || claims[0].ID != testCase.expectedFirstID {
				t.Errorf("expected 12 claims starting at %s, got %v", testCase.expectedFirstID, researchFacetClaimIDs(claims))
			}
		})
	}
}

// T11
func TestRunFacetsOneFailedFacetKeepsTheOthers(t *testing.T) {
	longAdapterError := strings.Repeat("é", 250)
	testCases := []struct {
		name             string
		answers          map[string]facetFakeAnswer
		callTimeout      time.Duration
		expectedFailed   []string
		expectedCodes    []string
		expectedReasons  []string
		expectedMessage  string
		expectedNotFound []string
	}{
		{
			name:            "adapter error",
			answers:         map[string]facetFakeAnswer{researchmodels.ClaimFacetPlatform: {err: errors.New("connection reset")}},
			expectedFailed:  []string{researchmodels.ClaimFacetPlatform},
			expectedCodes:   []string{"adapter_error"},
			expectedReasons: []string{"connection reset"},
		},
		{
			name:            "adapter error longer than 200 runes is cut by runes",
			answers:         map[string]facetFakeAnswer{researchmodels.ClaimFacetPlatform: {err: errors.New(longAdapterError)}},
			expectedFailed:  []string{researchmodels.ClaimFacetPlatform},
			expectedCodes:   []string{"adapter_error"},
			expectedReasons: []string{strings.Repeat("é", 200)},
		},
		{
			name:            "max turns",
			answers:         map[string]facetFakeAnswer{researchmodels.ClaimFacetPlatform: {stopReason: coreadapters.StopReasonMaxTurns}},
			expectedFailed:  []string{researchmodels.ClaimFacetPlatform},
			expectedCodes:   []string{"max_turns"},
			expectedReasons: []string{"stopped at max_turns"},
			expectedMessage: "research facets failed: platform (stopped at max_turns); run research again to retry only these facets",
		},
		{
			name:            "budget",
			answers:         map[string]facetFakeAnswer{researchmodels.ClaimFacetPlatform: {stopReason: coreadapters.StopReasonBudget}},
			expectedFailed:  []string{researchmodels.ClaimFacetPlatform},
			expectedCodes:   []string{"budget"},
			expectedReasons: []string{"stopped at budget"},
		},
		{
			name:            "aborted while the parent is live",
			answers:         map[string]facetFakeAnswer{researchmodels.ClaimFacetPlatform: {stopReason: coreadapters.StopReasonAborted}},
			expectedFailed:  []string{researchmodels.ClaimFacetPlatform},
			expectedCodes:   []string{"aborted"},
			expectedReasons: []string{"stopped at aborted"},
		},
		{
			name:            "other error stop",
			answers:         map[string]facetFakeAnswer{researchmodels.ClaimFacetPlatform: {stopReason: coreadapters.StopReasonError}},
			expectedFailed:  []string{researchmodels.ClaimFacetPlatform},
			expectedCodes:   []string{"error"},
			expectedReasons: []string{"stopped at error"},
		},
		{
			name:            "per-facet deadline passes",
			answers:         map[string]facetFakeAnswer{researchmodels.ClaimFacetPlatform: {waitForContextDone: true}},
			callTimeout:     50 * time.Millisecond,
			expectedFailed:  []string{researchmodels.ClaimFacetPlatform},
			expectedCodes:   []string{"timeout"},
			expectedReasons: []string{"no answer within 50ms"},
		},
		{
			name:            "completed without structured output",
			answers:         map[string]facetFakeAnswer{researchmodels.ClaimFacetPlatform: {structuredOutput: ""}},
			expectedFailed:  []string{researchmodels.ClaimFacetPlatform},
			expectedCodes:   []string{"missing_output"},
			expectedReasons: []string{"the run finished without structured output"},
		},
		{
			name:            "structured output is null",
			answers:         map[string]facetFakeAnswer{researchmodels.ClaimFacetPlatform: {structuredOutput: "null"}},
			expectedFailed:  []string{researchmodels.ClaimFacetPlatform},
			expectedCodes:   []string{"missing_output"},
			expectedReasons: []string{"the run finished without structured output"},
		},
		{
			name:            "structured output is only white space",
			answers:         map[string]facetFakeAnswer{researchmodels.ClaimFacetPlatform: {structuredOutput: " \n\t "}},
			expectedFailed:  []string{researchmodels.ClaimFacetPlatform},
			expectedCodes:   []string{"missing_output"},
			expectedReasons: []string{"the run finished without structured output"},
		},
		{
			name: "two failures are named in PRD order",
			answers: map[string]facetFakeAnswer{
				researchmodels.ClaimFacetBenchmarks:   {stopReason: coreadapters.StopReasonMaxTurns},
				researchmodels.ClaimFacetBestPractice: {err: errors.New("upstream 529")},
			},
			expectedFailed:  []string{researchmodels.ClaimFacetBestPractice, researchmodels.ClaimFacetBenchmarks},
			expectedCodes:   []string{"adapter_error", "max_turns"},
			expectedReasons: []string{"upstream 529", "stopped at max_turns"},
			expectedMessage: "research facets failed: best_practice (upstream 529), benchmarks (stopped at max_turns); run research again to retry only these facets",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newResearchFacetTestFixture()
			fixture.core.answers = testCase.answers
			if testCase.callTimeout != 0 {
				fixture.settings.FacetCallTimeout = testCase.callTimeout
			}

			claims, err := fixture.runFacets()

			failedError := researchFacetRequireFacetsFailed(t, err, testCase.expectedFailed)
			if !reflect.DeepEqual(failedError.Reasons, testCase.expectedReasons) {
				t.Errorf("expected reasons %q, got %q", testCase.expectedReasons, failedError.Reasons)
			}
			if testCase.expectedMessage != "" && err.Error() != testCase.expectedMessage {
				t.Errorf("expected message %q, got %q", testCase.expectedMessage, err.Error())
			}
			if claims != nil {
				t.Errorf("expected no claims, got %v", claims)
			}
			researchFacetRequireFailedRecords(t, fixture, testCase.expectedFailed, testCase.expectedCodes, testCase.expectedReasons)
			if researchFacetFileExists(t, fixture.memoryStore, researchFacetClaimsPath) {
				t.Error("expected no claim to be appended")
			}
		})
	}
}

// researchFacetRequireFailedRecords checks facets.json: the named facets failed with their code and reason, the rest staged.
func researchFacetRequireFailedRecords(t *testing.T, fixture *researchFacetTestFixture, failedFacets []string, codes []string, reasons []string) {
	t.Helper()
	progress := researchFacetRequireProgress(t, fixture.memoryStore)
	failedIndex := map[string]int{}
	for index, facet := range failedFacets {
		failedIndex[facet] = index
	}
	for _, facet := range researchFacetTestOrder() {
		record := researchFacetRecord(t, progress, facet)
		index, failed := failedIndex[facet]
		if !failed {
			researchFacetRequireStatus(t, progress, facet, researchmodels.FacetStatusStaged)
			continue
		}
		if record.Status != researchmodels.FacetStatusFailed || record.FailureCode != codes[index] || record.FailureReason != reasons[index] {
			t.Errorf("%s: expected failed (%s: %q), got %s (%s: %q)", facet, codes[index], reasons[index], record.Status, record.FailureCode, record.FailureReason)
		}
		if !utf8.ValidString(record.FailureReason) {
			t.Errorf("%s: failure reason is not valid UTF-8", facet)
		}
		if record.Attempts != 1 {
			t.Errorf("%s: expected attempt 1, got %d", facet, record.Attempts)
		}
		if researchFacetFileExists(t, fixture.memoryStore, researchFacetOutputPath(facet)) {
			t.Errorf("%s: a failed facet must not have a staged output", facet)
		}
	}
}

// T12
func TestRunFacetsParentCancelStopsEveryFacet(t *testing.T) {
	testCases := []struct {
		name               string
		useParentDeadline  bool
		answeringFacets    []string
		expectedCauseIsDDL bool
	}{
		{name: "Ctrl-C while every facet runs", useParentDeadline: false},
		{
			name:               "parent deadline passes after two facets finished",
			useParentDeadline:  true,
			answeringFacets:    []string{researchmodels.ClaimFacetBestPractice, researchmodels.ClaimFacetPlatform},
			expectedCauseIsDDL: true,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newResearchFacetTestFixture()
			parentContext, cancelParent := context.WithCancel(context.Background())
			if testCase.useParentDeadline {
				parentContext, cancelParent = context.WithTimeout(context.Background(), 200*time.Millisecond)
			}
			defer cancelParent()
			answering := map[string]bool{}
			for _, facet := range testCase.answeringFacets {
				answering[facet] = true
			}
			for _, facet := range researchFacetTestOrder() {
				if answering[facet] {
					continue
				}
				answer := facetFakeAnswer{waitForContextDone: true}
				if !testCase.useParentDeadline && facet == researchmodels.ClaimFacetLegal {
					answer.cancelParent = cancelParent
				}
				fixture.core.answers[facet] = answer
			}

			claims, err := fixture.service().RunFacets(parentContext, researchFacetSignedIntent())

			researchFacetRequireCancelled(t, err)
			expectedCause := context.Canceled
			if testCase.expectedCauseIsDDL {
				expectedCause = context.DeadlineExceeded
			}
			if !errors.Is(err, expectedCause) {
				t.Errorf("expected the cancelled error to wrap %v, got %v", expectedCause, err)
			}
			if !strings.Contains(err.Error(), "research was cancelled; finished facets are kept and the rest run again next time") {
				t.Errorf("unexpected message %q", err.Error())
			}
			if claims != nil {
				t.Errorf("expected no claims, got %v", claims)
			}
			progress := researchFacetRequireProgress(t, fixture.memoryStore)
			for index, facet := range researchFacetTestOrder() {
				if answering[facet] {
					researchFacetRequireStatus(t, progress, facet, researchmodels.FacetStatusStaged)
					continue
				}
				researchFacetRequireStatus(t, progress, facet, researchmodels.FacetStatusPending)
				if fixture.core.calls[index] == 1 && !fixture.core.sawCancelledContext[index] {
					t.Errorf("expected the running %s to see the cancelled context", facet)
				}
			}
			if researchFacetFileExists(t, fixture.memoryStore, researchFacetClaimsPath) {
				t.Error("expected no claims file")
			}
		})
	}
}

// T39
func TestRunFacetsWithAnAlreadyCancelledContextRunsNothing(t *testing.T) {
	fixture := newResearchFacetTestFixture()
	cancelledContext, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := fixture.service().RunFacets(cancelledContext, researchFacetSignedIntent())

	researchFacetRequireCancelled(t, err)
	if fixture.core.totalCalls() != 0 {
		t.Errorf("expected no agent call, got %d", fixture.core.totalCalls())
	}
	if !researchFacetFileExists(t, fixture.memoryStore, researchFacetProgressPath) {
		return
	}
	progress := researchFacetRequireProgress(t, fixture.memoryStore)
	for _, facet := range researchFacetTestOrder() {
		researchFacetRequireStatus(t, progress, facet, researchmodels.FacetStatusPending)
	}
}

// T40
func TestRunFacetsKeepsAFacetThatFinishedAsTheParentWasCancelled(t *testing.T) {
	fixture := newResearchFacetTestFixture()
	parentContext, cancelParent := context.WithCancel(context.Background())
	defer cancelParent()
	fixture.core.answers[researchmodels.ClaimFacetBestPractice] = facetFakeAnswer{
		structuredOutput: researchFacetValidOutput(researchmodels.ClaimFacetBestPractice, 2),
		cancelParent:     cancelParent,
	}
	for _, facet := range researchFacetTestOrder()[1:] {
		fixture.core.answers[facet] = facetFakeAnswer{waitForContextDone: true}
	}

	_, firstError := fixture.service().RunFacets(parentContext, researchFacetSignedIntent())
	progress := researchFacetRequireProgress(t, fixture.memoryStore)
	record := researchFacetRecord(t, progress, researchmodels.ClaimFacetBestPractice)
	fixture.core.answers = map[string]facetFakeAnswer{}
	claims, secondError := fixture.runFacets()

	researchFacetRequireCancelled(t, firstError)
	switch record.Status {
	case researchmodels.FacetStatusStaged:
		output, err := fixture.progressRepositoryForChecks().FindFacetOutput(researchmodels.ClaimFacetBestPractice)
		if err != nil || output.RunID != record.RunID {
			t.Errorf("a staged record needs its staged file with the same run id, got %v, %v", output, err)
		}
	case researchmodels.FacetStatusPending:
	default:
		t.Errorf("expected best_practice staged or pending, got %q", record.Status)
	}
	if secondError != nil {
		t.Fatalf("expected the next run to finish, got %v", secondError)
	}
	if len(claims) != 12 {
		t.Errorf("expected 12 claims after the rerun, got %d", len(claims))
	}
}

// T13
func TestRunFacetsStagedSaveFailureCancelsSiblings(t *testing.T) {
	fixture := newResearchFacetTestFixture()
	fixture.fileStore = facetWriteFailingStore{FileStore: fixture.memoryStore, failPath: researchFacetOutputPath(researchmodels.ClaimFacetLegal)}
	for _, facet := range researchFacetTestOrder() {
		if facet != researchmodels.ClaimFacetLegal {
			fixture.core.answers[facet] = facetFakeAnswer{waitForContextDone: true}
		}
	}

	_, err := fixture.runFacets()

	researchFacetRequireSaving(t, err, researchFacetOutputPath(researchmodels.ClaimFacetLegal))
	if !strings.HasPrefix(err.Error(), "could not save research/facet_outputs/legal.json: ") {
		t.Errorf("unexpected message %q", err.Error())
	}
	progress := researchFacetRequireProgress(t, fixture.memoryStore)
	for index, facet := range researchFacetTestOrder() {
		if facet == researchmodels.ClaimFacetLegal {
			continue
		}
		researchFacetRequireStatus(t, progress, facet, researchmodels.FacetStatusPending)
		if fixture.core.calls[index] == 1 && !fixture.core.sawCancelledContext[index] {
			t.Errorf("expected %s to be stopped by the shared cancel", facet)
		}
	}
	if researchFacetFileExists(t, fixture.memoryStore, researchFacetClaimsPath) {
		t.Error("expected no claims file")
	}
}

// T38
func TestRunFacetsPicksTheErrorInTheStatedOrder(t *testing.T) {
	t.Run("a staged-save failure wins over a failed facet", func(t *testing.T) {
		fixture := newResearchFacetTestFixture()
		fixture.fileStore = facetWriteFailingStore{FileStore: fixture.memoryStore, failPath: researchFacetOutputPath(researchmodels.ClaimFacetLegal)}
		fixture.core.answers[researchmodels.ClaimFacetPlatform] = facetFakeAnswer{stopReason: coreadapters.StopReasonMaxTurns}
		for _, facet := range []string{researchmodels.ClaimFacetBestPractice, researchmodels.ClaimFacetFailureModes, researchmodels.ClaimFacetPriorArt, researchmodels.ClaimFacetBenchmarks} {
			fixture.core.answers[facet] = facetFakeAnswer{waitForContextDone: true}
		}

		_, err := fixture.runFacets()

		researchFacetRequireSaving(t, err, researchFacetOutputPath(researchmodels.ClaimFacetLegal))
	})

	t.Run("a parent cancel wins over a failed facet", func(t *testing.T) {
		fixture := newResearchFacetTestFixture()
		parentContext, cancelParent := context.WithTimeout(context.Background(), 200*time.Millisecond)
		defer cancelParent()
		fixture.core.answers[researchmodels.ClaimFacetPlatform] = facetFakeAnswer{stopReason: coreadapters.StopReasonMaxTurns}
		for _, facet := range []string{researchmodels.ClaimFacetBestPractice, researchmodels.ClaimFacetLegal, researchmodels.ClaimFacetFailureModes, researchmodels.ClaimFacetPriorArt, researchmodels.ClaimFacetBenchmarks} {
			fixture.core.answers[facet] = facetFakeAnswer{waitForContextDone: true}
		}

		_, err := fixture.service().RunFacets(parentContext, researchFacetSignedIntent())

		researchFacetRequireCancelled(t, err)
	})

	t.Run("a sink failure wins over a failed facet", func(t *testing.T) {
		fixture := newResearchFacetTestFixture()
		sinkError := sharederrors.NewErrSavingEvent(testutil.ErrDiskFull)
		fixture.sink.failOnCall = 1
		fixture.sink.failError = sinkError
		fixture.core.answers[researchmodels.ClaimFacetPlatform] = facetFakeAnswer{stopReason: coreadapters.StopReasonMaxTurns, eventCount: 1}

		_, err := fixture.runFacets()

		if !errors.Is(err, sinkError) {
			t.Fatalf("expected the sink error, got %v", err)
		}
	})
}

// T20
func TestRunFacetsForwardsBufferedEventsInFacetOrder(t *testing.T) {
	t.Run("events reach the sink in facet order with the cap", func(t *testing.T) {
		fixture := newResearchFacetTestFixture()
		for _, facet := range researchFacetTestOrder() {
			fixture.core.answers[facet] = facetFakeAnswer{structuredOutput: researchFacetValidOutput(facet, 1), eventCount: 3}
		}
		fixture.core.answers[researchmodels.ClaimFacetLegal] = facetFakeAnswer{structuredOutput: researchFacetValidOutput(researchmodels.ClaimFacetLegal, 1), eventCount: 2500}

		_, err := fixture.runFacets()

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		eventsPerFacet := map[string]int{}
		lastFacetIndex := 0
		for _, event := range fixture.sink.events {
			facet := researchFacetEventFacet(t, event)
			facetIndex := researchFacetTestIndex(facet)
			if facetIndex < lastFacetIndex {
				t.Fatalf("event of %s arrived after a later facet's events", facet)
			}
			lastFacetIndex = facetIndex
			eventsPerFacet[facet]++
		}
		for _, facet := range researchFacetTestOrder() {
			expectedCount := 3
			if facet == researchmodels.ClaimFacetLegal {
				expectedCount = 2000
			}
			if eventsPerFacet[facet] != expectedCount {
				t.Errorf("expected %d events of %s, got %d", expectedCount, facet, eventsPerFacet[facet])
			}
		}
		researchFacetRequireDroppedWarning(t, fixture.logBuffer)
	})

	t.Run("a sink failure is returned unchanged after facets.json is saved", func(t *testing.T) {
		fixture := newResearchFacetTestFixture()
		sinkError := sharederrors.NewErrSavingEvent(testutil.ErrDiskFull)
		fixture.sink.failOnCall = 2
		fixture.sink.failError = sinkError
		fixture.sink.progressStore = fixture.memoryStore
		for _, facet := range researchFacetTestOrder() {
			fixture.core.answers[facet] = facetFakeAnswer{structuredOutput: researchFacetValidOutput(facet, 1), eventCount: 2}
		}

		_, err := fixture.runFacets()

		if !errors.Is(err, sinkError) || err.Error() != sinkError.Error() {
			t.Fatalf("expected the sink error unchanged, got %v", err)
		}
		if fixture.sink.progressAtFailureReadIn != nil || fixture.sink.progressAtFailure == nil {
			t.Fatalf("expected facets.json to exist while forwarding, got %v", fixture.sink.progressAtFailureReadIn)
		}
		for _, facet := range researchFacetTestOrder() {
			researchFacetRequireStatus(t, fixture.sink.progressAtFailure, facet, researchmodels.FacetStatusStaged)
		}
		if researchFacetFileExists(t, fixture.memoryStore, researchFacetClaimsPath) {
			t.Error("expected no claims after a sink failure")
		}
	})
}

// researchFacetEventFacet reads the facet name the fake core put at the start of the event text.
func researchFacetEventFacet(t *testing.T, event eventadapters.Event) string {
	t.Helper()
	var data eventadapters.AssistantTextData
	if err := json.Unmarshal(event.Data, &data); err != nil {
		t.Fatalf("event data is not assistant text: %s", event.Data)
	}
	facet, _, _ := strings.Cut(data.Text, " ")
	return facet
}

// researchFacetRequireDroppedWarning fails unless exactly one Warn "facet events dropped" names legal and 500.
func researchFacetRequireDroppedWarning(t *testing.T, logBuffer *bytes.Buffer) {
	t.Helper()
	lines := researchFacetLogLines(t, logBuffer)
	if count := researchFacetCountLogLines(lines, "WARN", "facet events dropped"); count != 1 {
		t.Fatalf("expected one Warn \"facet events dropped\", got %d", count)
	}
	for _, line := range lines {
		if line["msg"] != "facet events dropped" {
			continue
		}
		text := requireMarshalJSON(t, line)
		if !strings.Contains(string(text), "500") || !strings.Contains(string(text), researchmodels.ClaimFacetLegal) {
			t.Errorf("expected the warning to name legal and 500 dropped events, got %s", text)
		}
	}
}

// T21
func TestRunFacetsWrapsStorageFailures(t *testing.T) {
	testCases := []struct {
		name    string
		arrange func(t *testing.T, fixture *researchFacetTestFixture)
		check   func(t *testing.T, fixture *researchFacetTestFixture, err error)
	}{
		{
			name: "facets.json cannot be read",
			arrange: func(t *testing.T, fixture *researchFacetTestFixture) {
				t.Helper()

				researchFacetSeedProgress(t, fixture.memoryStore, researchFacetPendingProgress())
				fixture.fileStore = facetReadFailingStore{FileStore: fixture.memoryStore, failPath: researchFacetProgressPath}
			},
			check: func(t *testing.T, fixture *researchFacetTestFixture, err error) {
				t.Helper()

				var loadingError *researcherrors.ErrLoadingFacetProgress
				if !errors.As(err, &loadingError) || loadingError.FileName != researchFacetProgressPath {
					t.Fatalf("expected ErrLoadingFacetProgress for facets.json, got %v", err)
				}
				researchFacetRequireErrorCode(t, err, sharederrors.ExitCodeInternalError, "facet_progress_load_failed")
				if !errors.Is(err, testutil.ErrDiskFull) {
					t.Error("expected the disk error to be kept")
				}
				if fixture.core.totalCalls() != 0 {
					t.Errorf("expected no agent call, got %d", fixture.core.totalCalls())
				}
			},
		},
		{
			name: "facets.json cannot be saved",
			arrange: func(t *testing.T, fixture *researchFacetTestFixture) {
				t.Helper()

				fixture.fileStore = facetWriteFailingStore{FileStore: fixture.memoryStore, failPath: researchFacetProgressPath}
			},
			check: func(t *testing.T, fixture *researchFacetTestFixture, err error) {
				t.Helper()

				researchFacetRequireSaving(t, err, researchFacetProgressPath)
				if fixture.core.totalCalls() != 0 {
					t.Errorf("expected no run without a saved running record, got %d", fixture.core.totalCalls())
				}
			},
		},
		{
			name: "claims cannot be appended",
			arrange: func(t *testing.T, fixture *researchFacetTestFixture) {
				t.Helper()

				fixture.fileStore = facetAppendFailingStore{FileStore: fixture.memoryStore}
			},
			check: func(t *testing.T, fixture *researchFacetTestFixture, err error) {
				t.Helper()

				var savingError *researcherrors.ErrSavingResearch
				if !errors.As(err, &savingError) || savingError.FileName != researchFacetClaimsPath {
					t.Fatalf("expected ErrSavingResearch for claims.jsonl, got %v", err)
				}
				if !errors.Is(err, testutil.ErrDiskFull) || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
					t.Errorf("expected the disk error with exit 1, got %v", err)
				}
			},
		},
		{
			name: "claims cannot be read",
			arrange: func(t *testing.T, fixture *researchFacetTestFixture) {
				t.Helper()

				researchFacetSeedClaims(t, fixture, []researchmodels.Claim{testutil.NewTestClaim("C1", researchmodels.ClaimFacetLegal, researchmodels.ClaimLevelMust)})
				fixture.fileStore = facetReadFailingStore{FileStore: fixture.memoryStore, failPath: researchFacetClaimsPath}
			},
			check: func(t *testing.T, fixture *researchFacetTestFixture, err error) {
				t.Helper()

				var loadingError *researcherrors.ErrLoadingResearch
				if !errors.As(err, &loadingError) || loadingError.FileName != researchFacetClaimsPath {
					t.Fatalf("expected ErrLoadingResearch for claims.jsonl, got %v", err)
				}
				if !errors.Is(err, testutil.ErrDiskFull) || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
					t.Errorf("expected the disk error with exit 1, got %v", err)
				}
			},
		},
		{
			name: "claims file has a corrupt line",
			arrange: func(t *testing.T, fixture *researchFacetTestFixture) {
				t.Helper()

				if err := fixture.memoryStore.WriteFile(researchFacetClaimsPath, []byte("not json\n")); err != nil {
					t.Fatalf("seed failed: %v", err)
				}
			},
			check: func(t *testing.T, fixture *researchFacetTestFixture, err error) {
				t.Helper()

				var corruptError *researcherrors.ErrResearchFileCorrupt
				if !errors.As(err, &corruptError) || corruptError.LineNumber != 1 {
					t.Fatalf("expected the S06 ErrResearchFileCorrupt for line 1 unchanged, got %v", err)
				}
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newResearchFacetTestFixture()
			testCase.arrange(t, fixture)

			claims, err := fixture.runFacets()

			if claims != nil {
				t.Errorf("expected no claims, got %v", claims)
			}
			testCase.check(t, fixture, err)
			if !strings.Contains(fixture.logBuffer.String(), `"level":"ERROR"`) {
				t.Errorf("expected an Error log line, got %s", fixture.logBuffer.String())
			}
		})
	}
}

// T22
func TestResetFacetsClearsProgressAndClaims(t *testing.T) {
	t.Run("after a full run", func(t *testing.T) {
		fixture := newResearchFacetTestFixture()
		if _, err := fixture.runFacets(); err != nil {
			t.Fatalf("first run failed: %v", err)
		}

		resetError := fixture.service().ResetFacets()
		facetsLeft := researchFacetFileExists(t, fixture.memoryStore, researchFacetProgressPath)
		stagedLeft, listError := fixture.memoryStore.ListFiles(researchFacetOutputDirectory)
		claimsText := researchFacetReadText(t, fixture.memoryStore, researchFacetClaimsPath)
		claims, runError := fixture.runFacets()

		if resetError != nil {
			t.Fatalf("expected no reset error, got %v", resetError)
		}
		if facetsLeft {
			t.Error("expected facets.json to be deleted")
		}
		if listError != nil || len(stagedLeft) != 0 {
			t.Errorf("expected no staged outputs, got %v (%v)", stagedLeft, listError)
		}
		if claimsText != "" {
			t.Errorf("expected an empty claims file, got %q", claimsText)
		}
		if runError != nil || len(claims) != 12 || claims[0].ID != "C1" {
			t.Errorf("expected the next run to start at C1, got %v (%v)", researchFacetClaimIDs(claims), runError)
		}
		for _, facet := range researchFacetTestOrder() {
			if fixture.core.callsFor(facet) != 2 {
				t.Errorf("expected %s to run again after the reset, got %d runs", facet, fixture.core.callsFor(facet))
			}
		}
	})

	t.Run("with no files", func(t *testing.T) {
		fixture := newResearchFacetTestFixture()

		err := fixture.service().ResetFacets()

		if err != nil {
			t.Errorf("expected no error, got %v", err)
		}
	})
}

// T43
func TestResetFacetsReturnsStorageFailures(t *testing.T) {
	t.Run("a file cannot be deleted", func(t *testing.T) {
		fixture := newResearchFacetTestFixture()
		researchFacetSeedProgress(t, fixture.memoryStore, researchFacetPendingProgress())
		fixture.fileStore = facetDeleteFailingStore{FileStore: fixture.memoryStore}

		err := fixture.service().ResetFacets()

		var savingError *researcherrors.ErrSavingFacetProgress
		if !errors.As(err, &savingError) || !errors.Is(err, testutil.ErrDiskFull) {
			t.Fatalf("expected ErrSavingFacetProgress keeping the disk error, got %v", err)
		}
		researchFacetRequireErrorCode(t, err, sharederrors.ExitCodeInternalError, "facet_progress_save_failed")
		if !strings.Contains(fixture.logBuffer.String(), `"level":"ERROR"`) {
			t.Error("expected an Error log line")
		}
	})

	t.Run("a staged output cannot be deleted", func(t *testing.T) {
		fixture := newResearchFacetTestFixture()
		researchFacetSeedProgress(t, fixture.memoryStore, researchFacetPendingProgress())
		researchFacetSeedOutput(t, fixture.memoryStore, researchmodels.ClaimFacetLegal, researchFacetOldRunIDLegal, 1)
		fixture.fileStore = facetDeleteFailingStore{FileStore: fixture.memoryStore, failPath: researchFacetOutputPath(researchmodels.ClaimFacetLegal)}

		err := fixture.service().ResetFacets()

		var savingError *researcherrors.ErrSavingFacetProgress
		if !errors.As(err, &savingError) || !errors.Is(err, testutil.ErrDiskFull) {
			t.Fatalf("expected ErrSavingFacetProgress keeping the disk error, got %v", err)
		}
		expectedPrefix := "could not save research/facets.json and research/facet_outputs: "
		if !strings.HasPrefix(err.Error(), expectedPrefix) {
			t.Errorf("expected the message to name the staged output folder, got %q", err.Error())
		}
	})

	t.Run("claims cannot be replaced", func(t *testing.T) {
		fixture := newResearchFacetTestFixture()
		fixture.fileStore = facetWriteFailingStore{FileStore: fixture.memoryStore, failPath: researchFacetClaimsPath}

		err := fixture.service().ResetFacets()

		var savingError *researcherrors.ErrSavingResearch
		if !errors.As(err, &savingError) || savingError.FileName != researchFacetClaimsPath || !errors.Is(err, testutil.ErrDiskFull) {
			t.Fatalf("expected ErrSavingResearch for claims.jsonl keeping the disk error, got %v", err)
		}
		if !strings.Contains(fixture.logBuffer.String(), `"level":"ERROR"`) {
			t.Error("expected an Error log line")
		}
	})
}

// T36
func TestRunFacetsWithNoClaimsFromAnyFacetReturnsAnEmptyList(t *testing.T) {
	fixture := newResearchFacetTestFixture()
	for _, facet := range researchFacetTestOrder() {
		fixture.core.answers[facet] = facetFakeAnswer{structuredOutput: `{"facet":"` + facet + `","claims":[]}`}
	}

	firstClaims, firstError := fixture.runFacets()
	secondClaims, secondError := fixture.runFacets()

	if firstError != nil || secondError != nil {
		t.Fatalf("expected no errors, got %v and %v", firstError, secondError)
	}
	if firstClaims == nil || len(firstClaims) != 0 || secondClaims == nil || len(secondClaims) != 0 {
		t.Errorf("expected empty, non-nil claim lists, got %#v and %#v", firstClaims, secondClaims)
	}
	progress := researchFacetRequireProgress(t, fixture.memoryStore)
	for _, facet := range researchFacetTestOrder() {
		record := researchFacetRecord(t, progress, facet)
		if record.Status != researchmodels.FacetStatusAppended || record.ClaimCount != 0 {
			t.Errorf("%s: expected appended with 0 claims, got %+v", facet, record)
		}
	}
	if fixture.core.totalCalls() != 6 {
		t.Errorf("expected six runs in total, got %d", fixture.core.totalCalls())
	}
}

// T42
func TestRunFacetsUsesTheUTCDateOfTheClock(t *testing.T) {
	fixture := newResearchFacetTestFixture()
	lateEveningInNewYork := time.Date(2026, 11, 28, 23, 30, 0, 0, time.FixedZone("UTC-5", -5*60*60))
	fixture.clock = func() time.Time { return lateEveningInNewYork }

	claims, err := fixture.runFacets()

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	runIDPattern := regexp.MustCompile(`^run-20261129T043000-[0-9a-f]{6}$`)
	for index, facet := range researchFacetTestOrder() {
		request := fixture.core.requests[index]
		if !runIDPattern.MatchString(request.RunID) {
			t.Errorf("%s: expected a UTC run id, got %q", facet, request.RunID)
		}
		if !strings.Contains(request.Prompt, "Today is 2026-11-29.") {
			t.Errorf("%s: expected the UTC date in the prompt", facet)
		}
	}
	for _, claim := range claims {
		if claim.Sources[0].Retrieved != "2026-11-29" {
			t.Errorf("expected retrieved 2026-11-29, got %q", claim.Sources[0].Retrieved)
		}
	}
}

// T23
func TestRunFacetsLogsOneLinePerFacetWithoutClaimText(t *testing.T) {
	fixture := newResearchFacetTestFixture()
	for _, facet := range researchFacetTestOrder() {
		fixture.core.answers[facet] = facetFakeAnswer{structuredOutput: researchFacetValidOutput(facet, 2), costUSD: 0.25}
	}

	_, err := fixture.runFacets()

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	lines := researchFacetLogLines(t, fixture.logBuffer)
	facetLines := []researchFacetLogLine{}
	for _, line := range lines {
		if _, hasFacet := line["facet"]; hasFacet && line["level"] == "INFO" {
			facetLines = append(facetLines, line)
		}
	}
	if len(facetLines) != 6 {
		t.Fatalf("expected six Info facet lines, got %d", len(facetLines))
	}
	for index, line := range facetLines {
		if line["facet"] != researchFacetTestOrder()[index] {
			t.Errorf("expected line %d for %s, got %v", index, researchFacetTestOrder()[index], line["facet"])
		}
		for _, key := range []string{"run_id", "status", "claims", "cost_usd"} {
			if _, found := line[key]; !found {
				t.Errorf("facet line %v has no %q", line, key)
			}
		}
	}
	if count := researchFacetCountLogLines(lines, "INFO", "research facets finished"); count != 1 {
		t.Errorf("expected one \"research facets finished\" line, got %d", count)
	}
	logText := fixture.logBuffer.String()
	for _, secret := range []string{researchFacetClaimTextMarker, researchFacetQuoteMarker, researchFacetSignedIntent().Goal} {
		if strings.Contains(logText, secret) {
			t.Errorf("expected no claim, quote or intent text in the log, found %q", secret)
		}
	}
}

// T24
func TestNewResearchRunIDHasTheContractFormat(t *testing.T) {
	localTime := testutil.FixedTime.In(time.FixedZone("UTC+2", 2*60*60))

	firstRunID, firstError := research.NewResearchRunID(testutil.FixedTime)
	secondRunID, secondError := research.NewResearchRunID(localTime)
	internalError := researcherrors.NewErrResearchInternal("run_id", testutil.ErrDiskFull)

	if firstError != nil || secondError != nil {
		t.Fatalf("expected no errors, got %v and %v", firstError, secondError)
	}
	if !researchFacetRunIDPattern.MatchString(firstRunID) || !researchFacetRunIDPattern.MatchString(secondRunID) {
		t.Errorf("expected UTC run ids like run-20261128T090000-a1b2c3, got %q and %q", firstRunID, secondRunID)
	}
	var researchInternalError *researcherrors.ErrResearchInternal
	if !errors.As(internalError, &researchInternalError) || researchInternalError.Reason != "run_id" {
		t.Fatalf("expected ErrResearchInternal with reason run_id, got %v", internalError)
	}
	researchFacetRequireErrorCode(t, internalError, sharederrors.ExitCodeInternalError, "research_internal_error")
	if internalError.Error() != "research failed (run_id): disk full" || !errors.Is(internalError, testutil.ErrDiskFull) {
		t.Errorf("unexpected internal error %q", internalError.Error())
	}
}

// T48
func TestFacetRunKeepsTaskErrorsThatAreNotCancels(t *testing.T) {
	longError := errors.New(strings.Repeat("é", 300))
	testCases := []struct {
		name           string
		taskError      error
		expectedCode   string
		expectedReason string
	}{
		{name: "no error", taskError: nil},
		{name: "skipped after a cancel", taskError: context.Canceled},
		{name: "skipped after the parent deadline", taskError: context.DeadlineExceeded},
		{name: "a nil task", taskError: shared.ErrNilTask, expectedCode: "adapter_error", expectedReason: shared.ErrNilTask.Error()},
		{name: "a long error is cut to 200 runes", taskError: longError, expectedCode: "adapter_error", expectedReason: strings.Repeat("é", 200)},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			run := &research.FacetRun{Facet: researchmodels.ClaimFacetLegal}

			run.RecordTaskError(testCase.taskError)

			if run.Result.FailureCode != testCase.expectedCode || run.Result.FailureReason != testCase.expectedReason {
				t.Errorf("expected code %q reason %q, got code %q reason %q",
					testCase.expectedCode, testCase.expectedReason, run.Result.FailureCode, run.Result.FailureReason)
			}
		})
	}
}

// T49
func TestGuardAllFacetsStagedOrAppendedRefusesHalfAResearchRun(t *testing.T) {
	testCases := []struct {
		name             string
		legalStatus      string
		expectedRejected bool
	}{
		{name: "all staged", legalStatus: researchmodels.FacetStatusStaged},
		{name: "staged and appended", legalStatus: researchmodels.FacetStatusAppended},
		{name: "one pending facet", legalStatus: researchmodels.FacetStatusPending, expectedRejected: true},
		{name: "one running facet", legalStatus: researchmodels.FacetStatusRunning, expectedRejected: true},
		{name: "one failed facet", legalStatus: researchmodels.FacetStatusFailed, expectedRejected: true},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			progress := researchFacetPendingProgress()
			for _, facet := range researchFacetTestOrder() {
				researchFacetSetRecord(progress, researchmodels.FacetRecord{Facet: facet, Status: researchmodels.FacetStatusStaged})
			}
			researchFacetSetRecord(progress, researchmodels.FacetRecord{Facet: researchmodels.ClaimFacetLegal, Status: testCase.legalStatus})

			err := research.GuardAllFacetsStagedOrAppended(progress)

			if !testCase.expectedRejected {
				if err != nil {
					t.Fatalf("expected no error, got %v", err)
				}
				return
			}
			var internalError *researcherrors.ErrResearchInternal
			if !errors.As(err, &internalError) || internalError.Reason != "facets_not_staged" {
				t.Fatalf("expected ErrResearchInternal with reason facets_not_staged, got %T: %v", err, err)
			}
			researchFacetRequireErrorCode(t, err, sharederrors.ExitCodeInternalError, "research_internal_error")
			if !strings.Contains(err.Error(), "facet legal is "+testCase.legalStatus) {
				t.Errorf("expected the message to name legal and its status, got %q", err.Error())
			}
		})
	}
}

// S01 T17 (009 R16, E19): when every facet is done, RunFacets returns this research run's claims and calls no researcher.
func TestRunFacetsWhenEveryFacetIsDoneCallsNoResearcher(t *testing.T) {
	fixture := newResearchFacetTestFixture()
	firstClaims, err := fixture.runFacets()
	if err != nil {
		t.Fatalf("expected the first run to pass, got %v", err)
	}
	callsAfterFirstRun := fixture.core.totalCalls()

	secondClaims, err := fixture.runFacets()

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if calls := fixture.core.totalCalls() - callsAfterFirstRun; calls != 0 {
		t.Errorf("expected no researcher call on the second run, got %d", calls)
	}
	if !reflect.DeepEqual(researchFacetClaimIDs(secondClaims), researchFacetClaimIDs(firstClaims)) {
		t.Errorf("expected this research run's claims %v, got %v", researchFacetClaimIDs(firstClaims), researchFacetClaimIDs(secondClaims))
	}
}
