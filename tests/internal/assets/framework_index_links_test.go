package assets_test

import (
	"strings"
	"testing"

	"harness_cli/internal/assets"
)

// TestN8nOfficialLinksStartWithTheDocumentationIndex checks that n8n research starts from llms.txt, the index of
// every n8n docs page, and not from the docs home page alone.
func TestN8nOfficialLinksStartWithTheDocumentationIndex(t *testing.T) {
	urls := assets.FrameworkOfficialURLs("n8n")

	if len(urls) < 2 || urls[0] != "https://docs.n8n.io/llms.txt" || urls[1] != "https://docs.n8n.io/" {
		t.Errorf("expected llms.txt first and then the docs home page, got %v", urls)
	}
}

// TestPythonOfficialLinksStartWithTheLibraryIndex checks that Python research starts from the standard library
// index, which links every module page.
func TestPythonOfficialLinksStartWithTheLibraryIndex(t *testing.T) {
	urls := assets.FrameworkOfficialURLs("python")

	if len(urls) == 0 || urls[0] != "https://docs.python.org/3.11/library/index.html" {
		t.Errorf("expected the Python 3.11 library index first, got %v", urls)
	}
}

// TestAgentPromptSaysHowToHandleResearchQuestionsForThePerson checks the agent is told to ask the person about open
// research questions and to change the intent through start_project.
func TestAgentPromptSaysHowToHandleResearchQuestionsForThePerson(t *testing.T) {
	wanted := "When research reports open questions that need the person, ask the person with `ask_user` (or let research ask them); when the answer changes the intent, call `start_project` with that answer in `change_answers`."

	if !strings.Contains(assets.AgentSystemPrompt, wanted) {
		t.Errorf("expected the agent prompt to contain %q", wanted)
	}
}
