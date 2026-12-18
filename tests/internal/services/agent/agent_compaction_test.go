package agent_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	agent "harness_cli/internal/services/agent"
	"harness_cli/internal/types"

	"harness_cli/internal/adapters/openrouteradapters"
	"harness_cli/internal/apperrors/agenterrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/repositories/agentrepositories"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// newCompactionAgent builds the agent with lossless offloading into contextStore (the forge folder).
func newCompactionAgent(t *testing.T, chatClient *testutil.FakeChatClient, contextStore types.FileStore) *agent.AgentServiceImpl {
	t.Helper()
	fixture := newMemoryFixture()
	toolbox := agent.NewToolbox(types.ToolboxDependencies{SavedAnswerService: newTestSavedAnswerService(), MemoryService: fixture.service, Logger: testutil.DiscardLogger()},
		types.ToolboxSettings{ProjectDirectory: t.TempDir()})
	return agent.NewAgentService(types.AgentDependencies{
		ChatClient: chatClient, Tools: toolbox, Logger: testutil.DiscardLogger(), Memory: fixture.service, ContextWindowTokens: 8000,
		CurrentTime: testutil.FixedClock(), ContextRepository: agentrepositories.NewContextRepository(contextStore), SecretScanner: shared.NewSecretScanner(),
	}).(*agent.AgentServiceImpl)
}

// sessionWithToolResults is a session whose old tool results are big and distinct, followed by the newest four.
func sessionWithToolResults(oldResults ...string) *types.Session {
	session := &types.Session{ID: "20261213T090000.000Z", Model: "model", Messages: []types.ChatMessage{
		{Role: openrouteradapters.ChatRoleSystem, Content: "system"},
		{Role: openrouteradapters.ChatRoleUser, Content: "build me a digest"},
	}}
	for index, result := range oldResults {
		session.Messages = append(session.Messages, toolExchange(fmt.Sprintf("old_%d", index), "read_project_file", result)...)
	}
	for index := 0; index < agent.RecentToolResultsKept; index++ {
		session.Messages = append(session.Messages, toolExchange(fmt.Sprintf("new_%d", index), "grep_project", "small")...)
	}
	return session
}

// bigResult is a distinct tool result large enough to move or clear.
func bigResult(label string) string {
	return label + "\n" + strings.Repeat(label+" line\n", agent.MinClearedToolResultLength/len(label))
}

func TestTidyTextRemovesEscapeCodesTrailingSpacesAndExtraBlankLines(t *testing.T) {
	testCases := []struct {
		name        string
		input       string
		keepSpacing bool
		want        string
	}{
		{name: "colour codes", input: "\x1b[31mFAIL\x1b[0m test", want: "FAIL test"},
		{name: "trailing spaces", input: "one   \ntwo\t", want: "one\ntwo"},
		{name: "blank lines", input: "one\n\n\n\n\ntwo", want: "one\n\ntwo"},
		{name: "windows line ends", input: "one\r\ntwo", want: "one\ntwo"},
		{name: "progress bar carriage return", input: "50%\r100%", want: "50%\n100%"},
		{name: "other control characters", input: "a\x07b\x00c", want: "abc"},
		{name: "plain text unchanged", input: "keep\tthis\n\nas is", want: "keep\tthis\n\nas is"},
		{name: "file content keeps its spacing", input: "line  \n\n\n\n\x1b[1mbold\x1b[0m", keepSpacing: true, want: "line  \n\n\n\nbold"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			tidied := agent.TidyText(testCase.input, testCase.keepSpacing)

			if tidied != testCase.want {
				t.Fatalf("tidyText(%q) = %q, want %q", testCase.input, tidied, testCase.want)
			}
		})
	}
}

func TestDeduplicateToolResultsKeepsTheNewestCopyOnly(t *testing.T) {
	repeated := strings.Repeat("same output ", 40)
	messages := []types.ChatMessage{{Role: openrouteradapters.ChatRoleSystem, Content: "system"}}
	messages = append(messages, toolExchange("first", "read_project_file", repeated)...)
	messages = append(messages, toolExchange("memory", "remember", repeated)...)
	messages = append(messages, toolExchange("small_1", "show_spec", "ok")...)
	messages = append(messages, toolExchange("small_2", "show_spec", "ok")...)
	messages = append(messages, toolExchange("second", "read_project_file", repeated)...)

	replaced := agent.DeduplicateToolResults(messages)

	if replaced != 1 || !strings.Contains(messages[2].Content, "call second") || messages[len(messages)-1].Content != repeated {
		t.Fatalf("replaced = %d, first = %q; want only the older read pointing at the newest copy", replaced, messages[2].Content)
	}
	if messages[4].Content != repeated || messages[6].Content != "ok" {
		t.Fatal("a memory result or a small result was replaced")
	}
	if agent.DeduplicateToolResults(messages) != 0 {
		t.Fatal("a second pass replaced something again")
	}
}

