package shared_test

import (
	"strings"
	"testing"

	shared "harness_cli/internal/services/shared"
)

const eventOrderURL = "https://docs.example/a"

// The host sends the tool_call event before the gate asks about the same call, so the first call is allowed
// and its result is saved for a later repeat.
func TestToolBudgetAllowsCallWhenToolCallEventComesBeforeTheGateCheck(t *testing.T) {
	budget := shared.NewToolBudget(toolBudgetOptions())
	budget.ObserveToolCall("id1", "read_page", webFetchInput(eventOrderURL))

	first, _ := budget.CheckToolCall("read_page", webFetchInput(eventOrderURL))
	if !first.Allow {
		t.Fatalf("the first call must be allowed, got %+v", first)
	}
	budget.ObserveToolResult("id1", false, "saved page text")

	later, _ := budget.CheckToolCall("read_page", webFetchInput(eventOrderURL))
	if later.Allow || !strings.Contains(later.Reason, "You already have this.") || !strings.Contains(later.Reason, "saved page text") {
		t.Errorf("expected the repeat with the saved text, got %+v", later)
	}
}

// A real fetch error of an allowed call still marks the input failed.
func TestToolBudgetMarksFailedInputAfterAllowedCallErrorInHostOrder(t *testing.T) {
	budget := shared.NewToolBudget(toolBudgetOptions())
	budget.ObserveToolCall("id1", "read_page", webFetchInput(eventOrderURL))
	first, _ := budget.CheckToolCall("read_page", webFetchInput(eventOrderURL))
	if !first.Allow {
		t.Fatalf("the first call must be allowed, got %+v", first)
	}
	budget.ObserveToolResult("id1", true, "fetch failed")

	later, _ := budget.CheckToolCall("read_page", webFetchInput(eventOrderURL))

	if later.Allow || !strings.Contains(later.Reason, "This failed before") {
		t.Errorf("expected the failed-before refusal, got %+v", later)
	}
}

// Two identical calls in one message: the second is a repeat, and its denial result must not mark the URL failed.
func TestToolBudgetDeniedParallelRepeatResultDoesNotMarkInputFailed(t *testing.T) {
	budget := shared.NewToolBudget(toolBudgetOptions())
	budget.ObserveToolCall("id1", "read_page", webFetchInput(eventOrderURL))
	budget.ObserveToolCall("id2", "read_page", webFetchInput(eventOrderURL))
	first, _ := budget.CheckToolCall("read_page", webFetchInput(eventOrderURL))
	second, _ := budget.CheckToolCall("read_page", webFetchInput(eventOrderURL))
	if !first.Allow || second.Allow {
		t.Fatalf("expected allow then repeat deny, got %+v and %+v", first, second)
	}

	budget.ObserveToolResult("id2", true, second.Reason)
	budget.ObserveToolResult("id1", false, "real page text")

	later, _ := budget.CheckToolCall("read_page", webFetchInput(eventOrderURL))
	if later.Allow || !strings.Contains(later.Reason, "You already have this.") || !strings.Contains(later.Reason, "real page text") {
		t.Errorf("expected a repeat with the saved text, got %+v", later)
	}
}

// A budget denial's own error result must not make a later call "failed before".
func TestToolBudgetDenialErrorResultIsNotAFailedFetch(t *testing.T) {
	budget := shared.NewToolBudget(toolBudgetOptions())
	budget.ObserveToolCall("id1", "read_page", webFetchInput(eventOrderURL))
	first, _ := budget.CheckToolCall("read_page", webFetchInput(eventOrderURL))
	budget.ObserveToolResult("id1", false, "page text")
	budget.ObserveToolCall("id2", "read_page", webFetchInput(eventOrderURL))
	denied, _ := budget.CheckToolCall("read_page", webFetchInput(eventOrderURL))
	if !first.Allow || denied.Allow {
		t.Fatalf("expected allow then repeat deny, got %+v and %+v", first, denied)
	}
	budget.ObserveToolResult("id2", true, denied.Reason)

	later, _ := budget.CheckToolCall("read_page", webFetchInput(eventOrderURL))

	if strings.Contains(later.Reason, "This failed before") {
		t.Errorf("a denial result must not mark the input failed, got %+v", later)
	}
}

