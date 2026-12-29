package shared_test

import (
	"strings"
	"testing"

	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// Fake keys, joined from two parts so no scanner takes this file for a leak.
const (
	fakeSlackToken = "xoxb-" + "1234567890-abcdefghijkl"
	fakeOpenAIKey  = "sk-" + "proj-abcdefghijklmnopqrstuvwx"
)

// googleSheetLink holds a long random-looking id, which the entropy rule may take for a secret. It is not a key.
const googleSheetLink = "https://docs.google.com/spreadsheets/d/1BxiMVs0XRA5nFMdKvBdBZjgmUUqptlbs74OgvE2upms/edit"

// SI-1: a key given as an answer is returned to the caller, but config.json never holds it.
func TestConfigPrompterNeverRecordsACredentialAnswer(t *testing.T) {
	testCases := []struct {
		name         string
		question     string
		answer       string
		wantRecorded bool
	}{
		{name: "the question asks for a credential", question: "What is your Slack token?", answer: "hunter2", wantRecorded: false},
		{name: "a harmless question answered with a key", question: "Which channel should it use?", answer: fakeSlackToken, wantRecorded: false},
		{name: "a key inside a sentence", question: "Anything else?", answer: "use " + fakeOpenAIKey + " please", wantRecorded: false},
		{name: "a link to a Google sheet", question: "Which sheet should it read?", answer: googleSheetLink, wantRecorded: true},
		{name: "the name of the variable that holds the key", question: "Which apps?", answer: "Slack, the bot token: SLACK_BOT_TOKEN", wantRecorded: true},
		{name: "a variable name with its key", question: "Which apps?", answer: "Slack, the bot token: SLACK_BOT_TOKEN = " + "correct-horse-battery", wantRecorded: false},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := storage.NewMemoryFileStore()
			service := newTestProjectConfigService(fileStore)
			inner := &testutil.FakeQuestionPrompter{AnswerValues: []string{testCase.answer}}
			prompter := shared.NewConfigPrompter(inner, service, testutil.DiscardLogger())

			answer, err := prompter.Ask(sharedmodels.Question{ID: "agent.ask_user", Text: testCase.question, Kind: sharedmodels.QuestionKindFreeText})

			if err != nil || len(answer.Values) != 1 || answer.Values[0] != testCase.answer {
				t.Fatalf("answer = %+v err = %v, want the answer unchanged", answer, err)
			}
			savedConfig, _ := fileStore.ReadFile(sharedrepositories.ConfigFileName)
			if isRecorded := strings.Contains(string(savedConfig), testCase.answer); isRecorded != testCase.wantRecorded {
				t.Errorf("answer recorded = %v, want %v; config.json = %s", isRecorded, testCase.wantRecorded, savedConfig)
			}
		})
	}
}

// The key rules look for the shape of a real key; a text that only looks random is not a key.
func TestHoldsKeyValueLeavesTheEntropyRuleOut(t *testing.T) {
	randomLookingID := "aB3dE5fG7hJ9kL1mN2pQ4rS6tU8vW0xY"
	testCases := []struct {
		name string
		text string
		want bool
	}{
		{name: "a Slack token", text: fakeSlackToken, want: true},
		{name: "a password next to its name", text: "password: correct-horse-battery", want: true},
		{name: "a named key whose value also looks random", text: "token=" + randomLookingID, want: true},
		{name: "the name of the variable that holds the password", text: "password: SMTP_PASSWORD", want: false},
		{name: "that name followed by the password", text: "password: SMTP_PASSWORD = correct-horse-battery", want: true},
		{name: "a random-looking id", text: randomLookingID, want: false},
		{name: "a link to a Google sheet", text: googleSheetLink, want: false},
		{name: "plain words", text: "every Monday at 9am", want: false},
		{name: "an empty text", text: "", want: false},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := shared.HoldsKeyValue(testCase.text); got != testCase.want {
				t.Errorf("HoldsKeyValue(%q) = %v, want %v", testCase.text, got, testCase.want)
			}
		})
	}
}