func TestOffloadMovesOldResultsToFilesAndKeepsAPointerWithAPreview(t *testing.T) {
	contextStore := storage.NewMemoryFileStore()
	service := newCompactionAgent(t, &testutil.FakeChatClient{}, contextStore)
	original := bigResult("alpha")
	session := sessionWithToolResults(original)

	moved := service.OffloadOldToolResults(session)

	pointer := session.Messages[3].Content
	if moved != 1 || !strings.HasPrefix(pointer, agent.OffloadedToolResultStart) || !strings.Contains(pointer, ".forge/context/20261128T090000.000000000Z-20261213T090000.000Z-old_0.txt") {
		t.Fatalf("moved = %d, pointer = %q", moved, pointer)
	}
	if !strings.Contains(pointer, "alpha line") || len(pointer) >= len(original) {
		t.Fatalf("pointer = %q; want a short preview of the result", pointer)
	}
	saved, err := contextStore.ReadFile("context/20261128T090000.000000000Z-20261213T090000.000Z-old_0.txt")
	if err != nil || string(saved) != original {
		t.Fatalf("saved file = %q, %v; want the whole result, unchanged", saved, err)
	}
	if session.Messages[len(session.Messages)-1].Content != "small" {
		t.Fatal("a recent result was moved")
	}
}

func TestCompactToolResultsClearsWhatCannotBeMovedLosslessly(t *testing.T) {
	secretResult := "export OPENROUTER_API_KEY=" + fakeOpenRouterKey + "\n" + bigResult("beta")
	testCases := []struct {
		name         string
		contextStore types.FileStore
		result       string
	}{
		{name: "the result holds a secret", contextStore: storage.NewMemoryFileStore(), result: secretResult},
		{name: "the file cannot be written", contextStore: testutil.FailingFileStore{}, result: bigResult("gamma")},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			service := newCompactionAgent(t, &testutil.FakeChatClient{}, testCase.contextStore)
			session := sessionWithToolResults(testCase.result)
			var outcome types.CompactionOutcome

			service.CompactToolResults(session, &outcome)

			if outcome.Offloaded != 0 || outcome.Cleared != 1 || !strings.HasPrefix(session.Messages[3].Content, agent.ClearedToolResultStart) {
				t.Fatalf("outcome = %+v, result = %q; want it cleared, not moved", outcome, session.Messages[3].Content)
			}
		})
	}
	secretStore := storage.NewMemoryFileStore()
	newCompactionAgent(t, &testutil.FakeChatClient{}, secretStore).OffloadOldToolResults(sessionWithToolResults(secretResult))
	if files, _ := secretStore.ListFiles("context"); len(files) != 0 {
		t.Fatalf("files = %v; a result holding a secret was written to disk", files)
	}
}

func TestOffloadDeletesTheOldestFilesBeyondTheLimit(t *testing.T) {
	contextStore := storage.NewMemoryFileStore()
	for index := 0; index < agent.MaxOffloadedResults; index++ {
		if err := contextStore.WriteFile(fmt.Sprintf("context/1000-%04d.txt", index), []byte("old")); err != nil {
			t.Fatal(err)
		}
	}
	service := newCompactionAgent(t, &testutil.FakeChatClient{}, contextStore)

	service.OffloadOldToolResults(sessionWithToolResults(bigResult("delta")))

	files, _ := contextStore.ListFiles("context")
	oldestExists, _ := contextStore.FileExists("context/1000-0000.txt")
	newestExists, _ := contextStore.FileExists("context/20261128T090000.000000000Z-20261213T090000.000Z-old_0.txt")
	if len(files) != agent.MaxOffloadedResults || oldestExists || !newestExists {
		t.Fatalf("files = %d, oldest kept = %v, new saved = %v", len(files), oldestExists, newestExists)
	}
}

