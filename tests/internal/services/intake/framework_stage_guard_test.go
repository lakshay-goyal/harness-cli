package intake_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/designrepositories"
	intake "harness_cli/internal/services/intake"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// frameworkMoments are the two moments of a stage at which the framework is checked.
var frameworkMoments = []string{intake.FrameworkCheckStart, intake.FrameworkCheckEnd}

// checkedStages returns the registry of stages and fails when it is empty, so a table over it can never pass by
// having no rows.
func checkedStages(t *testing.T) []string {
	t.Helper()
	stages := intake.FrameworkStages()
	if len(stages) == 0 {
		t.Fatal("FrameworkStages() is empty")
	}
	return stages
}

// forcedEvidenceSource answers every stage with the framework of the project, except at one stage and moment where
// it is forced to name another framework (or none).
type forcedEvidenceSource struct {
	forcedStage     string
	forcedMoment    string
	forcedFramework string // what the forced evidence names; "" means nothing was found
	warnings        []string
	asked           []string // "<stage> <moment>" of every call
}

// forcedSourceName is the file the forced evidence names.
const forcedSourceName = "exports/n8n/forced-evidence.json"

func (source *forcedEvidenceSource) CollectFrameworkEvidence(stage string, moment string) (intake.FrameworkEvidenceBatch, error) {
	source.asked = append(source.asked, stage+" "+moment)
	framework := "n8n"
	if stage == source.forcedStage && moment == source.forcedMoment {
		framework = source.forcedFramework
	}
	return intake.FrameworkEvidenceBatch{
		Evidence: []intake.FrameworkEvidence{{Stage: stage, Source: forcedSourceName, Framework: framework}},
		Warnings: source.warnings,
	}, nil
}

// failOnFrameworkCheckSink loses every framework_check event and keeps the others.
type failOnFrameworkCheckSink struct{ inner *testutil.RecordingEventSink }

func (sink failOnFrameworkCheckSink) Emit(event types.Event) error {
	if event.Type == eventadapters.EventTypeFrameworkCheck {
		return testutil.ErrDiskFull
	}
	return sink.inner.Emit(event)
}

// newGuardedChangeService builds the real change service with an evidence source, a sink and a log buffer.
func newGuardedChangeService(harness *intakeTestHarness, source intake.FrameworkEvidenceSource, sink types.EventSink) (types.FrameworkChangeService, *bytes.Buffer) {
	logOutput := &bytes.Buffer{}
	service := intake.NewFrameworkChangeServiceWithEvidence(types.IntakeDependencies{
		PhaseService:     harness.phaseService,
		UsePolicyService: harness.policy,
		RecipeService:    harness.recipes,
		SlotEngine:       harness.slotEngine,
		IntentService:    harness.intentService,
		IntentRepository: harness.intentRepository,
		ProfileService:   harness.profiles,
		CoreAdapter:      harness.core,
		EventSink:        sink,
		SavedAnswers:     harness.savedAnswers,
		Config:           harness.config,
	}, slog.New(slog.NewTextHandler(logOutput, nil)), testutil.FixedClock(), source)
	return service, logOutput
}

// frameworkChecks returns the framework_check events, decoded, in order.
func frameworkChecks(t *testing.T, events []types.Event) []types.FrameworkCheckData {
	t.Helper()
	checks := []types.FrameworkCheckData{}
	for _, event := range events {
		if event.Type != eventadapters.EventTypeFrameworkCheck {
			continue
		}
		var data types.FrameworkCheckData
		if err := json.Unmarshal(event.Data, &data); err != nil {
			t.Fatalf("a framework_check event is not JSON: %v", err)
		}
		checks = append(checks, data)
	}
	return checks
}

// productFilesOf is the part of the project a stage must never change when its framework check stops it.
var productFilesOf = []string{"state.json", "intent.yaml", "config.json", "exports/n8n/workflow.json"}

