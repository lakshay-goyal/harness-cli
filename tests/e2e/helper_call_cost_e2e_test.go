//go:build e2e

package e2e

import (
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// generationRecords is OpenRouter's list of finished calls on this computer. The first question for each call gets 404,
// because a real record appears some seconds late.
type generationRecords struct {
	mutex         sync.Mutex
	isBroken      bool // then every question is refused
	timesAsked    map[string]int
	requestsWrong []string
}

// ServeHTTP answers GET /api/v1/generation?id=…: a page read with 200 tokens for $0.00003.
func (records *generationRecords) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	records.mutex.Lock()
	defer records.mutex.Unlock()
	generationID := request.URL.Query().Get("id")
	if request.URL.Path != "/api/v1/generation" || !strings.HasPrefix(generationID, "gen-page-") ||
		request.Header.Get("Authorization") != "Bearer "+testutil.TestOpenRouterAPIKey {
		records.requestsWrong = append(records.requestsWrong, request.Method+" "+request.URL.Path+" "+generationID)
	}
	records.timesAsked[generationID]++
	if records.isBroken {
		http.Error(writer, "{}", http.StatusUnauthorized)
		return
	}
	if records.timesAsked[generationID] == 1 {
		http.Error(writer, "{}", http.StatusNotFound)
		return
	}
	_, _ = writer.Write([]byte(`{"data":{"total_cost":0.00003,"is_byok":false,"native_tokens_prompt":200,"native_tokens_completion":0,"native_tokens_cached":0}}`))
}

