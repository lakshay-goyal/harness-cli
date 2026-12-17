package verify_test

import (
	"context"
	"encoding/json"
	"testing"

	verify "harness_cli/internal/services/verify"
	"harness_cli/internal/types"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/requests"
	"harness_cli/internal/testutil"
)

// S08-017 (D102 m7): verify sends progress for every layer it finishes.
func TestVerifySendsProgressForItsLayers(t *testing.T) {
	fixture := newVerifyLadderServiceFixture(t)
	if err := designrepositories.NewSpecRepository(fixture.forgeStore).SaveSpec(designmodels.DefaultSpecPath, fixture.spec); err != nil {
		t.Fatal(err)
	}
	if err := intakerepositories.NewIntentRepository(fixture.forgeStore).SaveIntent(fixture.intent); err != nil {
		t.Fatal(err)
	}
	dependencies := fixture.dependencies()
	sink := &testutil.RecordingEventSink{}
	dependencies.EventSink = sink
	dependencies.EventRunID = func() string { return "run-verify-progress" }
	service, err := verify.NewVerifyService(dependencies)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := service.RunVerification(context.Background(), requests.VerifyRequest{}); err != nil {
		t.Fatalf("expected a passing verification, got %v", err)
	}

	progresses := []types.ProgressData{}
	for _, event := range sink.Events {
		if event.Type != eventadapters.EventTypeProgress {
			continue
		}
		var data types.ProgressData
		if err := json.Unmarshal(event.Data, &data); err != nil {
			t.Fatalf("bad progress data %s: %v", event.Data, err)
		}
		progresses = append(progresses, data)
	}
	if len(progresses) < 5 {
		t.Fatalf("expected at least 5 layer progress events, got %+v", progresses)
	}
	for index, progress := range progresses[:5] {
		if progress.Label != "verify layers" || progress.Done != index+1 || progress.Total != 5 {
			t.Errorf("progress %d: expected verify layers %d/5, got %+v", index, index+1, progress)
		}
	}
}

// S08-017 (m2): the fast path still reports every skipped layer as done progress.
func TestVerifyFastPathSendsProgressForAllFiveLayers(t *testing.T) {
	fixture := newVerifyLadderServiceFixture(t)
	fixture.spec = verifyLadderReadOnlySpec()
	if err := designrepositories.NewSpecRepository(fixture.forgeStore).SaveSpec(designmodels.DefaultSpecPath, fixture.spec); err != nil {
		t.Fatal(err)
	}
	if err := intakerepositories.NewIntentRepository(fixture.forgeStore).SaveIntent(fixture.intent); err != nil {
		t.Fatal(err)
	}
	dependencies := fixture.dependencies()
	sink := &testutil.RecordingEventSink{}
	dependencies.EventSink = sink
	dependencies.EventRunID = func() string { return "run-verify-progress" }
	service, err := verify.NewVerifyService(dependencies)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := service.RunVerification(context.Background(), requests.VerifyRequest{}); err != nil {
		t.Fatalf("expected a passing verification, got %v", err)
	}

	progresses := []types.ProgressData{}
	for _, event := range sink.Events {
		if event.Type != eventadapters.EventTypeProgress {
			continue
		}
		var data types.ProgressData
		if err := json.Unmarshal(event.Data, &data); err != nil {
			t.Fatalf("bad progress data %s: %v", event.Data, err)
		}
		progresses = append(progresses, data)
	}
	if len(progresses) != 5 {
		t.Fatalf("expected progress for all 5 layers, got %+v", progresses)
	}
	for index, progress := range progresses {
		if progress.Label != "verify layers" || progress.Done != index+1 || progress.Total != 5 {
			t.Errorf("progress %d: expected verify layers %d/5, got %+v", index, index+1, progress)
		}
	}
}

// R-6: a partial run reports progress against only the layers it covers.
func TestVerifyPartialRunProgressUsesTheCoveredLayersAsTotal(t *testing.T) {
	for _, testCase := range []struct {
		topLayer     string
		expectedDone int
	}{
		{topLayer: "L1", expectedDone: 2},
		{topLayer: "L3", expectedDone: 4},
	} {
		t.Run(testCase.topLayer, func(t *testing.T) {
			fixture := newVerifyLadderServiceFixture(t)
			if err := designrepositories.NewSpecRepository(fixture.forgeStore).SaveSpec(designmodels.DefaultSpecPath, fixture.spec); err != nil {
				t.Fatal(err)
			}
			if err := intakerepositories.NewIntentRepository(fixture.forgeStore).SaveIntent(fixture.intent); err != nil {
				t.Fatal(err)
			}
			dependencies := fixture.dependencies()
			sink := &testutil.RecordingEventSink{}
			dependencies.EventSink = sink
			dependencies.EventRunID = func() string { return "run-verify-progress" }
			service, err := verify.NewVerifyService(dependencies)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := service.RunVerification(context.Background(), requests.VerifyRequest{TopLayer: testCase.topLayer}); err != nil {
				t.Fatalf("expected a passing verification, got %v", err)
			}

			progresses := []types.ProgressData{}
			for _, event := range sink.Events {
				if event.Type != eventadapters.EventTypeProgress {
					continue
				}
				var data types.ProgressData
				if err := json.Unmarshal(event.Data, &data); err != nil {
					t.Fatal(err)
				}
				progresses = append(progresses, data)
			}
			if len(progresses) != testCase.expectedDone {
				t.Fatalf("expected %d progress events, got %+v", testCase.expectedDone, progresses)
			}
			for index, progress := range progresses {
				if progress.Done != index+1 || progress.Total != testCase.expectedDone {
					t.Errorf("progress %d: expected %d/%d, got %+v", index, index+1, testCase.expectedDone, progress)
				}
			}
		})
	}
}