// snapshotProduct reads the files that must stay as they are.
func snapshotProduct(t *testing.T, harness *intakeTestHarness) map[string]string {
	t.Helper()
	snapshot := map[string]string{}
	for _, name := range productFilesOf {
		snapshot[name] = string(harness.fileBytes(t, name))
	}
	return snapshot
}

// requireProductUnchanged fails when a file of the snapshot is different now.
func requireProductUnchanged(t *testing.T, harness *intakeTestHarness, before map[string]string) {
	t.Helper()
	for name, text := range snapshotProduct(t, harness) {
		if text != before[name] {
			t.Errorf("%s changed", name)
		}
	}
}

// The stages of the check are the ones S01 lists, in pipeline order, and every pipeline phase belongs to one of them.
// A phase that is added later without a stage fails here.
func TestEveryPipelinePhaseBelongsToACheckedStage(t *testing.T) {
	want := []string{"sign", "research", "design", "build", "verify", "simulate", "acceptance", "deploy", "run", "report"}
	if got := intake.FrameworkStages(); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("FrameworkStages() = %v, want %v", got, want)
	}
	known := map[string]bool{}
	for _, stage := range intake.FrameworkStages() {
		known[stage] = true
	}
	for _, phaseGate := range sharedmodels.PipelinePhases() {
		stage := intake.FrameworkStageOfPhase(phaseGate.Phase)
		if stage == "" || !known[stage] {
			t.Errorf("phase %s has the stage %q, want one of %v", phaseGate.Phase, stage, want)
		}
	}
}

// T5 (S01-061, S01-074, S01-075, S01-139): a forced mismatch at the start and at the end of every stage stops that
// stage. The error is framework_mismatch with exit 6 and names stage, expected, found and file. One framework_check
// event with result "mismatch" is saved, and no product file changes. One table over every stage: a stage that is
// added to FrameworkStages is tested here without a change.
func TestAForcedMismatchAtEveryStageStartAndEndStopsTheStage(t *testing.T) {
	for _, stage := range checkedStages(t) {
		for _, moment := range frameworkMoments {
			t.Run(stage+" "+moment, func(t *testing.T) {
				harness, _ := signedN8nProject(t)
				source := &forcedEvidenceSource{forcedStage: stage, forcedMoment: moment, forcedFramework: "python"}
				changeService, _ := newGuardedChangeService(harness, source, harness.sink)
				before := snapshotProduct(t, harness)

				err := changeService.GuardFrameworkMatches(context.Background(), nil, stage, moment)

				if errorCodeOf(err) != "framework_mismatch" {
					t.Fatalf("err = %v, want framework_mismatch", err)
				}
				requireExitCode(t, err, 6)
				requireErrorText(t, err, stage, "n8n", "python", forcedSourceName)
				checks := frameworkChecks(t, harness.sink.Events)
				want := types.FrameworkCheckData{Stage: stage, Moment: moment, Expected: "n8n", Found: "python", Source: forcedSourceName, Result: "mismatch"}
				if len(checks) != 1 || checks[0] != want {
					t.Errorf("events = %+v, want exactly %+v", checks, want)
				}
				requireProductUnchanged(t, harness, before)
			})
		}
	}
}

// T5 (S01-050, S01-117): evidence that found nothing at a stage is not proof. Every stage stops with
// framework_not_proven (exit 6) and saves the event with the result "not_proven".
func TestEvidenceThatFoundNothingStopsEveryStage(t *testing.T) {
	for _, stage := range checkedStages(t) {
		for _, moment := range frameworkMoments {
			t.Run(stage+" "+moment, func(t *testing.T) {
				harness, _ := signedN8nProject(t)
				source := &forcedEvidenceSource{forcedStage: stage, forcedMoment: moment, forcedFramework: ""}
				changeService, _ := newGuardedChangeService(harness, source, harness.sink)

				err := changeService.GuardFrameworkMatches(context.Background(), nil, stage, moment)

				if errorCodeOf(err) != "framework_not_proven" {
					t.Fatalf("err = %v, want framework_not_proven", err)
				}
				requireExitCode(t, err, 6)
				checks := frameworkChecks(t, harness.sink.Events)
				if len(checks) != 1 || checks[0].Result != "not_proven" || checks[0].Stage != stage || checks[0].Moment != moment {
					t.Errorf("events = %+v, want one not_proven for %s %s", checks, stage, moment)
				}
			})
		}
	}
}