// The allowed call's real error arrives before the parallel denial's error: the URL ends "failed before"
// and nothing stays in flight.
func TestToolBudgetAllowedErrorBeforeParallelDenialStillMarksFailed(t *testing.T) {
	budget := shared.NewToolBudget(toolBudgetOptions())
	budget.ObserveToolCall("id1", "read_page", webFetchInput(eventOrderURL))
	budget.ObserveToolCall("id2", "read_page", webFetchInput(eventOrderURL))
	first, _ := budget.CheckToolCall("read_page", webFetchInput(eventOrderURL))
	second, _ := budget.CheckToolCall("read_page", webFetchInput(eventOrderURL))
	if !first.Allow || second.Allow {
		t.Fatalf("expected allow then repeat deny, got %+v and %+v", first, second)
	}

	budget.ObserveToolResult("id1", true, "fetch failed")
	budget.ObserveToolResult("id2", true, second.Reason)

	later, _ := budget.CheckToolCall("read_page", webFetchInput(eventOrderURL))
	if later.Allow || !strings.Contains(later.Reason, "This failed before") {
		t.Errorf("expected the failed-before refusal, got %+v", later)
	}
}

// A call the gate refused by another rule never reaches CheckCall, and its result must be ignored.
func TestToolBudgetIgnoresResultOfCallRefusedByTheGate(t *testing.T) {
	budget := shared.NewToolBudget(toolBudgetOptions())
	budget.ObserveToolCall("id1", "read_page", webFetchInput(eventOrderURL))
	budget.RecordRefusal("read_page")

	budget.ObserveToolResult("id1", true, "refused by the gate")

	next, _ := budget.CheckToolCall("read_page", webFetchInput(eventOrderURL))
	if !next.Allow {
		t.Errorf("a gate refusal must not mark the input failed, got %+v", next)
	}
}

// Scripted order is Check then Observe, and denied calls are never observed. Nothing may leak or stick.
func TestToolBudgetScriptedOrderWithDenialLeavesNothingStuck(t *testing.T) {
	budget := shared.NewToolBudget(toolBudgetOptions())
	first, _ := budget.CheckToolCall("read_page", webFetchInput(eventOrderURL))
	denied, _ := budget.CheckToolCall("read_page", webFetchInput(eventOrderURL))
	if !first.Allow || denied.Allow {
		t.Fatalf("expected allow then repeat deny, got %+v and %+v", first, denied)
	}
	budget.ObserveToolCall("id1", "read_page", webFetchInput(eventOrderURL))
	budget.ObserveToolResult("id1", false, "page text")

	other, _ := budget.CheckToolCall("read_page", webFetchInput("https://docs.example/b"))
	budget.ObserveToolCall("id2", "read_page", webFetchInput("https://docs.example/b"))
	budget.ObserveToolResult("id2", true, "fetch failed")

	again, _ := budget.CheckToolCall("read_page", webFetchInput("https://docs.example/b"))
	if !other.Allow || again.Allow || !strings.Contains(again.Reason, "This failed before") {
		t.Errorf("expected the real error to mark the input failed, got %+v and %+v", other, again)
	}
}

// A budget denial leaves no state behind: after its result, a real fetch error is still counted.
func TestToolBudgetDenialLeavesNoStateThatSwallowsARealError(t *testing.T) {
	budget := shared.NewToolBudget(toolBudgetOptions())
	budget.ObserveToolCall("id1", "read_page", webFetchInput(eventOrderURL))
	budget.CheckToolCall("read_page", webFetchInput(eventOrderURL))
	budget.ObserveToolResult("id1", false, "page text")
	budget.ObserveToolCall("id2", "read_page", webFetchInput(eventOrderURL))
	denied, _ := budget.CheckToolCall("read_page", webFetchInput(eventOrderURL))
	if denied.Allow {
		t.Fatalf("the repeat must be denied, got %+v", denied)
	}
	budget.ObserveToolResult("id2", true, denied.Reason)
	budget.ObserveToolCall("id3", "read_page", webFetchInput("https://docs.example/b"))
	allowed, _ := budget.CheckToolCall("read_page", webFetchInput("https://docs.example/b"))
	if !allowed.Allow {
		t.Fatalf("a new URL must be allowed, got %+v", allowed)
	}

	budget.ObserveToolResult("id3", true, "fetch failed")

	later, _ := budget.CheckToolCall("read_page", webFetchInput("https://docs.example/b"))
	if later.Allow || !strings.Contains(later.Reason, "This failed before") {
		t.Errorf("expected the real error to stay counted, got %+v", later)
	}
}

