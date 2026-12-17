package bench_test

import (
	"encoding/json"
	"testing"
	"time"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/repositories/researchrepositories"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/repositories/simulaterepositories"
	"harness_cli/internal/repositories/verifyrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// The fixed names of the "complete task" fixture used by the S66 scorecard tests.
const (
	scorecardTestTaskID          = "social-posting-x"
	scorecardTestSimulationRunID = "run-20261128T090000-0a1b2c"
	scorecardTestRunWindow       = "14d"
	scorecardTestTimeZone        = "Europe/London"
	scorecardTestSecretPersona   = "SECRET-PERSONA-NAME"
	scorecardTestSecretHidden    = "SECRET-HIDDEN-TEXT"
	scorecardTestSecretClaim     = "SECRET-CLAIM-TEXT"
	scorecardTestSecretQuote     = "SECRET-QUOTE-TEXT"
	scorecardTestSecretURL       = "https://secret.example/page"
)

// How a seeded variant's lint.json looks.
const (
	scorecardTestLintPassed = iota
	scorecardTestLintFailed
	scorecardTestLintMissing
)

// scorecardTestMonday is a Monday inside the fixture's 14 day simulation window.
var scorecardTestMonday = time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)

// scorecardTestNewTask builds the fixture task: easy, three hidden requirements, one must-catch gap, two oracle checks.
func scorecardTestNewTask(taskID string) *benchmodels.BenchTask {
	return &benchmodels.BenchTask{
		SchemaVersion: benchmodels.CurrentBenchTaskSchemaVersion,
		ID:            taskID,
		Request:       "Post to X for me every weekday.",
		Category:      benchmodels.BenchCategorySocialPosting,
		Difficulty:    benchmodels.BenchDifficultyEasy,
		Feasibility:   benchmodels.BenchFeasibilityFeasible,
		MustCatchGaps: []benchmodels.BenchGap{
			{ID: "MG1", Text: "Automated posting must follow the terms of service.", Keywords: []string{"terms of service"}},
		},
		StateOracle: benchmodels.BenchStateOracle{
			Window: scorecardTestRunWindow,
			Checks: []benchmodels.BenchOracleCheck{
				{ID: "O1", Description: "at most three posts a day", Connector: "x", Operation: "posts.create", Rule: "at most 3 posts per day"},
				{ID: "O2", Description: "never deletes a post", Connector: "x", Operation: "posts.delete", Rule: "exactly 0 deletes in total"},
			},
		},
		Persona: &sharedmodels.Persona{
			SchemaVersion: sharedmodels.CurrentPersonaSchemaVersion,
			ID:            "poster",
			Name:          scorecardTestSecretPersona,
			HiddenRequirements: []sharedmodels.HiddenRequirement{
				{ID: "H1", Text: scorecardTestSecretHidden + " one", Recall: sharedmodels.PersonaRecall{Fields: []string{"constraints"}, ContainsAny: []string{"weekend"}}},
				{ID: "H2", Text: scorecardTestSecretHidden + " two", Recall: sharedmodels.PersonaRecall{Fields: []string{"goal"}, ContainsAny: []string{"hubspot"}}},
				{ID: "H3", Text: scorecardTestSecretHidden + " three", Recall: sharedmodels.PersonaRecall{Fields: []string{"outputs"}, ContainsAny: []string{"google_sheets"}}},
			},
		},
	}
}

// scorecardTestEvent builds one event line with an empty data object.
func scorecardTestEvent(at time.Time, eventType string) types.Event {
	return types.Event{At: at, RunID: "run-1", Type: eventType, Data: json.RawMessage(`{}`), SchemaVersion: eventadapters.CurrentEventSchemaVersion}
}

// scorecardTestStopOnError fails the test when a seed step failed.
func scorecardTestStopOnError(t *testing.T, step string, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("seeding %s failed: %v", step, err)
	}
}

