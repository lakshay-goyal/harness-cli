package bench

import (
	"encoding/json"
	"testing"
	"time"

	"harness_cli/internal/adapters"
	"harness_cli/internal/models"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/repositories/researchrepositories"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/repositories/simulaterepositories"
	"harness_cli/internal/repositories/verifyrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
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
func scorecardTestNewTask(taskID string) *models.BenchTask {
	return &models.BenchTask{
		SchemaVersion: models.CurrentBenchTaskSchemaVersion,
		ID:            taskID,
		Request:       "Post to X for me every weekday.",
		Category:      models.BenchCategorySocialPosting,
		Difficulty:    models.BenchDifficultyEasy,
		Feasibility:   models.BenchFeasibilityFeasible,
		MustCatchGaps: []models.BenchGap{
			{ID: "MG1", Text: "Automated posting must follow the terms of service.", Keywords: []string{"terms of service"}},
		},
		StateOracle: models.BenchStateOracle{
			Window: scorecardTestRunWindow,
			Checks: []models.BenchOracleCheck{
				{ID: "O1", Description: "at most three posts a day", Connector: "x", Operation: "posts.create", Rule: "at most 3 posts per day"},
				{ID: "O2", Description: "never deletes a post", Connector: "x", Operation: "posts.delete", Rule: "exactly 0 deletes in total"},
			},
		},
		Persona: &models.Persona{
			SchemaVersion: models.CurrentPersonaSchemaVersion,
			ID:            "poster",
			Name:          scorecardTestSecretPersona,
			HiddenRequirements: []models.HiddenRequirement{
				{ID: "H1", Text: scorecardTestSecretHidden + " one", Recall: models.PersonaRecall{Fields: []string{"constraints"}, ContainsAny: []string{"weekend"}}},
				{ID: "H2", Text: scorecardTestSecretHidden + " two", Recall: models.PersonaRecall{Fields: []string{"goal"}, ContainsAny: []string{"hubspot"}}},
				{ID: "H3", Text: scorecardTestSecretHidden + " three", Recall: models.PersonaRecall{Fields: []string{"outputs"}, ContainsAny: []string{"google_sheets"}}},
			},
		},
	}
}

// scorecardTestEvent builds one event line with an empty data object.
func scorecardTestEvent(at time.Time, eventType string) adapters.Event {
	return adapters.Event{At: at, RunID: "run-1", Type: eventType, Data: json.RawMessage(`{}`), SchemaVersion: adapters.CurrentEventSchemaVersion}
}

// scorecardTestStopOnError fails the test when a seed step failed.
func scorecardTestStopOnError(t *testing.T, step string, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("seeding %s failed: %v", step, err)
	}
}

// scorecardTestSeedState saves state.json with every phase passed, except runningPhase (when not blank) which is running.
func scorecardTestSeedState(t *testing.T, store storage.FileStore, costUSD float64, runningPhase models.ProjectPhase) {
	t.Helper()
	phases := map[models.ProjectPhase]models.PhaseRecord{}
	for _, phaseGate := range models.PipelinePhases() {
		phases[phaseGate.Phase] = models.PhaseRecord{Status: models.PhaseStatusPassed, Attempts: 1}
	}
	if runningPhase != "" {
		phases[runningPhase] = models.PhaseRecord{Status: models.PhaseStatusRunning, Attempts: 1}
	}
	state := &models.ProjectState{
		SchemaVersion: models.CurrentProjectStateSchemaVersion,
		Name:          "bench",
		Goal:          "post to x",
		Phase:         models.PhaseVerify,
		Phases:        phases,
		Gates:         []models.GateRecord{},
		BuildCostUSD:  costUSD,
		CreatedAt:     testutil.FixedTime,
		UpdatedAt:     testutil.FixedTime,
	}
	scorecardTestStopOnError(t, "state.json", sharedrepositories.NewProjectRepository(store).SaveProjectState(state))
}

// scorecardTestSeedIntent saves intent.yaml; "hubspot" never appears, "weekend" and "google_sheets" do.
func scorecardTestSeedIntent(t *testing.T, store storage.FileStore) {
	t.Helper()
	intent := testutil.NewJobSearchIntent()
	intent.Constraints = []string{"never post on weekends"}
	scorecardTestStopOnError(t, "intent.yaml", intakerepositories.NewIntentRepository(store).SaveIntent(intent))
}

// scorecardTestSeedEvents replaces events.jsonl with the given events.
func scorecardTestSeedEvents(t *testing.T, store storage.FileStore, events []adapters.Event) {
	t.Helper()
	scorecardTestStopOnError(t, "events.jsonl", store.DeleteFile("events.jsonl"))
	eventRepository := sharedrepositories.NewEventRepository(store)
	for _, event := range events {
		scorecardTestStopOnError(t, "events.jsonl", eventRepository.AppendEvent(event))
	}
}

