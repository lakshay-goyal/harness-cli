package design_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/types"
)

// designRepairEvents returns the payload of every repair event the design run sent.
func designRepairEvents(t *testing.T, harness *designTestHarness) []types.RepairData {
	t.Helper()
	repairs := []types.RepairData{}
	for _, event := range harness.eventSink.Events {
		if event.Type != eventadapters.EventTypeRepair {
			continue
		}
		var repair types.RepairData
		requireNoError(t, json.Unmarshal(event.Data, &repair), "decode the repair event")
		repairs = append(repairs, repair)
	}
	return repairs
}

// Feature 012 slice 2 (D91 point 7): a proposal that is asked again leaves one repair event with its first problem.
func TestProposeVariantsSendsARepairEventForABadProposal(t *testing.T) {
	harness := newDesignTestHarness(t)
	harness.coreAdapter.replies[designmodels.VariantLetterB] = []designCoreReply{{
		structuredOutput: designMutatedProposalJSON(t, designmodels.VariantLetterB, func(proposal *designmodels.VariantProposal) { proposal.Title = "" }),
	}}
	harness.coreAdapter.replies["b-repair"] = []designCoreReply{{structuredOutput: designTestValidProposalJSON(t, designmodels.VariantLetterB)}}

	_, err := harness.newService().ProposeVariants(context.Background(), 2)

	requireNoError(t, err, "ProposeVariants")
	repairs := designRepairEvents(t, harness)
	if len(repairs) != 1 || repairs[0].Attempt != 1 || !strings.HasPrefix(repairs[0].Cause, "variant b: ") {
		t.Errorf("expected one repair event for variant b, attempt 1, got %+v", repairs)
	}
}

// Feature 012 slice 2 (D91 point 7): a lint repair leaves one repair event too; a variant that passes leaves none.
func TestProposeVariantsSendsARepairEventForALintError(t *testing.T) {
	harness := newDesignTestHarness(t)
	harness.lintService.errorCountByPath["variants/a/spec.yaml"] = 1
	harness.lintService.passesOnRelint = true

	_, err := harness.newService().ProposeVariants(context.Background(), 2)

	requireNoError(t, err, "ProposeVariants")
	repairs := designRepairEvents(t, harness)
	if len(repairs) != 1 || repairs[0].Attempt != 1 || !strings.Contains(repairs[0].Cause, "missing idempotency key") {
		t.Errorf("expected one repair event with the lint error, attempt 1, got %+v", repairs)
	}
}

// Feature 012 slice 2 (D91 point 2): a cancelled design run uses CancelPhase, so its phase_finished says cancelled.
func TestProposeVariantsCancelsThePhaseWhenTheUserStops(t *testing.T) {
	harness := newDesignTestHarness(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	harness.coreAdapter.replies["b"] = []designCoreReply{{cancel: cancel}}

	_, err := harness.newService().ProposeVariants(ctx, 3)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if !slices.Contains(*harness.phaseService.callOrder, "CancelPhase design") {
		t.Errorf("expected CancelPhase design, got %v", *harness.phaseService.callOrder)
	}
}