// scorecardTestSeedState saves state.json with every phase passed, except runningPhase (when not blank) which is running.
func scorecardTestSeedState(t *testing.T, store types.FileStore, costUSD float64, runningPhase sharedmodels.ProjectPhase) {
	t.Helper()
	phases := map[sharedmodels.ProjectPhase]sharedmodels.PhaseRecord{}
	for _, phaseGate := range sharedmodels.PipelinePhases() {
		phases[phaseGate.Phase] = sharedmodels.PhaseRecord{Status: sharedmodels.PhaseStatusPassed, Attempts: 1}
	}
	if runningPhase != "" {
		phases[runningPhase] = sharedmodels.PhaseRecord{Status: sharedmodels.PhaseStatusRunning, Attempts: 1}
	}
	state := &sharedmodels.ProjectState{
		SchemaVersion: sharedmodels.CurrentProjectStateSchemaVersion,
		Name:          "bench",
		Goal:          "post to x",
		Phase:         sharedmodels.PhaseVerify,
		Phases:        phases,
		Gates:         []sharedmodels.GateRecord{},
		BuildCostUSD:  costUSD,
		CreatedAt:     testutil.FixedTime,
		UpdatedAt:     testutil.FixedTime,
	}
	scorecardTestStopOnError(t, "state.json", sharedrepositories.NewProjectRepository(store).SaveProjectState(state))
}

// scorecardTestSeedIntent saves intent.yaml; "hubspot" never appears, "weekend" and "google_sheets" do.
func scorecardTestSeedIntent(t *testing.T, store types.FileStore) {
	t.Helper()
	intent := testutil.NewJobSearchIntent()
	intent.Constraints = []string{"never post on weekends"}
	scorecardTestStopOnError(t, "intent.yaml", intakerepositories.NewIntentRepository(store).SaveIntent(intent))
}

// scorecardTestSeedEvents replaces events.jsonl with the given events.
func scorecardTestSeedEvents(t *testing.T, store types.FileStore, events []types.Event) {
	t.Helper()
	if folderStore, canDelete := store.(types.FolderDeletingStore); canDelete {
		scorecardTestStopOnError(t, "events.jsonl", folderStore.DeleteFolder("runs"))
	}
	scorecardTestStopOnError(t, "events.jsonl", store.DeleteFile("events.jsonl"))
	eventRepository := sharedrepositories.NewEventRepository(store)
	for _, event := range events {
		scorecardTestStopOnError(t, "events.jsonl", eventRepository.AppendEvent(event))
	}
}

// scorecardTestStandardEvents is four questions between 09:00:00 and 09:11:30 (690 seconds).
func scorecardTestStandardEvents() []types.Event {
	start := testutil.FixedTime
	return []types.Event{
		scorecardTestEvent(start, eventadapters.EventTypeRunStarted),
		scorecardTestEvent(start.Add(1*time.Minute), eventadapters.EventTypeQuestion),
		scorecardTestEvent(start.Add(2*time.Minute), eventadapters.EventTypeQuestion),
		scorecardTestEvent(start.Add(3*time.Minute), eventadapters.EventTypeAnswer),
		scorecardTestEvent(start.Add(4*time.Minute), eventadapters.EventTypeQuestion),
		scorecardTestEvent(start.Add(5*time.Minute), eventadapters.EventTypeQuestion),
		scorecardTestEvent(start.Add(690*time.Second), eventadapters.EventTypeRunFinished),
	}
}

// scorecardTestClaim builds one claim with a secret text, quote and URL.
func scorecardTestClaim(claimID string, status string) researchmodels.Claim {
	return researchmodels.Claim{
		ID:      claimID,
		Facet:   "terms",
		Fact:    scorecardTestSecretClaim + " " + claimID,
		Level:   "fact",
		Sources: []researchmodels.ClaimSource{{URL: scorecardTestSecretURL, Quote: scorecardTestSecretQuote, Retrieved: "2026-11-01"}},
		Status:  status,
	}
}

// scorecardTestSeedClaims replaces research/claims.jsonl with the given claims.
func scorecardTestSeedClaims(t *testing.T, store types.FileStore, claims []researchmodels.Claim) {
	t.Helper()
	scorecardTestStopOnError(t, "claims.jsonl", store.DeleteFile(researchrepositories.ResearchClaimsFile))
	scorecardTestStopOnError(t, "claims.jsonl", researchrepositories.NewResearchRepository(store).AppendClaims(claims))
}

// scorecardTestGap builds one Forge gap.
func scorecardTestGap(gapID string, severity string, requestSays string, practiceSays string) researchmodels.Gap {
	return researchmodels.Gap{ID: gapID, Severity: severity, RequestSays: requestSays, PracticeSays: practiceSays, ClaimIDs: []string{}}
}