func TestManageContextMovesOldResultsInsteadOfClearingThem(t *testing.T) {
	service := newCompactionAgent(t, &testutil.FakeChatClient{}, storage.NewMemoryFileStore())
	session := sessionWithToolResults(bigResult("one"), bigResult("two"), bigResult("three"), bigResult("four"), bigResult("five"))
	session.LastPromptTokens = 6000

	service.ManageContext(context.Background(), session, &types.TurnRecord{SummaryAttempted: true})

	for index := 3; index <= 11; index += 2 {
		if !strings.HasPrefix(session.Messages[index].Content, agent.OffloadedToolResultStart) {
			t.Fatalf("message %d = %q; want it moved to a file", index, session.Messages[index].Content[:min(80, len(session.Messages[index].Content))])
		}
	}
}

func TestCompactSessionLosslessOnlyMakesNoModelCall(t *testing.T) {
	chatClient := &testutil.FakeChatClient{}
	service := newCompactionAgent(t, chatClient, storage.NewMemoryFileStore())
	session := sessionWithToolResults(bigResult("one"), bigResult("one"), "\x1b[32mok\x1b[0m   \n\n\n\ndone")

	outcome, err := service.CompactSession(context.Background(), session, requests.CompactConversationRequest{LosslessOnly: true})

	if err != nil || len(chatClient.Requests) != 0 || outcome.SummarizedMessages != 0 {
		t.Fatalf("error = %v, model calls = %d, outcome = %+v", err, len(chatClient.Requests), outcome)
	}
	if outcome.Deduplicated != 1 || outcome.Offloaded != 1 || outcome.CharactersTidied == 0 || outcome.Cleared != 0 {
		t.Fatalf("outcome = %+v; want one duplicate, one moved, text tidied, nothing cleared", outcome)
	}
	if outcome.TokensAfter >= outcome.TokensBefore || outcome.TokensAfter != outcome.TokensAfterLossless {
		t.Fatalf("tokens %d → %d (lossless %d)", outcome.TokensBefore, outcome.TokensAfter, outcome.TokensAfterLossless)
	}
}

func TestCompactSessionSummarizesOlderMessagesWithTheFocusAndKeepsTheLatestRequest(t *testing.T) {
	chatClient := &testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{{Response: testutil.AssistantText("## Goal\nHN digest")}}}
	service := newCompactionAgent(t, chatClient, storage.NewMemoryFileStore())
	session := &types.Session{ID: "s", Model: "model", Messages: []types.ChatMessage{{Role: openrouteradapters.ChatRoleSystem, Content: "system"}}}
	for index := 0; index < 6; index++ {
		session.Messages = append(session.Messages,
			types.ChatMessage{Role: openrouteradapters.ChatRoleUser, Content: fmt.Sprintf("request %d %s", index, strings.Repeat("words ", 200))},
			types.ChatMessage{Role: openrouteradapters.ChatRoleAssistant, Content: "answer"})
	}
	session.Messages = append(session.Messages, types.ChatMessage{Role: openrouteradapters.ChatRoleUser, Content: "the latest request"})

	outcome, err := service.CompactSession(context.Background(), session, requests.CompactConversationRequest{Focus: "keep the deploy details"})

	if err != nil || outcome.SummarizedMessages == 0 || session.CompactionCount != 1 || outcome.TokensAfter >= outcome.TokensBefore {
		t.Fatalf("error = %v, outcome = %+v, compactions = %d", err, outcome, session.CompactionCount)
	}
	summaryPrompt := chatClient.Requests[0].Messages[1].Content
	if !strings.Contains(summaryPrompt, agent.SummaryFocusStart+"keep the deploy details\n\nTASK: ") ||
		!strings.HasSuffix(summaryPrompt, "TASK: form: summarize the older conversation accurately in a few words\n") {
		t.Fatal("the summary request does not carry the focus before the closing task line")
	}
	if !strings.HasPrefix(session.Messages[1].Content, agent.SummaryMessageStart) || session.Messages[len(session.Messages)-1].Content != "the latest request" {
		t.Fatalf("session after compaction: %q … %q", session.Messages[1].Content, session.Messages[len(session.Messages)-1].Content)
	}
}