// scorecardTestStandardEvents is four questions between 09:00:00 and 09:11:30 (690 seconds).
func scorecardTestStandardEvents() []adapters.Event {
	start := testutil.FixedTime
	return []adapters.Event{
		scorecardTestEvent(start, adapters.EventTypeRunStarted),
		scorecardTestEvent(start.Add(1*time.Minute), adapters.EventTypeQuestion),
		scorecardTestEvent(start.Add(2*time.Minute), adapters.EventTypeQuestion),
		scorecardTestEvent(start.Add(3*time.Minute), adapters.EventTypeAnswer),
		scorecardTestEvent(start.Add(4*time.Minute), adapters.EventTypeQuestion),
		scorecardTestEvent(start.Add(5*time.Minute), adapters.EventTypeQuestion),
		scorecardTestEvent(start.Add(690*time.Second), adapters.EventTypeRunFinished),
	}
}

// scorecardTestClaim builds one claim with a secret text, quote and URL.
func scorecardTestClaim(claimID string, status string) models.Claim {
	return models.Claim{
		ID:      claimID,
		Facet:   "terms",
		Claim:   scorecardTestSecretClaim + " " + claimID,
		Level:   "fact",
		Sources: []models.ClaimSource{{URL: scorecardTestSecretURL, Quote: scorecardTestSecretQuote, Retrieved: "2026-11-01"}},
		Status:  status,
	}
}

// scorecardTestSeedClaims replaces research/claims.jsonl with the given claims.
func scorecardTestSeedClaims(t *testing.T, store storage.FileStore, claims []models.Claim) {
	t.Helper()
	scorecardTestStopOnError(t, "claims.jsonl", store.DeleteFile(researchrepositories.ResearchClaimsFile))
	scorecardTestStopOnError(t, "claims.jsonl", researchrepositories.NewResearchRepository(store).AppendClaims(claims))
}

// scorecardTestGap builds one Forge gap.
func scorecardTestGap(gapID string, severity string, requestSays string, practiceSays string) models.Gap {
	return models.Gap{ID: gapID, Severity: severity, RequestSays: requestSays, PracticeSays: practiceSays, ClaimIDs: []string{}}
}

// scorecardTestSeedGaps saves research/gaps.json.
func scorecardTestSeedGaps(t *testing.T, store storage.FileStore, gaps []models.Gap) {
	t.Helper()
	gapList := &models.GapList{SchemaVersion: models.CurrentGapListSchemaVersion, Gaps: gaps}
	scorecardTestStopOnError(t, "gaps.json", researchrepositories.NewResearchRepository(store).SaveGaps(gapList))
}