// T5 (S01-061): when every piece of evidence agrees, every stage passes and saves one event with the result "ok".
func TestEveryStageSavesOneOkEventWhenTheFrameworkMatches(t *testing.T) {
	for _, stage := range checkedStages(t) {
		for _, moment := range frameworkMoments {
			t.Run(stage+" "+moment, func(t *testing.T) {
				harness, _ := signedN8nProject(t)
				changeService, _ := newGuardedChangeService(harness, &forcedEvidenceSource{}, harness.sink)

				err := changeService.GuardFrameworkMatches(context.Background(), nil, stage, moment)

				requireNoError(t, err, "GuardFrameworkMatches")
				checks := frameworkChecks(t, harness.sink.Events)
				if len(checks) != 1 || checks[0].Result != "ok" || checks[0].Expected != "n8n" || checks[0].Found != "n8n" ||
					checks[0].Stage != stage || checks[0].Moment != moment || !strings.Contains(checks[0].Source, forcedSourceName) {
					t.Errorf("events = %+v, want one ok event of %s %s that names n8n and the source", checks, stage, moment)
				}
			})
		}
	}
}

// T5 through the real phase wrapper: every stage that is a pipeline phase starts through StartPhase, so a forced
// mismatch at its start stops it with the state as it was, and no event but the mismatch is saved.
func TestAForcedMismatchAtTheStartOfEveryPhaseStopsItThroughStartPhase(t *testing.T) {
	for _, phaseGate := range sharedmodels.PipelinePhases() {
		if phaseGate.Phase == sharedmodels.PhaseIntake {
			continue // intake writes the contract, so it has no start check
		}
		stage := intake.FrameworkStageOfPhase(phaseGate.Phase)
		t.Run(string(phaseGate.Phase), func(t *testing.T) {
			harness, _ := signedN8nProject(t)
			source := &forcedEvidenceSource{forcedStage: stage, forcedMoment: intake.FrameworkCheckStart, forcedFramework: "python"}
			changeService, _ := newGuardedChangeService(harness, source, harness.sink)
			phaseService := intake.NewFrameworkCheckedPhaseService(harness.phaseService, changeService)
			before := snapshotProduct(t, harness)

			err := phaseService.StartPhase(phaseGate.Phase)

			if errorCodeOf(err) != "framework_mismatch" {
				t.Fatalf("err = %v, want framework_mismatch", err)
			}
			checks := frameworkChecks(t, harness.sink.Events)
			if len(checks) != 1 || checks[0].Result != "mismatch" || checks[0].Moment != intake.FrameworkCheckStart {
				t.Errorf("events = %+v, want one mismatch at the start", checks)
			}
			requireProductUnchanged(t, harness, before)
		})
	}
}

