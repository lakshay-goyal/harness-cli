package agent_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// secretTexts are what must never be in a chat file: a value of .env, the saved API key and a key someone pasted.
var secretTexts = []string{"hunter22 \"quoted\"", "saved-login-value", fakeOpenRouterKey}

// SE-2: every text of the file is clean, and the running conversation keeps its own texts.
func TestSavedChatHoldsNoSecret(t *testing.T) {
	projectDirectory := t.TempDir()
	window := newChatWindowWithSecrets(projectDirectory, newChatClock(), &fileToolsFakeSecretService{secretValues: secretTexts[:1]})
	allSecrets := strings.Join(secretTexts, " and ")
	arguments, err := json.Marshal(map[string]string{"text": allSecrets, "path": "a.md"})
	if err != nil {
		t.Fatal(err)
	}
	answer := testutil.AssistantToolCall("call_1", "read_project_file", string(arguments)).Message
	answer.Content = "I use " + allSecrets
	session := window.agentService.NewSession("claude-opus-5-5")
	session.Title, session.LastPrompt = allSecrets, allSecrets
	session.Messages = append(session.Messages, types.ChatMessage{Role: "user", Content: allSecrets}, answer,
		types.ChatMessage{Role: "tool", ToolCallID: "call_1", Content: "result: " + allSecrets})

	window.chats.SaveChat(session)

	content, chat := savedChat(t, projectDirectory, session.ID)
	for _, secret := range append(secretTexts, `hunter22 \"quoted\"`, "hunter22") {
		if strings.Contains(content, secret) {
			t.Errorf("the file holds %q:\n%s", secret, content)
		}
	}
	var savedArguments map[string]string
	if err := json.Unmarshal([]byte(chat.Messages[1].ToolCalls[0].Arguments), &savedArguments); err != nil || savedArguments["path"] != "a.md" {
		t.Errorf("saved arguments = %q (%v); want valid JSON with the path", chat.Messages[1].ToolCalls[0].Arguments, err)
	}
	if session.Messages[1].Content != allSecrets || session.Messages[2].ToolCalls[0].Function.Arguments != string(arguments) {
		t.Error("saving changed the running conversation")
	}
}

// The toolbox writes &, < and > of a result as escapes such as \u0026. The value is just as readable that way.
func TestSavedToolResultHidesAValueWrittenWithHTMLEscapes(t *testing.T) {
	projectDirectory := t.TempDir()
	secretURL := "https://hooks.example/run?user=1&code=<Zed77>"
	window := newChatWindowWithSecrets(projectDirectory, newChatClock(), &fileToolsFakeSecretService{secretValues: []string{secretURL}})
	toolResult, err := json.MarshalIndent(map[string]string{"goal": "post to " + secretURL}, "", "  ")
	if err != nil || strings.Contains(string(toolResult), secretURL) {
		t.Fatalf("tool result = %s (%v); want the value with escapes", toolResult, err)
	}
	session := window.agentService.NewSession("claude-opus-5-5")
	session.Title = "go"
	session.Messages = append(session.Messages, types.ChatMessage{Role: "tool", ToolCallID: "call_1", Content: string(toolResult)})

	window.chats.SaveChat(session)

	if _, chat := savedChat(t, projectDirectory, session.ID); strings.Contains(chat.Messages[0].Content, "Zed77") || !strings.Contains(chat.Messages[0].Content, "post to") {
		t.Errorf("saved tool result = %s", chat.Messages[0].Content)
	}
}

// Forge saves after every step, so a long value in .env must not make a save slow. Every search for one more start of a
// value needs memory, so the count of allocations bounds the work without a clock.
func TestSavingAChatIsNotMoreWorkWithALongSecret(t *testing.T) {
	privateKey := `{"type":"service_account","private_key":"` + strings.Repeat("q7Zp2LxW9vKr4TnB8sYd\n", 100) + `"}`
	allocationsWithSecret := func(secretValue string) float64 {
		window := newChatWindowWithSecrets(t.TempDir(), newChatClock(), &fileToolsFakeSecretService{secretValues: []string{secretValue}})
		session := window.agentService.NewSession("claude-opus-5-5")
		session.Title = "go"
		for range 20 {
			session.Messages = append(session.Messages, types.ChatMessage{Role: "user", Content: `{"type":"text","text":"make a digest"}`})
		}
		return testing.AllocsPerRun(3, func() { window.chats.SaveChat(session) })
	}

	shortSecret, longSecret := allocationsWithSecret("hunter22"), allocationsWithSecret(privateKey)

	if longSecret > 2*shortSecret {
		t.Errorf("allocations of one save = %.0f with a long secret and %.0f with a short one", longSecret, shortSecret)
	}
}