// sidecarHomeWithFakeSDK copies the TypeScript sidecar and gives it the fake Agent SDK.
func sidecarHomeWithFakeSDK(t *testing.T) string {
	t.Helper()
	sidecarHome := t.TempDir()
	hostFolder := filepath.Join(sidecarHome, "typescript")
	folders := map[string]string{
		filepath.Join(repositorySidecarsDirectory(t), "typescript", "src"): filepath.Join(hostFolder, "src"),
		filepath.Join(repositorySidecarsDirectory(t), "typescript", "bin"): filepath.Join(hostFolder, "bin"),
		filepath.Join("testdata", "fake_agent_sdk"):                        filepath.Join(hostFolder, "node_modules", "@anthropic-ai", "claude-agent-sdk"),
	}
	for source, target := range folders {
		if err := os.CopyFS(target, os.DirFS(source)); err != nil {
			t.Fatalf("could not copy %s: %v", source, err)
		}
	}
	if err := os.WriteFile(filepath.Join(hostFolder, "package.json"), []byte(`{"type":"module"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	return sidecarHome
}

// intakeUsagesWithPageReads runs forge intake on the fake SDK and returns the usage of every finished agent run.
func intakeUsagesWithPageReads(t *testing.T, records *generationRecords, extraVariables ...string) []types.Usage {
	t.Helper()
	requireNode(t)
	requireNoManagedSettings(t)
	server := httptest.NewServer(records)
	t.Cleanup(server.Close)
	workingDirectory := t.TempDir()
	variables := append([]string{"FORGE_PROJECT_DIR=" + workingDirectory, "FORGE_CORE=sidecar-ts", "FORGE_JUDGE=scripted",
		"FORGE_SIDECAR_HOME=" + sidecarHomeWithFakeSDK(t), "FORGE_AGENT_API_BASE_URL=" + server.URL + "/api", "CLAUDE_CONFIG_DIR=" + t.TempDir()}, extraVariables...)
	environment := forgeEnvironment(workingDirectory, variables...)
	waveFourLoggedInInit(t, workingDirectory, environment)
	answersPath := waveFourWriteAnswers(t, workingDirectory, waveFourFullAnswers)

	_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "intake", waveFourGoal, "--answers", answersPath)

	if exitCode != 0 {
		t.Fatalf("forge intake exited %d: %s", exitCode, errorOutput)
	}
	requireNothingPrivateSaved(t, workingDirectory, errorOutput)
	eventLog := readForgeFile(t, workingDirectory, "events.jsonl")
	// The wait for the real cost is explained once, and only when there is one.
	expectedNotices := min(len(records.timesAsked), 1)
	if notices := strings.Count(string(eventLog), "Forge is waiting up to 15 seconds"); notices != expectedNotices {
		t.Errorf("expected %d messages about the wait, got %d", expectedNotices, notices)
	}
	return finishedRunUsages(t, eventLog)
}

// requireNoManagedSettings skips the test on a computer whose administrator manages Claude Code: Forge then never listens
// to the telemetry, and the test must not change those folders.
func requireNoManagedSettings(t *testing.T) {
	t.Helper()
	for _, folder := range []string{"/Library/Application Support/ClaudeCode", "/etc/claude-code"} {
		if _, err := os.Stat(folder); !os.IsNotExist(err) {
			t.Skipf("NOT RUN: this computer has managed settings in %s", folder)
		}
	}
	for _, pattern := range []string{"/Library/Managed Preferences/com.anthropic.claudecode.plist", "/Library/Managed Preferences/*/com.anthropic.claudecode.plist"} {
		if matches, _ := filepath.Glob(pattern); len(matches) > 0 {
			t.Skip("NOT RUN: this computer has a device policy for Claude Code")
		}
	}
}

// requireNothingPrivateSaved fails when the text of the telemetry or the key is in a saved file or in the log output.
func requireNothingPrivateSaved(t *testing.T, workingDirectory string, errorOutput string) {
	t.Helper()
	texts := map[string]string{"stderr": errorOutput, "events.jsonl": string(readForgeFile(t, workingDirectory, "events.jsonl"))}
	for name, text := range texts {
		if strings.Contains(text, "telemetry copy of") || strings.Contains(text, testutil.TestOpenRouterAPIKey) || strings.Contains(text, "gen-page-") {
			t.Errorf("%s holds telemetry text, a generation id or the key", name)
		}
	}
}

// finishedRunUsages reads the usage of every run_finished event.
func finishedRunUsages(t *testing.T, eventLog []byte) []types.Usage {
	t.Helper()
	usages := []types.Usage{}
	for _, line := range strings.Split(strings.TrimSpace(string(eventLog)), "\n") {
		event := struct {
			Type string `json:"type"`
			Data struct {
				Usage types.Usage `json:"usage"`
			} `json:"data"`
		}{}
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatalf("could not read the event %s: %v", line, err)
		}
		if event.Type == "run_finished" {
			usages = append(usages, event.Data.Usage)
		}
	}
	if len(usages) == 0 {
		t.Fatal("expected finished agent runs in events.jsonl")
	}
	return usages
}

func requireRunCosts(t *testing.T, usages []types.Usage, expectedUSD float64, expectedSource string) {
	t.Helper()
	for _, usage := range usages {
		if math.Abs(usage.CostUSD-expectedUSD) > 1e-9 || usage.CostSource != expectedSource {
			t.Errorf("expected $%v from %s, got $%v from %s", expectedUSD, expectedSource, usage.CostUSD, usage.CostSource)
		}
	}
}

// S08-076: a run with a page read has its exact cost, $0.00002 of the main loop and $0.00003 of the page read.
func TestHelperCallCostIsExactWhenTheSDKSendsTelemetry(t *testing.T) {
	records := &generationRecords{timesAsked: map[string]int{}}

	usages := intakeUsagesWithPageReads(t, records)

	requireRunCosts(t, usages, 0.00005, types.CostSourceOpenRouterCost)
	if len(records.requestsWrong) != 0 || len(records.timesAsked) != len(usages) {
		t.Errorf("expected one page read asked for per run, with the key in the header; wrong: %v, asked: %v", records.requestsWrong, records.timesAsked)
	}
}

// S08-076: without the record, or with the user's own telemetry, the page read stays an estimate with its mark: the list
// price of 200 tokens, $0.00002, times two, because the main loop paid twice the list price.
func TestHelperCallCostStaysAnEstimateWithoutTheRecordOrTheTelemetry(t *testing.T) {
	t.Run("OpenRouter refuses", func(t *testing.T) {
		records := &generationRecords{isBroken: true, timesAsked: map[string]int{}}

		usages := intakeUsagesWithPageReads(t, records)

		requireRunCosts(t, usages, 0.00006, types.CostSourceClaudeListPrice)
		if len(records.timesAsked) != len(usages) {
			t.Errorf("expected one question per run, got %v", records.timesAsked)
		}
	})
	t.Run("the user has telemetry", func(t *testing.T) {
		userReceiver := &generationRecords{timesAsked: map[string]int{}}
		userServer := httptest.NewServer(userReceiver)
		defer userServer.Close()
		records := &generationRecords{timesAsked: map[string]int{}}

		usages := intakeUsagesWithPageReads(t, records, "OTEL_EXPORTER_OTLP_ENDPOINT="+userServer.URL)

		requireRunCosts(t, usages, 0.00006, types.CostSourceClaudeListPrice)
		if len(records.timesAsked) != 0 || len(userReceiver.timesAsked) != 0 {
			t.Errorf("expected no lookup and nothing sent to the user's own address, got %v and %v", records.timesAsked, userReceiver.timesAsked)
		}
	})
}

// D98 (1): the variables in the user's global Claude config reach the SDK's child process too, so Forge does not listen.
func TestHelperCallCostStaysAnEstimateWithTelemetryInTheGlobalConfig(t *testing.T) {
	configFolder := t.TempDir()
	settings := `{"env":{"OTEL_EXPORTER_OTLP_ENDPOINT":"http://127.0.0.1:9"}}`
	if err := os.WriteFile(filepath.Join(configFolder, ".claude.json"), []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
	records := &generationRecords{timesAsked: map[string]int{}}

	usages := intakeUsagesWithPageReads(t, records, "CLAUDE_CONFIG_DIR="+configFolder)

	requireRunCosts(t, usages, 0.00006, types.CostSourceClaudeListPrice)
	if len(records.timesAsked) != 0 {
		t.Errorf("expected no lookup, got %v", records.timesAsked)
	}
}