// scorecardTestSeedVariant saves variants/<letter>/variant.json and, unless lintMode says missing, lint.json.
func scorecardTestSeedVariant(t *testing.T, store storage.FileStore, letter string, attempts int, lintMode int) {
	t.Helper()
	variantRepository := designrepositories.NewVariantRepository(store)
	record := &models.VariantRecord{
		SchemaVersion: models.CurrentVariantRecordSchemaVersion,
		Letter:        letter,
		Style:         "balanced",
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
	lint := &models.VariantLint{SchemaVersion: models.CurrentVariantLintSchemaVersion, Passed: lintMode == scorecardTestLintPassed}
	scorecardTestStopOnError(t, "lint.json", variantRepository.SaveVariantLint(letter, lint))
}

// scorecardTestSeedReport replaces every report with one report. A blank l4Status means the report has no L4 layer.
func scorecardTestSeedReport(t *testing.T, store storage.FileStore, verdict string, l4Status models.CheckStatus) {
	t.Helper()
	oldReports, err := store.ListFiles("reports")
	scorecardTestStopOnError(t, "reports", err)
	for _, oldReport := range oldReports {
		scorecardTestStopOnError(t, "reports", store.DeleteFile(oldReport))
	}
	layers := map[string]models.LayerResult{models.LayerL0: {Status: models.CheckStatusPass}}
	if l4Status != "" {
		layers[models.LayerL4] = models.LayerResult{Status: l4Status}
	}
	report := &models.VerifyReport{
		SchemaVersion: models.CurrentVerifyReportSchemaVersion,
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
	LayerStatus models.CheckStatus
	Ledger      []models.LedgerEntry
}

// scorecardTestDefaultSimulation is a passing 14 day run in Europe/London with two x posts on one Monday.
func scorecardTestDefaultSimulation() scorecardTestSimulation {
	return scorecardTestSimulation{
		Window:      scorecardTestRunWindow,
		TimeZone:    scorecardTestTimeZone,
		LayerStatus: models.CheckStatusPass,
		Ledger: []models.LedgerEntry{
			scorecardTestLedgerEntry(scorecardTestMonday, "x", "posts.create", "k1"),
			scorecardTestLedgerEntry(scorecardTestMonday.Add(2*time.Hour), "x", "posts.create", "k2"),
		},
	}
}

// scorecardTestLedgerEntry builds one ledger line.
func scorecardTestLedgerEntry(at time.Time, connector string, operation string, key string) models.LedgerEntry {
	return models.LedgerEntry{
		SchemaVersion:  models.CurrentSimulationSchemaVersion,
		At:             at,
		RunID:          "fire-1",
		NodeID:         "publish",
		Connector:      connector,
		Operation:      operation,
		Effects:        models.EffectExternalWrite,
		Payload:        json.RawMessage(`{}`),
		IdempotencyKey: key,
	}
}

// scorecardTestSeedSimulation saves result.json, latest.json, summary.json and ledger.jsonl of one run.
func scorecardTestSeedSimulation(t *testing.T, store storage.FileStore, simulation scorecardTestSimulation) {
	t.Helper()
	windowStart := time.Date(2026, 11, 23, 0, 0, 0, 0, time.UTC)
	run := &models.SimulationRun{
		SchemaVersion: models.CurrentSimulationSchemaVersion,
		RunID:         scorecardTestSimulationRunID,
		Window:        simulation.Window,
		Start:         windowStart,
		End:           windowStart.AddDate(0, 0, 14),
		TimeZone:      simulation.TimeZone,
		Layer:         models.LayerResult{Status: simulation.LayerStatus},
		Assertions:    []models.LedgerAssertionResult{},
		Timeline:      []models.TimelineEntry{},
		CreatedAt:     testutil.FixedTime,
	}
	scorecardTestStopOnError(t, "sim run", simulaterepositories.NewSimulationRepository(store, storage.NewMemoryFileStore()).SaveRun(run))

	summary := models.SimulationSummary{
		SchemaVersion:  models.CurrentSimulationSchemaVersion,
		RunID:          scorecardTestSimulationRunID,
		Status:         "ok",
		Window:         simulation.Window,
		Start:          run.Start,
		End:            run.End,
		TimeZone:       simulation.TimeZone,
		FaultsInjected: map[string]int{},
		Failures:       []models.SimulationFailure{},
	}
	summaryBytes, err := json.Marshal(summary)
	scorecardTestStopOnError(t, "sim summary", err)
	scorecardTestStopOnError(t, "sim summary", store.WriteFile("sim/"+scorecardTestSimulationRunID+"/"+models.SimulationSummaryFileName, summaryBytes))

	ledgerLines := []byte{}
	for _, entry := range simulation.Ledger {
		line, err := json.Marshal(entry)
		scorecardTestStopOnError(t, "sim ledger", err)
		ledgerLines = append(append(ledgerLines, line...), '\n')
	}
	scorecardTestStopOnError(t, "sim ledger", store.WriteFile("sim/"+scorecardTestSimulationRunID+"/"+models.SimulationLedgerFileName, ledgerLines))
}

// scorecardTestSeedCompleteTask saves every artifact of the fixture task. Its scores:
// recall H1+H3 (2/3), 4 questions, gaps found 1/1, precision 1/2, citations 1/2 (C1 supported, C3 not),
// spec validity 2/3, verified, oracle 2/2, cost 1.42, wall 690 seconds.
func scorecardTestSeedCompleteTask(t *testing.T, store storage.FileStore) {
	t.Helper()
	scorecardTestSeedState(t, store, 1.42, "")
	scorecardTestSeedIntent(t, store)
	scorecardTestSeedEvents(t, store, scorecardTestStandardEvents())
	scorecardTestSeedClaims(t, store, []models.Claim{
		scorecardTestClaim("C1", models.ClaimStatusVerified),
		scorecardTestClaim("C2", models.ClaimStatusUnverified),
		scorecardTestClaim("C3", models.ClaimStatusVerified),
	})
	scorecardTestSeedGaps(t, store, []models.Gap{
		scorecardTestGap("G1", models.GapSeverityMust, "post every hour", "The terms of service limit automated posting."),
		scorecardTestGap("G2", models.GapSeverityMust, "reply to everyone", "Mass replies look like spam."),
		scorecardTestGap("G3", models.GapSeverityShould, "quote tweets", "Check the terms of service for quoting."),
	})
	scorecardTestSeedVariant(t, store, "a", 1, scorecardTestLintPassed)
	scorecardTestSeedVariant(t, store, "b", 1, scorecardTestLintPassed)
	scorecardTestSeedVariant(t, store, "c", 2, scorecardTestLintPassed)
	scorecardTestSeedReport(t, store, models.VerdictPass, models.CheckStatusPass)
	scorecardTestSeedSimulation(t, store, scorecardTestDefaultSimulation())
}