// A model can write a character of a key as an escape. Only the file with plain characters can be checked.
func TestSavedToolArgumentsHideAnEscapedSecret(t *testing.T) {
	projectDirectory := t.TempDir()
	window := newChatWindow(projectDirectory, newChatClock())
	session := window.agentService.NewSession("claude-opus-5-5")
	session.Title = "go"
	escapedKey := `\u0073` + strings.TrimPrefix("saved-login-value", "s")
	answer := testutil.AssistantToolCall("call_1", "ask_user", `{"question":"`+escapedKey+`","count":12345678901234567890}`).Message
	session.Messages = append(session.Messages, answer, testutil.AssistantToolCall("call_2", "ask_user", `{"question":"cut`).Message)

	window.chats.SaveChat(session)

	content, chat := savedChat(t, projectDirectory, session.ID)
	savedArguments := chat.Messages[0].ToolCalls[0].Arguments
	if strings.Contains(content, "aved-login-value") || !json.Valid([]byte(savedArguments)) || !strings.Contains(savedArguments, "12345678901234567890") {
		t.Errorf("saved arguments = %q", savedArguments)
	}
	if chat.Messages[1].ToolCalls[0].Arguments != "{}" {
		t.Errorf("arguments that are no JSON = %q, want {}", chat.Messages[1].ToolCalls[0].Arguments)
	}
}

// The provider refuses a part of its reasoning, so the reasoning of an answer is saved unchanged or not at all. Its signature
// looks random and is no secret.
func TestSavedReasoningIsWholeOrLeftOut(t *testing.T) {
	signature := "EqQBCkYIBxgCKkDmN3vXq8Zt1LpR7wYb5KcHs2JfGx9TuVa4QeMiOoWnP6rStUvWxYz0AbCdEfGhIjKlMnOp"
	cleanReasoning := `[{"type":"reasoning.text","text":"I think.","signature":"` + signature + `"},{"type":"reasoning.encrypted","data":"` + signature + `"}]`
	testCases := []struct {
		name      string
		reasoning string
		want      string
	}{
		{name: "clean", reasoning: cleanReasoning, want: cleanReasoning},
		{name: "pasted key", reasoning: `[{"type":"reasoning.text","text":"I think."},{"type":"reasoning.text","text":"` + fakeOpenRouterKey + `"}]`},
		{name: "saved key", reasoning: `[{"type":"reasoning.text","text":"it is saved-login-value"}]`},
		{name: "saved key in a field of the provider", reasoning: `[{"type":"reasoning.encrypted","data":"saved-login-value"}]`},
		{name: "not a list", reasoning: `{"text":"I think."}`},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			projectDirectory := t.TempDir()
			window := newChatWindow(projectDirectory, newChatClock())
			session := window.agentService.NewSession("claude-opus-5-5")
			session.Title = "go"
			session.Messages = append(session.Messages, types.ChatMessage{Role: "assistant", Content: "ok", ReasoningDetails: json.RawMessage(testCase.reasoning)})

			window.chats.SaveChat(session)

			if _, chat := savedChat(t, projectDirectory, session.ID); string(chat.Messages[0].ReasoningDetails) != testCase.want {
				t.Errorf("saved reasoning = %s, want %s", chat.Messages[0].ReasoningDetails, testCase.want)
			}
		})
	}
}

// Without the values of .env Forge cannot hide them, so it saves nothing.
func TestChatIsNotSavedWhenTheSecretsCannotBeRead(t *testing.T) {
	projectDirectory := t.TempDir()
	window := newChatWindowWithSecrets(projectDirectory, newChatClock(), &fileToolsFakeSecretService{err: errors.New("no .env access")}, textAnswer("Hi."))
	session := window.agentService.NewSession("claude-opus-5-5")

	window.runPrompt(t, session, "hello")

	if _, err := os.Stat(filepath.Join(projectDirectory, ".forge", "chats", session.ID+".json")); !os.IsNotExist(err) {
		t.Errorf("the chat was saved without hiding secrets (%v)", err)
	}
	if strings.Count(window.logOutput.String(), "the chat could not be saved") != 1 {
		t.Errorf("log = %q, want one warning", window.logOutput.String())
	}
}

// A search in the project must not find the words the agent just said.
func TestProjectSearchLeavesTheSavedChatsOut(t *testing.T) {
	projectDirectory := t.TempDir()
	writeProjectFiles(t, projectDirectory, map[string]string{".forge/chats/a.json": "the digest", "notes.md": "the digest"})
	window := newChatWindow(projectDirectory, newChatClock(), toolCallAnswer("call_1", "grep_project", `{"pattern":"digest"}`), textAnswer("Found."))
	session := window.agentService.NewSession("claude-opus-5-5")

	window.runPrompt(t, session, "find it")

	result := toolResultTexts(session)[0]
	if !strings.Contains(result, "notes.md") || strings.Contains(result, ".forge/chats") {
		t.Errorf("grep_project = %q, want notes.md only", result)
	}
}