// T5 through the real phase wrapper: a forced mismatch at the end of a phase stops CompletePhase before the phase is
// marked passed. The result is not "done" and no file changes.
func TestAForcedMismatchAtTheEndOfEveryPhaseStopsItThroughCompletePhase(t *testing.T) {
	for _, phaseGate := range sharedmodels.PipelinePhases() {
		stage := intake.FrameworkStageOfPhase(phaseGate.Phase)
		t.Run(string(phaseGate.Phase), func(t *testing.T) {
			harness, _ := signedN8nProject(t)
			source := &forcedEvidenceSource{forcedStage: stage, forcedMoment: intake.FrameworkCheckEnd, forcedFramework: "python"}
			changeService, _ := newGuardedChangeService(harness, source, harness.sink)
			phaseService := intake.NewFrameworkCheckedPhaseService(harness.phaseService, changeService)
			before := snapshotProduct(t, harness)

			err := phaseService.CompletePhase(phaseGate.Phase)

			if errorCodeOf(err) != "framework_mismatch" {
				t.Fatalf("err = %v, want framework_mismatch", err)
			}
			checks := frameworkChecks(t, harness.sink.Events)
			if len(checks) != 1 || checks[0].Result != "mismatch" || checks[0].Moment != intake.FrameworkCheckEnd || checks[0].Stage != stage {
				t.Errorf("events = %+v, want one mismatch at the end of %s", checks, stage)
			}
			requireProductUnchanged(t, harness, before)
		})
	}
}

// T6 (S01-138): a project walks through every phase with a matching product. No phase starts or finishes without a
// saved framework_check: one at its start (not intake) and one at its end, each with the result "ok".
func TestNoPhaseFinishesWithoutASavedFrameworkCheck(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{withConfig: true})
	requireNoError(t, harness.config.SetPreferences(map[string]string{"framework": "n8n"}), "saving the login framework")
	intent := intakeSignableIntent()
	intent.Assumptions[0].Value = "n8n"
	intent.Target = &sharedmodels.ProductTarget{Framework: "n8n", Hosting: "n8n_self_hosted"}
	harness.saveSignedIntent(t, intent)
	changeService, _ := newGuardedChangeService(harness, &forcedEvidenceSource{}, harness.sink)
	phaseService := intake.NewFrameworkCheckedPhaseService(harness.phaseService, changeService)

	for _, phaseGate := range sharedmodels.PipelinePhases() {
		if phaseGate.Gate == "" {
			continue
		}
		stage := intake.FrameworkStageOfPhase(phaseGate.Phase)
		requireNoError(t, phaseService.StartPhase(phaseGate.Phase), "starting "+string(phaseGate.Phase))
		gate := sharedmodels.GateRecord{Gate: phaseGate.Gate, Decision: sharedmodels.GateDecisionApproved, DecidedBy: sharedmodels.GateDeciderUser}
		requireNoError(t, phaseService.RecordGate(gate), "approving "+string(phaseGate.Gate))
		eventsBeforeEnd := len(frameworkChecks(t, harness.sink.Events))
		requireNoError(t, phaseService.CompletePhase(phaseGate.Phase), "completing "+string(phaseGate.Phase))
		checks := frameworkChecks(t, harness.sink.Events)
		if len(checks) != eventsBeforeEnd+1 {
			t.Errorf("after completing %s: events = %+v, want one new event at the end of %s", phaseGate.Phase, checks, stage)
		} else if last := checks[len(checks)-1]; last.Stage != stage || last.Moment != intake.FrameworkCheckEnd || last.Result != "ok" {
			t.Errorf("after completing %s: last event = %+v, want an ok event at the end of %s", phaseGate.Phase, last, stage)
		}
		if phaseGate.Phase != sharedmodels.PhaseIntake && !hasFrameworkCheck(checks, stage, intake.FrameworkCheckStart) {
			t.Errorf("%s finished without a saved check at its start", stage)
		}
	}
}

// hasFrameworkCheck reports whether a check of the stage and moment was saved.
func hasFrameworkCheck(checks []types.FrameworkCheckData, stage string, moment string) bool {
	for _, check := range checks {
		if check.Stage == stage && check.Moment == moment {
			return true
		}
	}
	return false
}

