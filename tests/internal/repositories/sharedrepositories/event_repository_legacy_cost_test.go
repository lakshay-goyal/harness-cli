package sharedrepositories_test

import (
	"encoding/json"
	"strings"
	"testing"

	sharedrepositories "harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/types"
)

// legacyRunFinishedLine is a run_finished event of an older Forge: its usage has no cost_source.
const legacyRunFinishedLine = `{"at":"2026-11-28T09:00:00Z","run_id":"run-1","type":"run_finished","data":{"profile_name":"builder","session_id":"s1","stop_reason":"completed","num_turns":2,"usage":{"model":"claude-opus-5-5","input_tokens":10,"output_tokens":5,"cache_read_tokens":0,"cache_write_tokens":0,"cost_usd":0.47}},"schema_version":1}`

// currentRunFinishedLine is a run_finished event that names its cost source.
const currentRunFinishedLine = `{"at":"2026-11-28T09:00:00Z","run_id":"run-2","type":"run_finished","data":{"profile_name":"builder","session_id":"s2","stop_reason":"completed","num_turns":2,"usage":{"model":"qwen/qwen4","input_tokens":10,"output_tokens":5,"cache_read_tokens":0,"cache_write_tokens":0,"cost_usd":0.01,"cost_source":"openrouter_list_price"}},"schema_version":1}`

// usageOfRunFinished decodes the usage of a listed run_finished event.
func usageOfRunFinished(t *testing.T, event types.Event) types.Usage {
	t.Helper()
	var data types.RunFinishedData
	if err := json.Unmarshal(event.Data, &data); err != nil {
		t.Fatalf("decode run_finished: %v", err)
	}
	return data.Usage
}

// M7: an old run_finished event with a blank cost source is read as the old SDK cost. The saved file is not rewritten.
func TestEventRepositoryReadsAnOldRunCostAsLegacy(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	fileContent := legacyRunFinishedLine + "\n" + currentRunFinishedLine + "\n" + validEventLine + "\n"
	if err := fileStore.WriteFile(eventLogTestPath, []byte(fileContent)); err != nil {
		t.Fatalf("arrange: %v", err)
	}
	repository := sharedrepositories.NewEventRepository(fileStore)

	listedEvents, err := repository.ListEvents()

	if err != nil || len(listedEvents) != 3 {
		t.Fatalf("expected three events, got %d (%v)", len(listedEvents), err)
	}
	oldUsage := usageOfRunFinished(t, listedEvents[0])
	if oldUsage.CostSource != types.CostSourceLegacySDK || oldUsage.CostUSD != 0.47 || oldUsage.InputTokens != 10 {
		t.Errorf("expected the old usage as legacy_sdk with its numbers unchanged, got %+v", oldUsage)
	}
	if source := usageOfRunFinished(t, listedEvents[1]).CostSource; source != types.CostSourceOpenRouterListPrice {
		t.Errorf("expected a named source to stay, got %q", source)
	}
	if string(listedEvents[2].Data) != `{"text":"hi"}` {
		t.Errorf("expected another event type untouched, got %s", listedEvents[2].Data)
	}
	savedContent, _ := fileStore.ReadFile(eventLogTestPath)
	if string(savedContent) != fileContent || strings.Contains(string(savedContent), "legacy_sdk") {
		t.Errorf("expected the saved file unchanged, got %q", savedContent)
	}
}
