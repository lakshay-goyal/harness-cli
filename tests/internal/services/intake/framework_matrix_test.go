package intake_test

import (
	"bytes"
	"context"
	"strings"
	"testing"

	intake "harness_cli/internal/services/intake"
	"harness_cli/internal/types"

	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/testutil"
)

// The matrix of the second review (D75): config.json × contract × old copies. For every cell it checks whether the run
// and the stage check go on or stop, what is written to config.json, and whether the written-back notice appears.
// The old copy never changes an outcome, because a signed contract or a contract file always beats it.

const writtenBackNoticeText = "No framework was saved in .forge/config.json"

// matrixConfigState is one state of config.json; setup puts the store in it.
type matrixConfigState struct {
	name     string
	text     string // the file; "" means missing
	readOnly bool   // saving fails
}

// matrixContract is one state of the contract and what each check must do with it.
type matrixContract struct {
	name         string
	prepare      func(t *testing.T, harness *intakeTestHarness)
	runStops     map[string]bool // by config state name; missing = goes on
	stageStops   map[string]bool
	canWriteBack bool // a signed contract that fits: a blank config gets the framework back
}

func matrixContracts() []matrixContract {
	signed := func(withTarget bool) func(t *testing.T, harness *intakeTestHarness) {
		return func(t *testing.T, harness *intakeTestHarness) {
			t.Helper()
			intent := intakeSignableIntent()
			intent.Assumptions[0].Value = "typescript"
			if withTarget {
				intent.Target = &sharedmodels.ProductTarget{Framework: "typescript", Hosting: sharedmodels.HostingThisComputer}
			}
			harness.saveSignedIntent(t, intent)
			saveSpecForTarget(t, harness, intent.Target)
		}
	}
	allConfigs := []string{"right", "other", "blank", "missing", "broken", "read-only blank"}
	stopsFor := func(names ...string) map[string]bool {
		stops := map[string]bool{}
		for _, name := range names {
			stops[name] = true
		}
		return stops
	}
	everything := stopsFor(allConfigs...)
	return []matrixContract{
		{name: "signed with target", prepare: signed(true), runStops: stopsFor("other"),
			stageStops: stopsFor("other", "broken", "read-only blank"), canWriteBack: true},
		// D62: without a target a different config.json does not stop a run, but it stops a stage.
		{name: "signed without target", prepare: signed(false), runStops: stopsFor(),
			stageStops: stopsFor("other", "broken", "read-only blank"), canWriteBack: true},
		{name: "unsigned draft", prepare: func(t *testing.T, harness *intakeTestHarness) {
			t.Helper()
			harness.saveIntent(t, intakeSignableIntent())
		}, runStops: stopsFor(), stageStops: stopsFor()},
		{name: "broken file", prepare: func(t *testing.T, harness *intakeTestHarness) {
			t.Helper()
			requireNoError(t, harness.memoryStore.WriteFile("intent.yaml", []byte("<<<<<<< HEAD\n: : :\n")), "breaking intent.yaml")
		}, runStops: stopsFor(), stageStops: everything},
		{name: "target edited by hand", prepare: func(t *testing.T, harness *intakeTestHarness) {
			t.Helper()
			signed(true)(t, harness)
			editIntent(t, harness, func(intent *intakemodels.IntentContract) { intent.Target.Framework = "crewai" })
		}, runStops: everything, stageStops: everything},
	}
}

func matrixConfigStates(copyName string) []matrixConfigState {
	copied := map[string]string{"none": "", "same": "typescript", "other": "python"}[copyName]
	body := func(framework string) string {
		text := `{"schema_version":1,"answers":[],"decisions":[]`
		if framework != "" {
			text = `{"schema_version":1,"framework":"` + framework + `","answers":[],"decisions":[]`
		}
		if copied != "" {
			text = strings.Replace(text, `"answers":[]`, `"preferences":{"framework":"`+copied+`"},"answers":[]`, 1)
		}
		return text + "}"
	}
	return []matrixConfigState{
		{name: "right", text: body("typescript")},
		{name: "other", text: body("crewai")},
		{name: "blank", text: body("")},
		{name: "missing"},
		{name: "broken", text: `{"schema_version":1,"framework":"typescript",}`},
		{name: "read-only blank", text: body(""), readOnly: true},
	}
}

func countWrittenBackNotices(harness *intakeTestHarness) int {
	count := 0
	for _, event := range harness.sink.Events {
		if strings.Contains(string(event.Data), writtenBackNoticeText) {
			count++
		}
	}
	return count
}

// matrixService builds the framework check on the harness; read-only makes saving config.json fail.
func matrixService(harness *intakeTestHarness, readOnly bool) types.FrameworkChangeService {
	config := harness.config
	if readOnly {
		config = writeFailingConfig{harness.config}
	}
	return intake.NewFrameworkChangeService(types.IntakeDependencies{
		PhaseService: harness.phaseService, IntentService: harness.intentService, IntentRepository: harness.intentRepository,
		EventSink: harness.sink, Config: config, SpecRepository: designrepositories.NewSpecRepository(harness.memoryStore),
	}, testutil.DiscardLogger(), testutil.FixedClock())
}

func TestTheFrameworkMatrixOfConfigContractAndOldCopies(t *testing.T) {
	for _, contract := range matrixContracts() {
		for _, copyName := range []string{"none", "same", "other"} {
			for _, config := range matrixConfigStates(copyName) {
				if config.name == "missing" && copyName != "none" || config.name == "broken" && copyName != "none" {
					continue // a missing or broken file has no copies
				}
				for _, atRun := range []bool{true, false} {
					name := contract.name + " / config " + config.name + " / copy " + copyName
					if atRun {
						name += " / run"
					} else {
						name += " / stage"
					}
					t.Run(name, func(t *testing.T) {
						harness := newTestIntakeService(t, intakeTestOptions{withConfig: true})
						contract.prepare(t, harness)
						if config.text == "" {
							requireNoError(t, harness.memoryStore.DeleteFile("config.json"), "deleting config.json")
						} else {
							requireNoError(t, harness.memoryStore.WriteFile("config.json", []byte(config.text)), "writing config.json")
						}
						before, _ := harness.memoryStore.ReadFile("config.json")
						service := matrixService(harness, config.readOnly)

						var err error
						wantStop := contract.stageStops[config.name]
						if atRun {
							err = service.CheckFrameworkBeforeRun("typescript")
							wantStop = contract.runStops[config.name]
						} else {
							err = service.CheckFrameworkBeforeStage(context.Background(), nil)
						}

						if (err != nil) != wantStop {
							t.Fatalf("err = %v, want stop = %v", err, wantStop)
						}
						after, _ := harness.memoryStore.ReadFile("config.json")
						blankAndWritable := (config.name == "blank" || config.name == "missing") && contract.canWriteBack
						if blankAndWritable && !wantStop {
							if saved := configProjectOf(t, harness); saved.Framework != "typescript" {
								t.Errorf("config framework = %q, want the signed typescript written back", saved.Framework)
							}
							if got := countWrittenBackNotices(harness); got != 1 {
								t.Errorf("written-back notices = %d, want 1", got)
							}
							return
						}
						if !bytes.Equal(before, after) {
							t.Errorf("config.json was written: %s", after)
						}
						if got := countWrittenBackNotices(harness); got != 0 {
							t.Errorf("written-back notices = %d, want none", got)
						}
					})
				}
			}
		}
	}
}