// T6 (S01-074, S01-138): a stage whose event cannot be saved fails, at its start and at its end, also when the
// framework is right. The stage does not start, or does not finish, and no file changes.
func TestAStageWhoseCheckCannotBeSavedFails(t *testing.T) {
	for _, stage := range checkedStages(t) {
		for _, moment := range frameworkMoments {
			t.Run(stage+" "+moment, func(t *testing.T) {
				harness, _ := signedN8nProject(t)
				sink := failOnFrameworkCheckSink{inner: harness.sink}
				changeService, _ := newGuardedChangeService(harness, &forcedEvidenceSource{}, sink)
				before := snapshotProduct(t, harness)

				err := changeService.GuardFrameworkMatches(context.Background(), nil, stage, moment)

				if err == nil {
					t.Fatal("the guard passed although its event could not be saved")
				}
				if errorCodeOf(err) == "framework_mismatch" {
					t.Errorf("err = %v, want the failure to save, not a mismatch", err)
				}
				requireProductUnchanged(t, harness, before)
			})
		}
	}
}

// T6 through the phase wrapper: with a sink that loses the event, a phase neither starts nor finishes.
func TestAPhaseWhoseCheckCannotBeSavedNeitherStartsNorFinishes(t *testing.T) {
	harness, _ := signedN8nProject(t)
	changeService, _ := newGuardedChangeService(harness, &forcedEvidenceSource{}, failOnFrameworkCheckSink{inner: harness.sink})
	phaseService := intake.NewFrameworkCheckedPhaseService(harness.phaseService, changeService)
	before := snapshotProduct(t, harness)

	startError := phaseService.StartPhase(sharedmodels.PhaseVerify)
	endError := phaseService.CompletePhase(sharedmodels.PhaseBuild)

	if startError == nil || endError == nil {
		t.Errorf("start err = %v, end err = %v; want both to fail", startError, endError)
	}
	requireProductUnchanged(t, harness, before)
}

// S01-062, S01-011: config.json is the first evidence of every stage, and it is the existing check that is extended,
// not a second one. A manual change asks the person once. With a yes the contract is signed again and the stage goes
// on with one saved check; with a no or nobody it stops once, with one saved check that names config.json.
func TestAChangedConfigIsAskedOnceAndRefusedOnceAndSavedOnce(t *testing.T) {
	t.Run("no person", func(t *testing.T) {
		harness, _ := signedN8nProject(t)
		editFrameworkInConfig(t, harness, "crewai")
		changeService, _ := newGuardedChangeService(harness, nil, harness.sink)

		err := changeService.GuardFrameworkMatches(context.Background(), nil, "verify", intake.FrameworkCheckStart)

		if errorCodeOf(err) != "framework_mismatch" {
			t.Fatalf("err = %v, want framework_mismatch", err)
		}
		checks := frameworkChecks(t, harness.sink.Events)
		if len(checks) != 1 || checks[0].Result != "mismatch" || checks[0].Expected != "n8n" || checks[0].Found != "crewai" || checks[0].Source != "config.json" {
			t.Errorf("events = %+v, want one mismatch: expected n8n, found crewai in config.json", checks)
		}
	})
	t.Run("a person says no", func(t *testing.T) {
		harness, _ := signedN8nProject(t)
		editFrameworkInConfig(t, harness, "crewai")
		changeService, _ := newGuardedChangeService(harness, nil, harness.sink)
		prompter := &frameworkChangePrompter{answer: sharedmodels.ConfirmAnswerNo}

		err := changeService.GuardFrameworkMatches(context.Background(), prompter, "verify", intake.FrameworkCheckStart)

		if errorCodeOf(err) != "framework_mismatch" || len(prompter.questions) != 1 {
			t.Errorf("err = %v after %d questions, want framework_mismatch after exactly one", err, len(prompter.questions))
		}
		if checks := frameworkChecks(t, harness.sink.Events); len(checks) != 1 || checks[0].Result != "mismatch" {
			t.Errorf("events = %+v, want one mismatch", checks)
		}
	})
	t.Run("a person says yes", func(t *testing.T) {
		harness, _ := signedN8nProject(t)
		editFrameworkInConfig(t, harness, "crewai")
		changeService, _ := newGuardedChangeService(harness, nil, harness.sink)
		prompter := &frameworkChangePrompter{answer: sharedmodels.ConfirmAnswerYes}

		err := changeService.GuardFrameworkMatches(context.Background(), prompter, "verify", intake.FrameworkCheckStart)

		requireNoError(t, err, "GuardFrameworkMatches")
		if len(prompter.questions) != 1 {
			t.Errorf("asked %d questions, want exactly one", len(prompter.questions))
		}
		checks := frameworkChecks(t, harness.sink.Events)
		if len(checks) != 1 || checks[0].Result != "ok" || checks[0].Expected != "crewai" {
			t.Errorf("events = %+v, want one ok check for the contract that was signed again for crewai", checks)
		}
	})
}