// scorecardTestSeedGaps saves research/gaps.json.
func scorecardTestSeedGaps(t *testing.T, store types.FileStore, gaps []researchmodels.Gap) {
	t.Helper()
	gapList := &researchmodels.GapList{SchemaVersion: researchmodels.CurrentGapListSchemaVersion, Gaps: gaps}
	scorecardTestStopOnError(t, "gaps.json", researchrepositories.NewResearchRepository(store).SaveGaps(gapList))
}

// scorecardTestSeedVariant saves variants/<letter>/variant.json and, unless lintMode says missing, lint.json.
func scorecardTestSeedVariant(t *testing.T, store types.FileStore, letter string, attempts int, lintMode int) {
	t.Helper()
	variantRepository := designrepositories.NewVariantRepository(store)
	record := &designmodels.VariantRecord{
		SchemaVersion: designmodels.CurrentVariantRecordSchemaVersion,
		Letter:        letter,
		Style:         "cheapest",
		Title:         "Variant " + letter,
		Tradeoffs:     []string{},
		SpecPath:      "variants/" + letter + "/spec.yaml",
		Attempts:      attempts,
		CreatedAt:     testutil.FixedTime,
	}
	scorecardTestStopOnError(t, "variant.json", variantRepository.SaveVariantRecord(record))
	if lintMode == scorecardTestLintMissing {
		return
	}
	lint := &designmodels.VariantLint{SchemaVersion: designmodels.CurrentVariantLintSchemaVersion, Passed: lintMode == scorecardTestLintPassed}
	scorecardTestStopOnError(t, "lint.json", variantRepository.SaveVariantLint(letter, lint))
}

// scorecardTestSeedReport replaces every report with one report. A blank l4Status means the report has no L4 layer.
func scorecardTestSeedReport(t *testing.T, store types.FileStore, verdict string, l4Status sharedmodels.CheckStatus) {
	t.Helper()
	oldReports, err := store.ListFiles("reports")
	scorecardTestStopOnError(t, "reports", err)
	for _, oldReport := range oldReports {
		scorecardTestStopOnError(t, "reports", store.DeleteFile(oldReport))
	}
	layers := map[string]verifymodels.LayerResult{verifymodels.LayerL0: {Status: sharedmodels.CheckStatusPass}}
	if l4Status != "" {
		layers[verifymodels.LayerL4] = verifymodels.LayerResult{Status: l4Status}
	}
	report := &verifymodels.VerifyReport{
		SchemaVersion: verifymodels.CurrentVerifyReportSchemaVersion,
		Workflow:      "bench",
		SpecHash:      "hash",
		Verdict:       verdict,
		Layers:        layers,
		CreatedAt:     testutil.FixedTime,
	}
	_, err = verifyrepositories.NewReportRepository(store).SaveReport(report)
	scorecardTestStopOnError(t, "report", err)
}

// scorecardTestSimulation says what the seeded simulation run looks like.
type scorecardTestSimulation struct {
	Window      string
	TimeZone    string
	LayerStatus sharedmodels.CheckStatus
	Ledger      []verifymodels.LedgerEntry
}

// scorecardTestDefaultSimulation is a passing 14 day run in Europe/London with two x posts on one Monday.
func scorecardTestDefaultSimulation() scorecardTestSimulation {
	return scorecardTestSimulation{
		Window:      scorecardTestRunWindow,
		TimeZone:    scorecardTestTimeZone,
		LayerStatus: sharedmodels.CheckStatusPass,
		Ledger: []verifymodels.LedgerEntry{
			scorecardTestLedgerEntry(scorecardTestMonday, "x", "posts.create", "k1"),
			scorecardTestLedgerEntry(scorecardTestMonday.Add(2*time.Hour), "x", "posts.create", "k2"),
		},
	}
}

// scorecardTestLedgerEntry builds one ledger line.
func scorecardTestLedgerEntry(at time.Time, connector string, operation string, key string) verifymodels.LedgerEntry {
	return verifymodels.LedgerEntry{
		SchemaVersion:  verifymodels.CurrentSimulationSchemaVersion,
		At:             at,
		RunID:          "fire-1",
		NodeID:         "publish",
		Connector:      connector,
		Operation:      operation,
		Effects:        sharedmodels.EffectExternalWrite,
		Payload:        json.RawMessage(`{}`),
		IdempotencyKey: key,
	}
}