func TestCompactSessionSkipsANewSessionAndAnAlreadyCompactedOne(t *testing.T) {
	chatClient := &testutil.FakeChatClient{}
	service := newCompactionAgent(t, chatClient, storage.NewMemoryFileStore())
	newSession := service.NewSession("model")
	compacted := &types.Session{Messages: []types.ChatMessage{{Role: openrouteradapters.ChatRoleSystem}, {Role: openrouteradapters.ChatRoleUser, Content: agent.SummaryMessageStart + "s"}}}

	newOutcome, newErr := service.CompactSession(context.Background(), newSession, requests.CompactConversationRequest{})
	compactedOutcome, compactedErr := service.CompactSession(context.Background(), compacted, requests.CompactConversationRequest{})

	if newErr != nil || compactedErr != nil || !newOutcome.Skipped || !compactedOutcome.Skipped || len(chatClient.Requests) != 0 {
		t.Fatalf("outcomes = %+v / %+v, errors = %v / %v, calls = %d", newOutcome, compactedOutcome, newErr, compactedErr, len(chatClient.Requests))
	}
}

func TestCompactSessionKeepsTheLosslessStepsWhenTheSummaryFails(t *testing.T) {
	testCases := []struct {
		name          string
		cancel        bool
		wantCancelled bool
	}{
		{name: "the provider fails", cancel: false, wantCancelled: false},
		{name: "the person pressed esc", cancel: true, wantCancelled: true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			chatClient := &testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{{Err: errors.New("provider down")}}}
			service := newCompactionAgent(t, chatClient, storage.NewMemoryFileStore())
			session := sessionWithToolResults(bigResult("one"))
			session.Messages = append(session.Messages, types.ChatMessage{Role: openrouteradapters.ChatRoleUser, Content: "next request"})
			compactionContext, cancel := context.WithCancel(context.Background())
			defer cancel()
			if testCase.cancel {
				cancel()
			}

			outcome, err := service.CompactSession(compactionContext, session, requests.CompactConversationRequest{})

			var cancelledError *agenterrors.ErrAgentTurnCancelled
			var failedError *agenterrors.ErrCompactionFailed
			if testCase.wantCancelled != errors.As(err, &cancelledError) || testCase.wantCancelled == errors.As(err, &failedError) {
				t.Fatalf("error = %v", err)
			}
			if outcome.Offloaded != 1 || !strings.HasPrefix(session.Messages[3].Content, agent.OffloadedToolResultStart) || session.CompactionCount != 0 {
				t.Fatalf("outcome = %+v; want the moved result kept and no summary", outcome)
			}
		})
	}
}

func TestCompactSessionRefusesABadFocus(t *testing.T) {
	service := newCompactionAgent(t, &testutil.FakeChatClient{}, storage.NewMemoryFileStore())
	session := sessionWithToolResults(bigResult("one"))
	before := session.Messages[3].Content

	_, err := service.CompactSession(context.Background(), session, requests.CompactConversationRequest{Focus: "two\nlines"})

	var invalidInput *sharederrors.ErrInvalidInput
	if !errors.As(err, &invalidInput) || session.Messages[3].Content != before {
		t.Fatalf("error = %v; want ErrInvalidInput and nothing changed", err)
	}
}

func TestOffloadFileNameKeepsOnlySafeCharacters(t *testing.T) {
	if name := agent.OffloadFileName("20261128T090000.000000000Z", "", "call/../../etc passwd"); name != "20261128T090000.000000000Z-session-call....etcpasswd" {
		t.Fatalf("offloadFileName() = %q", name)
	}
}

func TestTidyToolResultsKeepsTheSpacingOfFileContent(t *testing.T) {
	messages := []types.ChatMessage{{Role: openrouteradapters.ChatRoleSystem, Content: "system"}}
	messages = append(messages, toolExchange("read", "read_project_file", "key: |\n  value  \n\n\n\nnext")...)
	messages = append(messages, toolExchange("command", "run_build", "done   \n\n\n\nok")...)

	agent.TidyToolResults(messages)

	if messages[2].Content != "key: |\n  value  \n\n\n\nnext" || messages[4].Content != "done\n\nok" {
		t.Fatalf("file read = %q, command = %q", messages[2].Content, messages[4].Content)
	}
}