// D104 (S01-075): missing evidence that the source tolerates (an older deployed product) is a warning. The stage
// goes on, the event says "warning", the warning is logged, and nothing is repaired.
func TestToleratedMissingEvidenceIsAWarningAndTheStageGoesOn(t *testing.T) {
	harness, _ := signedN8nProject(t)
	source := &forcedEvidenceSource{warnings: []string{"exports/n8n has no label and no spec hash: made before slice 5"}}
	changeService, logOutput := newGuardedChangeService(harness, source, harness.sink)
	before := snapshotProduct(t, harness)

	err := changeService.GuardFrameworkMatches(context.Background(), nil, "run", intake.FrameworkCheckStart)

	requireNoError(t, err, "GuardFrameworkMatches")
	checks := frameworkChecks(t, harness.sink.Events)
	if len(checks) != 1 || checks[0].Result != "warning" {
		t.Errorf("events = %+v, want one event with the result warning", checks)
	}
	if !strings.Contains(logOutput.String(), "level=WARN") || !strings.Contains(logOutput.String(), "made before slice 5") {
		t.Errorf("log = %q, want the warning", logOutput.String())
	}
	requireProductUnchanged(t, harness, before)
}

// S01-007, S01-065, S01-011: the spec.yaml check of slice 4 is the design evidence, and it is extended, not doubled.
// A spec for another target stops a stage that works from the spec once, and saves one event that names expected,
// found and the file.
func TestASpecForAnotherTargetIsOneRefusalAndOneSavedCheck(t *testing.T) {
	harness, _ := signedN8nProject(t)
	saveSpecForTarget(t, harness, &sharedmodels.ProductTarget{Framework: "crewai", Hosting: sharedmodels.HostingThisComputer})
	changeService := intake.NewFrameworkChangeService(types.IntakeDependencies{
		PhaseService: harness.phaseService, IntentService: harness.intentService, IntentRepository: harness.intentRepository,
		EventSink: harness.sink, Config: harness.config, SpecRepository: designrepositories.NewSpecRepository(harness.memoryStore),
	}, testutil.DiscardLogger(), testutil.FixedClock())

	err := changeService.GuardFrameworkMatches(context.Background(), nil, "verify", intake.FrameworkCheckStart)

	if errorCodeOf(err) != "framework_mismatch" || !strings.Contains(err.Error(), ".forge/spec.yaml") {
		t.Fatalf("err = %v, want framework_mismatch naming .forge/spec.yaml", err)
	}
	checks := frameworkChecks(t, harness.sink.Events)
	if len(checks) != 1 || checks[0].Result != "mismatch" || checks[0].Expected != "n8n" || checks[0].Found != "crewai" || !strings.Contains(checks[0].Source, "spec.yaml") {
		t.Errorf("events = %+v, want one mismatch: expected n8n, found crewai, source spec.yaml", checks)
	}
}