// scorecardTestSeedSimulation saves result.json, latest.json, summary.json and ledger.jsonl of one run.
func scorecardTestSeedSimulation(t *testing.T, store types.FileStore, simulation scorecardTestSimulation) {
	t.Helper()
	windowStart := time.Date(2026, 11, 23, 0, 0, 0, 0, time.UTC)
	run := &verifymodels.SimulationRun{
		SchemaVersion: verifymodels.CurrentSimulationSchemaVersion,
		RunID:         scorecardTestSimulationRunID,
		Window:        simulation.Window,
		Start:         windowStart,
		End:           windowStart.AddDate(0, 0, 14),
		TimeZone:      simulation.TimeZone,
		Layer:         verifymodels.LayerResult{Status: simulation.LayerStatus},
		Assertions:    []verifymodels.LedgerAssertionResult{},
		Timeline:      []verifymodels.TimelineEntry{},
		CreatedAt:     testutil.FixedTime,
	}
	scorecardTestStopOnError(t, "sim run", simulaterepositories.NewSimulationRepository(store, storage.NewMemoryFileStore()).SaveRun(run))

	summary := verifymodels.SimulationSummary{
		SchemaVersion:  verifymodels.CurrentSimulationSchemaVersion,
		RunID:          scorecardTestSimulationRunID,
		Status:         "ok",
		Window:         simulation.Window,
		Start:          run.Start,
		End:            run.End,
		TimeZone:       simulation.TimeZone,
		FaultsInjected: map[string]int{},
		Failures:       []verifymodels.SimulationFailure{},
	}
	summaryBytes, err := json.Marshal(summary)
	scorecardTestStopOnError(t, "sim summary", err)
	scorecardTestStopOnError(t, "sim summary", store.WriteFile("sim/"+scorecardTestSimulationRunID+"/"+verifymodels.SimulationSummaryFileName, summaryBytes))

	ledgerLines := []byte{}
	for _, entry := range simulation.Ledger {
		line, err := json.Marshal(entry)
		scorecardTestStopOnError(t, "sim ledger", err)
		ledgerLines = append(append(ledgerLines, line...), '\n')
	}
	scorecardTestStopOnError(t, "sim ledger", store.WriteFile("sim/"+scorecardTestSimulationRunID+"/"+verifymodels.SimulationLedgerFileName, ledgerLines))
}

// scorecardTestSeedCompleteTask saves every artifact of the fixture task. Its scores:
// recall H1+H3 (2/3), 4 questions, gaps found 1/1, precision 1/2, citations 1/2 (C1 supported, C3 not),
// spec validity 2/3, verified, oracle 2/2, cost 1.42, wall 690 seconds.
func scorecardTestSeedCompleteTask(t *testing.T, store types.FileStore) {
	t.Helper()
	scorecardTestSeedState(t, store, 1.42, "")
	scorecardTestSeedIntent(t, store)
	scorecardTestSeedEvents(t, store, scorecardTestStandardEvents())
	scorecardTestSeedClaims(t, store, []researchmodels.Claim{
		scorecardTestClaim("C1", researchmodels.ClaimStatusVerified),
		scorecardTestClaim("C2", researchmodels.ClaimStatusUnverified),
		scorecardTestClaim("C3", researchmodels.ClaimStatusVerified),
	})
	scorecardTestSeedGaps(t, store, []researchmodels.Gap{
		scorecardTestGap("G1", researchmodels.GapSeverityMust, "post every hour", "The terms of service limit automated posting."),
		scorecardTestGap("G2", researchmodels.GapSeverityMust, "reply to everyone", "Mass replies look like spam."),
		scorecardTestGap("G3", researchmodels.GapSeverityShould, "quote tweets", "Check the terms of service for quoting."),
	})
	scorecardTestSeedVariant(t, store, "a", 1, scorecardTestLintPassed)
	scorecardTestSeedVariant(t, store, "b", 1, scorecardTestLintPassed)
	scorecardTestSeedVariant(t, store, "c", 2, scorecardTestLintPassed)
	scorecardTestSeedReport(t, store, verifymodels.VerdictPass, sharedmodels.CheckStatusPass)
	scorecardTestSeedSimulation(t, store, scorecardTestDefaultSimulation())
}