// Gate first, then the events: A1 is allowed and A2 is denied before either tool_call event arrives. A2's denial
// result comes before A1's success, and the URL must be saved, never "failed before".
func TestToolBudgetGateFirstParallelRepeatDenialDoesNotMarkInputFailed(t *testing.T) {
	budget := shared.NewToolBudget(toolBudgetOptions())
	first, _ := budget.CheckToolCall("read_page", webFetchInput(eventOrderURL))
	second, _ := budget.CheckToolCall("read_page", webFetchInput(eventOrderURL))
	if !first.Allow || second.Allow {
		t.Fatalf("expected allow then repeat deny, got %+v and %+v", first, second)
	}
	budget.ObserveToolCall("id1", "read_page", webFetchInput(eventOrderURL))
	budget.ObserveToolCall("id2", "read_page", webFetchInput(eventOrderURL))

	budget.ObserveToolResult("id2", true, second.Reason)
	budget.ObserveToolResult("id1", false, "real page text")

	later, _ := budget.CheckToolCall("read_page", webFetchInput(eventOrderURL))
	if later.Allow || !strings.Contains(later.Reason, "You already have this.") || !strings.Contains(later.Reason, "real page text") {
		t.Errorf("expected a repeat with the saved text, got %+v", later)
	}
}

// Mixed order: the first call's event comes before its gate check, the second call's gate check comes first.
func TestToolBudgetMixedOrderParallelRepeatDenialDoesNotMarkInputFailed(t *testing.T) {
	budget := shared.NewToolBudget(toolBudgetOptions())
	budget.ObserveToolCall("id1", "read_page", webFetchInput(eventOrderURL))
	first, _ := budget.CheckToolCall("read_page", webFetchInput(eventOrderURL))
	second, _ := budget.CheckToolCall("read_page", webFetchInput(eventOrderURL))
	budget.ObserveToolCall("id2", "read_page", webFetchInput(eventOrderURL))
	if !first.Allow || second.Allow {
		t.Fatalf("expected allow then repeat deny, got %+v and %+v", first, second)
	}

	budget.ObserveToolResult("id2", true, second.Reason)
	budget.ObserveToolResult("id1", false, "real page text")

	later, _ := budget.CheckToolCall("read_page", webFetchInput(eventOrderURL))
	if later.Allow || !strings.Contains(later.Reason, "real page text") {
		t.Errorf("expected a repeat with the saved text, got %+v", later)
	}
}

// Gate first, single call: a success is saved and an error marks the input failed.
func TestToolBudgetGateFirstSingleCallSuccessAndError(t *testing.T) {
	budget := shared.NewToolBudget(toolBudgetOptions())
	okCheck, _ := budget.CheckToolCall("read_page", webFetchInput(eventOrderURL))
	budget.ObserveToolCall("id1", "read_page", webFetchInput(eventOrderURL))
	budget.ObserveToolResult("id1", false, "page text")
	failCheck, _ := budget.CheckToolCall("read_page", webFetchInput("https://docs.example/b"))
	budget.ObserveToolCall("id2", "read_page", webFetchInput("https://docs.example/b"))
	budget.ObserveToolResult("id2", true, "fetch failed")
	if !okCheck.Allow || !failCheck.Allow {
		t.Fatalf("both first calls must be allowed, got %+v and %+v", okCheck, failCheck)
	}

	saved, _ := budget.CheckToolCall("read_page", webFetchInput(eventOrderURL))
	failed, _ := budget.CheckToolCall("read_page", webFetchInput("https://docs.example/b"))

	if saved.Allow || !strings.Contains(saved.Reason, "page text") {
		t.Errorf("expected the saved text, got %+v", saved)
	}
	if failed.Allow || !strings.Contains(failed.Reason, "This failed before") {
		t.Errorf("expected failed-before, got %+v", failed)
	}
}