// S01-063: when the contract is signed the target and the assumption slot are compared. Two different values in one
// file stop the stage and name intent.yaml.
func TestAContractWhoseTargetAndSlotDifferStopsTheSigningStage(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{withConfig: true})
	requireNoError(t, harness.config.SetPreferences(map[string]string{"framework": "n8n"}), "saving the login framework")
	intent := intakeSignableIntent()
	intent.Assumptions[0].Value = "python"
	intent.Target = &sharedmodels.ProductTarget{Framework: "n8n", Hosting: "n8n_self_hosted"}
	harness.saveSignedIntent(t, intent)
	changeService, _ := newGuardedChangeService(harness, nil, harness.sink)

	err := changeService.GuardFrameworkMatches(context.Background(), nil, "sign", intake.FrameworkCheckEnd)

	if errorCodeOf(err) != "framework_mismatch" || !strings.Contains(err.Error(), "intent.yaml") {
		t.Fatalf("err = %v, want framework_mismatch naming intent.yaml", err)
	}
	checks := frameworkChecks(t, harness.sink.Events)
	if len(checks) != 1 || checks[0].Expected != "n8n" || checks[0].Found != "python" || checks[0].Result != "mismatch" {
		t.Errorf("events = %+v, want one mismatch: expected n8n, found python", checks)
	}
}

// phaseServiceThatStarts accepts every start and every completion, so a table can walk over every phase.
type phaseServiceThatStarts struct{ types.PhaseService }

func (phaseServiceThatStarts) StartPhase(sharedmodels.ProjectPhase) error    { return nil }
func (phaseServiceThatStarts) CompletePhase(sharedmodels.ProjectPhase) error { return nil }

// S01-019: every stage that starts says "Framework: n8n (from your login)" once.
func TestEveryStageAnnouncesTheFrameworkFromTheLoginOnce(t *testing.T) {
	for _, phaseGate := range sharedmodels.PipelinePhases() {
		if phaseGate.Phase == sharedmodels.PhaseIntake {
			continue
		}
		t.Run(string(phaseGate.Phase), func(t *testing.T) {
			harness, _ := signedN8nProject(t)
			changeService, _ := newGuardedChangeService(harness, &forcedEvidenceSource{}, harness.sink)
			phaseService := intake.NewFrameworkCheckedPhaseService(phaseServiceThatStarts{}, changeService)

			requireNoError(t, phaseService.StartPhase(phaseGate.Phase), "starting "+string(phaseGate.Phase))

			lines := frameworkNotices(t, harness.sink.Events)
			if len(lines) != 1 || lines[0] != "Framework: n8n (from your login)" {
				t.Errorf("announced %v, want the one framework line", lines)
			}
		})
	}
}

// S01-019: a direct stage check at its start says which framework it works for, once.
func TestAStageCheckAtItsStartAnnouncesTheFramework(t *testing.T) {
	harness, _ := signedN8nProject(t)
	changeService, _ := newGuardedChangeService(harness, &forcedEvidenceSource{}, harness.sink)

	requireNoError(t, changeService.GuardFrameworkMatches(context.Background(), nil, "research", intake.FrameworkCheckStart), "GuardFrameworkMatches")

	lines := frameworkNotices(t, harness.sink.Events)
	if len(lines) != 1 || lines[0] != "Framework: n8n (from your login)" {
		t.Errorf("announced %v, want the one framework line", lines)
	}
}

// S01-138: continuing a phase checks it again but saves no second start event.
func TestContinuingAPhaseSavesNoSecondStartCheck(t *testing.T) {
	harness, _ := signedN8nProject(t)
	changeService, _ := newGuardedChangeService(harness, &forcedEvidenceSource{}, harness.sink)
	phaseService := intake.NewFrameworkCheckedPhaseService(harness.phaseService, changeService)
	requireNoError(t, phaseService.StartPhase(sharedmodels.PhaseVerify), "starting verify")

	requireNoError(t, phaseService.ContinuePhase(sharedmodels.PhaseVerify), "continuing verify")

	checks := frameworkChecks(t, harness.sink.Events)
	startCount := 0
	for _, check := range checks {
		if check.Stage == "verify" && check.Moment == intake.FrameworkCheckStart {
			startCount++
		}
	}
	if startCount != 1 {
		t.Errorf("saved %d verify start checks, want one: %+v", startCount, checks)
	}
}