func TestOffloadTrimKeepsTheCurrentSessionsFilesAndDeletesTheOldestSavedFirst(t *testing.T) {
	contextStore := storage.NewMemoryFileStore()
	writeContextFile := func(name string) {
		if err := contextStore.WriteFile("context/"+name+".txt", []byte("old")); err != nil {
			t.Fatal(err)
		}
	}
	writeContextFile("20261128T080000.000000000Z-20261213T090000.000Z-call_zzz") // current session, saved first
	writeContextFile("20261128T080000.000000001Z-20261101T000000.000Z-call_aaa") // other session, oldest of the rest
	for index := 0; index < agent.MaxOffloadedResults-2; index++ {
		writeContextFile(fmt.Sprintf("20261128T085000.%09dZ-20261101T000000.000Z-call_%04d", index, index))
	}
	service := newCompactionAgent(t, &testutil.FakeChatClient{}, contextStore)

	service.OffloadOldToolResults(sessionWithToolResults(bigResult("delta")))

	currentKept, _ := contextStore.FileExists("context/20261128T080000.000000000Z-20261213T090000.000Z-call_zzz.txt")
	oldestKept, _ := contextStore.FileExists("context/20261128T080000.000000001Z-20261101T000000.000Z-call_aaa.txt")
	files, _ := contextStore.ListFiles("context")
	if !currentKept || oldestKept || len(files) != agent.MaxOffloadedResults {
		t.Fatalf("current session file kept = %v, oldest other file kept = %v, files = %d", currentKept, oldestKept, len(files))
	}
}

func TestOffloadPointerIsShorterThanTheSmallestResultItMoves(t *testing.T) {
	service := newCompactionAgent(t, &testutil.FakeChatClient{}, storage.NewMemoryFileStore())
	wideLine := strings.Repeat("w", 2*agent.OffloadPreviewLineLength) + "\n"
	smallestWideResult := strings.Repeat(wideLine, agent.OffloadPreviewLines+1)[:agent.MinClearedToolResultLength]
	session := sessionWithToolResults(smallestWideResult)

	moved := service.OffloadOldToolResults(session)

	if pointer := session.Messages[3].Content; moved != 1 || len(pointer) >= len(smallestWideResult) {
		t.Fatalf("moved = %d, pointer %d characters for a %d character result", moved, len(pointer), len(smallestWideResult))
	}
}

func TestAMovedResultCanBeReadBackWithReadProjectFile(t *testing.T) {
	projectDirectory := t.TempDir()
	fixture := newMemoryFixture()
	toolbox := agent.NewToolbox(types.ToolboxDependencies{SavedAnswerService: newTestSavedAnswerService(), MemoryService: fixture.service, Logger: testutil.DiscardLogger()},
		types.ToolboxSettings{ProjectDirectory: projectDirectory})
	service := agent.NewAgentService(types.AgentDependencies{
		ChatClient: &testutil.FakeChatClient{}, Tools: toolbox, Logger: testutil.DiscardLogger(), Memory: fixture.service, ContextWindowTokens: 8000,
		CurrentTime: testutil.FixedClock(), ContextRepository: agentrepositories.NewContextRepository(storage.NewLocalFileStore(projectDirectory + "/.forge")),
		SecretScanner: shared.NewSecretScanner(),
	}).(*agent.AgentServiceImpl)
	original := bigResult("epsilon")
	session := sessionWithToolResults(original)
	service.OffloadOldToolResults(session)
	pointer := session.Messages[3].Content
	start := strings.Index(pointer, ".forge/context/")
	movedPath := pointer[start : start+strings.Index(pointer[start:], ".txt")+len(".txt")]

	result, err := toolbox.ReadProjectFile(context.Background(), []byte(`{"path":"`+movedPath+`"}`), nil)

	if err != nil || !strings.Contains(fmt.Sprint(result), "epsilon line") {
		t.Fatalf("read_project_file(%q) = %v, %v; want the moved result back", movedPath, result, err)
	}
}

func TestCompactSessionRefusesAFocusThatLooksLikeASecret(t *testing.T) {
	chatClient := &testutil.FakeChatClient{}
	service := newCompactionAgent(t, chatClient, storage.NewMemoryFileStore())
	session := sessionWithToolResults(bigResult("one"))

	_, err := service.CompactSession(context.Background(), session,
		requests.CompactConversationRequest{Focus: "keep " + fakeOpenRouterKey})

	var invalidInput *sharederrors.ErrInvalidInput
	if !errors.As(err, &invalidInput) || len(chatClient.Requests) != 0 || strings.Contains(err.Error(), "sk-or-v1") {
		t.Fatalf("error = %v; want the focus refused without repeating it", err)
	}
}