// S01-138: a mismatch whose event cannot be saved fails with the save error, never a silent pass.
func TestAMismatchWhoseEventCannotBeSavedFailsWithTheSaveError(t *testing.T) {
	harness, _ := signedN8nProject(t)
	source := &forcedEvidenceSource{forcedStage: "verify", forcedMoment: intake.FrameworkCheckStart, forcedFramework: "python"}
	sink := failOnFrameworkCheckSink{inner: harness.sink}
	changeService, _ := newGuardedChangeService(harness, source, sink)

	err := changeService.GuardFrameworkMatches(context.Background(), nil, "verify", intake.FrameworkCheckStart)

	if errorCodeOf(err) != "framework_check_not_saved" {
		t.Errorf("err = %v, want framework_check_not_saved", err)
	}
}

// D63, D75, D104: a live run with an unreadable contract still reads the product and deployment evidence and saves a
// warning check; it stops when that evidence names another framework.
func TestARunWithoutAReadableContractStillChecksTheProductAndSavesAWarning(t *testing.T) {
	harness, _ := signedN8nProject(t)
	requireNoError(t, harness.memoryStore.DeleteFile("intent.yaml"), "deleting intent.yaml")
	changeService, _ := newGuardedChangeService(harness, &forcedEvidenceSource{}, harness.sink)

	err := changeService.GuardFrameworkMatches(context.Background(), nil, "run", intake.FrameworkCheckStart)

	requireNoError(t, err, "the run without a contract")
	checks := frameworkChecks(t, harness.sink.Events)
	if len(checks) != 1 || checks[0].Result != "warning" || checks[0].Expected != "n8n" || !strings.Contains(checks[0].Source, forcedSourceName) {
		t.Errorf("events = %+v, want one warning that names the deployment evidence", checks)
	}
}

// disagreeingEvidenceSource returns evidence that names two frameworks, as a changed product under a deployment does.
type disagreeingEvidenceSource struct{}

func (disagreeingEvidenceSource) CollectFrameworkEvidence(stage string, _ string) (intake.FrameworkEvidenceBatch, error) {
	return intake.FrameworkEvidenceBatch{Evidence: []intake.FrameworkEvidence{
		{Stage: stage, Source: "deployment.json", Framework: "typescript"},
		{Stage: stage, Source: "package.json", Framework: "python"},
	}}, nil
}

// D104: even without a readable contract, evidence that names another framework stops the live run.
func TestARunWithoutAReadableContractStopsWhenTheProductDisagreesWithTheDeployment(t *testing.T) {
	harness, _ := signedN8nProject(t)
	requireNoError(t, harness.memoryStore.DeleteFile("intent.yaml"), "deleting intent.yaml")
	changeService, _ := newGuardedChangeService(harness, disagreeingEvidenceSource{}, harness.sink)

	err := changeService.GuardFrameworkMatches(context.Background(), nil, "run", intake.FrameworkCheckStart)

	if errorCodeOf(err) != "framework_mismatch" {
		t.Errorf("err = %v, want framework_mismatch", err)
	}
}

// S01-138, D120: a report start without a signed contract is not proven and still saves its event (one per call).
func TestReportStartWithoutASignedContractSavesANotProvenEvent(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{withConfig: true})
	changeService, _ := newGuardedChangeService(harness, &forcedEvidenceSource{}, harness.sink)

	err := changeService.GuardFrameworkMatches(context.Background(), nil, "report", intake.FrameworkCheckStart)

	requireNoError(t, err, "report start without a signed contract")
	checks := frameworkChecks(t, harness.sink.Events)
	if len(checks) != 1 || checks[0].Stage != "report" || checks[0].Moment != intake.FrameworkCheckStart ||
		checks[0].Result != "not_proven" || checks[0].Source != "intent.yaml" {
		t.Errorf("events = %+v, want one not_proven report start event from intent.yaml", checks)
	}
}
