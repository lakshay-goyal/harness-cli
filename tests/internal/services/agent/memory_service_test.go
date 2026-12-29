package agent_test

import (
	"errors"
	"strings"
	"testing"

	agent "harness_cli/internal/services/agent"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/agenterrors"
	"harness_cli/internal/models/agentmodels"
	"harness_cli/internal/repositories/agentrepositories"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// memoryFixture is a memory service on in-memory global, project and FORGE.md stores.
type memoryFixture struct {
	service      types.MemoryService
	globalStore  *storage.MemoryFileStore
	projectStore *storage.MemoryFileStore
	indexStore   *storage.MemoryFileStore
}

// newMemoryFixture builds the memory service on empty in-memory stores.
func newMemoryFixture() memoryFixture {
	fixture := memoryFixture{globalStore: storage.NewMemoryFileStore(), projectStore: storage.NewMemoryFileStore(), indexStore: storage.NewMemoryFileStore()}
	fixture.service = agent.NewMemoryService(types.MemoryDependencies{
		GlobalMemoryRepository:  agentrepositories.NewMemoryRepository(fixture.globalStore),
		ProjectMemoryRepository: agentrepositories.NewMemoryRepository(fixture.projectStore),
		ForgeIndexRepository:    sharedrepositories.NewForgeIndexRepository(fixture.indexStore),
		SecretScanner:           shared.NewSecretScanner(),
		Logger:                  testutil.DiscardLogger(),
		CurrentTime:             testutil.FixedClock(),
	})
	return fixture
}

func readStoreFile(t *testing.T, fileStore types.FileStore, path string) string {
	t.Helper()
	data, err := fileStore.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile(%s) error = %v", path, err)
	}
	return string(data)
}

func TestRememberSavesGlobalFactsInTheHomeFolderAndProjectFactsInTheProject(t *testing.T) {
	fixture := newMemoryFixture()

	_, globalErr := fixture.service.Remember(requests.RememberMemoryRequest{Scope: "global", Kind: "fact", Name: "prefers-typescript", Description: "TypeScript, never Python"})
	_, projectErr := fixture.service.Remember(requests.RememberMemoryRequest{Scope: "project", Kind: "procedure", Name: "verify", Description: "fill .env, then run_verify"})

	if globalErr != nil || projectErr != nil {
		t.Fatalf("Remember() errors = %v, %v", globalErr, projectErr)
	}
	if facts := readStoreFile(t, fixture.globalStore, "memory/facts.md"); !strings.Contains(facts, "- **prefers-typescript**: TypeScript, never Python") {
		t.Errorf("global facts.md = %q", facts)
	}
	if procedures := readStoreFile(t, fixture.projectStore, "memory/procedures.md"); !strings.Contains(procedures, "- **verify**: fill .env, then run_verify") {
		t.Errorf("project procedures.md = %q", procedures)
	}
	if exists, _ := fixture.projectStore.FileExists("memory/facts.md"); exists {
		t.Error("a global fact was also written to the project")
	}
}

func TestRememberTheSameNameUpdatesInsteadOfAddingADuplicate(t *testing.T) {
	fixture := newMemoryFixture()
	first := requests.RememberMemoryRequest{Scope: "project", Kind: "fact", Name: "Schedule", Description: "every morning"}
	if _, err := fixture.service.Remember(first); err != nil {
		t.Fatal(err)
	}

	replaced, err := fixture.service.Remember(requests.RememberMemoryRequest{Scope: "project", Kind: "fact", Name: "schedule", Description: "every hour"})

	if err != nil || !replaced {
		t.Fatalf("Remember() = %v, %v; want replaced", replaced, err)
	}
	facts := readStoreFile(t, fixture.projectStore, "memory/facts.md")
	if strings.Count(facts, "\n- **") != 1 || !strings.Contains(facts, "every hour") {
		t.Errorf("facts.md = %q, want one updated entry", facts)
	}
}

// fakeKeyBlock is one 16-character piece of fakeOpenRouterKey.
const fakeKeyBlock = "0123456789abcdef"

// fakeOpenRouterKey looks like a real OpenRouter key so the secret checks fire. It is built
// from pieces so secret scanners (GitHub push protection) do not mistake it for a leaked key.
const fakeOpenRouterKey = "sk-or-v1-" + fakeKeyBlock + fakeKeyBlock + fakeKeyBlock + fakeKeyBlock

func TestRememberRefusesSecretsInvalidInputAndAFullFile(t *testing.T) {
	fixture := newMemoryFixture()
	_, secretErr := fixture.service.Remember(requests.RememberMemoryRequest{Scope: "project", Kind: "fact", Name: "key", Description: "api key " + fakeOpenRouterKey})
	var holdsSecret *agenterrors.ErrMemoryHoldsSecret
	if !errors.As(secretErr, &holdsSecret) {
		t.Errorf("secret error = %v, want ErrMemoryHoldsSecret", secretErr)
	}
	if _, err := fixture.service.Remember(requests.RememberMemoryRequest{Scope: "team", Kind: "fact", Name: "a", Description: "b"}); err == nil {
		t.Error("an unknown scope was saved")
	}
	for index := 0; index < agent.MaxMemoryEntriesPerFile; index++ {
		request := requests.RememberMemoryRequest{Scope: "project", Kind: "fact", Name: "entry-" + string(rune('A'+index%26)) + strings.Repeat("x", index/26), Description: "d"}
		if _, err := fixture.service.Remember(request); err != nil {
			t.Fatalf("entry %d: %v", index, err)
		}
	}
	_, fullErr := fixture.service.Remember(requests.RememberMemoryRequest{Scope: "project", Kind: "fact", Name: "one-more", Description: "d"})
	var full *agenterrors.ErrMemoryFull
	if !errors.As(fullErr, &full) {
		t.Errorf("full error = %v, want ErrMemoryFull", fullErr)
	}
}

func TestRememberGlobalWithoutAHomeFolderSaysToUseTheProject(t *testing.T) {
	service := agent.NewMemoryService(types.MemoryDependencies{
		ProjectMemoryRepository: agentrepositories.NewMemoryRepository(storage.NewMemoryFileStore()),
		Logger:                  testutil.DiscardLogger(),
	})

	_, err := service.Remember(requests.RememberMemoryRequest{Scope: "global", Kind: "fact", Name: "a", Description: "b"})

	var unavailable *agenterrors.ErrMemoryUnavailable
	if !errors.As(err, &unavailable) || !strings.Contains(err.Error(), "project memory") {
		t.Errorf("error = %v, want ErrMemoryUnavailable pointing at project memory", err)
	}
}

func TestRememberReturnsATypedErrorWhenTheFileCannotBeSaved(t *testing.T) {
	service := agent.NewMemoryService(types.MemoryDependencies{
		ProjectMemoryRepository: agentrepositories.NewMemoryRepository(testutil.FailingFileStore{}),
		Logger:                  testutil.DiscardLogger(),
	})

	_, err := service.Remember(requests.RememberMemoryRequest{Scope: "project", Kind: "fact", Name: "a", Description: "b"})

	var loading *agenterrors.ErrLoadingMemory
	if !errors.As(err, &loading) {
		t.Errorf("error = %v, want ErrLoadingMemory", err)
	}
}

func TestForgetRemovesTheEntryAndReportsAMissingOne(t *testing.T) {
	fixture := newMemoryFixture()
	if _, err := fixture.service.Remember(requests.RememberMemoryRequest{Scope: "global", Kind: "fact", Name: "tone", Description: "short"}); err != nil {
		t.Fatal(err)
	}

	err := fixture.service.Forget(requests.ForgetMemoryRequest{Scope: "global", Kind: "fact", Name: "TONE"})
	missingErr := fixture.service.Forget(requests.ForgetMemoryRequest{Scope: "global", Kind: "fact", Name: "tone"})

	if err != nil {
		t.Fatalf("Forget() error = %v", err)
	}
	if facts := readStoreFile(t, fixture.globalStore, "memory/facts.md"); strings.Contains(facts, "tone") {
		t.Errorf("facts.md still holds the entry: %q", facts)
	}
	var notFound *agenterrors.ErrMemoryEntryNotFound
	if !errors.As(missingErr, &notFound) {
		t.Errorf("second Forget() error = %v, want ErrMemoryEntryNotFound", missingErr)
	}
}

func TestSessionContextListsEveryMemoryAsBulletsWithRecentEpisodesAndTheIndex(t *testing.T) {
	fixture := newMemoryFixture()
	remembered := []requests.RememberMemoryRequest{
		{Scope: "global", Kind: "fact", Name: "prefers-typescript", Description: "TypeScript only"},
		{Scope: "global", Kind: "procedure", Name: "questions", Description: "ask one question at a time"},
		{Scope: "project", Kind: "fact", Name: "account", Description: "uses the team Gmail account"},
		{Scope: "project", Kind: "procedure", Name: "verify", Description: "fill .env first"},
	}
	for _, request := range remembered {
		if _, err := fixture.service.Remember(request); err != nil {
			t.Fatal(err)
		}
	}
	for index := 0; index < agent.RecentEpisodesInSession+2; index++ {
		fixture.service.RecordEpisode(agentmodels.Episode{Kind: agentmodels.EpisodeKindTurn, Prompt: "prompt-" + string(rune('a'+index)), Outcome: "done"})
	}
	if err := fixture.indexStore.WriteFile("FORGE.md", []byte("# FORGE.md\n- spec: .forge/spec.yaml\n")); err != nil {
		t.Fatal(err)
	}

	context := fixture.service.SessionContext()

	for _, wanted := range []string{"- **prefers-typescript**: TypeScript only", "- **questions**: ask one question at a time",
		"- **account**: uses the team Gmail account", "- **verify**: fill .env first", "prompt-h", "<project_index>", ".forge/spec.yaml"} {
		if !strings.Contains(context, wanted) {
			t.Errorf("session context lacks %q:\n%s", wanted, context)
		}
	}
	if strings.Contains(context, `"prompt-a"`) || strings.Contains(context, `"prompt-b"`) {
		t.Errorf("session context holds more than the %d newest episodes:\n%s", agent.RecentEpisodesInSession, context)
	}
}

func TestSessionContextOfAnEmptyMemorySaysNothingIsSaved(t *testing.T) {
	context := newMemoryFixture().service.SessionContext()

	if !strings.Contains(context, "(nothing saved yet)") || !strings.Contains(context, "(no earlier sessions)") || strings.Contains(context, "<project_index>") {
		t.Errorf("empty session context = %s", context)
	}
}

func TestSessionContextNeverFailsOnABrokenMemory(t *testing.T) {
	service := agent.NewMemoryService(types.MemoryDependencies{
		ProjectMemoryRepository: agentrepositories.NewMemoryRepository(testutil.FailingFileStore{}),
		Logger:                  testutil.DiscardLogger(),
	})

	context := service.SessionContext()

	if !strings.Contains(context, "(could not be read)") || !strings.Contains(context, "global memory is off") {
		t.Errorf("session context = %s", context)
	}
}

func TestRecordEpisodeShortensTextAndKeepsOnlyTheNewestEpisodes(t *testing.T) {
	fixture := newMemoryFixture()
	fixture.service.RecordEpisode(agentmodels.Episode{Kind: agentmodels.EpisodeKindTurn, Prompt: strings.Repeat("long ", 200), Outcome: "line one\nline two"})
	for index := 0; index < agent.MaxSavedEpisodes; index++ {
		fixture.service.RecordEpisode(agentmodels.Episode{Kind: agentmodels.EpisodeKindTurn, Prompt: "later"})
	}

	episodes, err := agentrepositories.NewMemoryRepository(fixture.projectStore).FindEpisodes()

	if err != nil || len(episodes) != agent.MaxSavedEpisodes {
		t.Fatalf("episodes = %d, %v; want %d", len(episodes), err, agent.MaxSavedEpisodes)
	}
	if episodes[0].Prompt != "later" || episodes[0].Time.IsZero() {
		t.Errorf("oldest kept episode = %+v, want a later one with a time", episodes[0])
	}
	shortened := agent.ShortenToOneLine(strings.Repeat("long ", 200), agent.MaxEpisodeTextLength)
	if len([]rune(shortened)) != agent.MaxEpisodeTextLength+1 || agent.ShortenToOneLine("line one\nline two", 50) != "line one line two" {
		t.Errorf("shortenToOneLine() = %q", shortened)
	}
}

func TestMemoryOverviewListsEverySectionTheFoldersAndTheNewestEpisodes(t *testing.T) {
	fixture := newMemoryFixture()
	if _, err := fixture.service.Remember(rememberRequest("project", "procedure", "verify-first", "run verify before deploy")); err != nil {
		t.Fatal(err)
	}
	for index := 0; index < agent.RecentEpisodesInSession+2; index++ {
		fixture.service.RecordEpisode(agentmodels.Episode{Kind: agentmodels.EpisodeKindTurn, Prompt: "prompt", Outcome: "outcome"})
	}
	fixture.service.RecordEpisode(agentmodels.Episode{Kind: agentmodels.EpisodeKindSessionEnd, Outcome: "built the digest"})

	overview := fixture.service.MemoryOverview()

	if len(overview.Sections) != 4 || len(overview.Sections[3].Notes) != 1 || overview.Sections[3].Notes[0].Name != "verify-first" {
		t.Fatalf("sections = %+v", overview.Sections)
	}
	if overview.EpisodeCount != agent.RecentEpisodesInSession+3 || len(overview.RecentEpisodes) != agent.RecentEpisodesInSession {
		t.Fatalf("episode count = %d, recent = %d", overview.EpisodeCount, len(overview.RecentEpisodes))
	}
	if !strings.Contains(overview.RecentEpisodes[len(overview.RecentEpisodes)-1], "session ended: built the digest") {
		t.Fatalf("newest episode = %q", overview.RecentEpisodes[len(overview.RecentEpisodes)-1])
	}
	if !strings.HasSuffix(overview.ProjectFolder, "memory") || !strings.HasSuffix(overview.GlobalFolder, "memory") {
		t.Fatalf("folders = %q, %q", overview.GlobalFolder, overview.ProjectFolder)
	}
}

func TestMemoryOverviewWithoutGlobalMemoryMarksItsSectionsUnreadable(t *testing.T) {
	service := agent.NewMemoryService(types.MemoryDependencies{
		ProjectMemoryRepository: agentrepositories.NewMemoryRepository(storage.NewMemoryFileStore()),
		ForgeIndexRepository:    sharedrepositories.NewForgeIndexRepository(storage.NewMemoryFileStore()),
		SecretScanner:           shared.NewSecretScanner(),
		Logger:                  testutil.DiscardLogger(),
		CurrentTime:             testutil.FixedClock(),
	})

	overview := service.MemoryOverview()

	if overview.GlobalFolder != "" || !overview.Sections[0].Unreadable || !overview.Sections[1].Unreadable || overview.Sections[2].Unreadable {
		t.Fatalf("overview = %+v; want only the global sections unreadable", overview)
	}
	if !strings.Contains(agent.RenderMemoryNotes(overview), "global memory is off") {
		t.Fatal("the rendered notes do not say global memory is off")
	}
}

func TestHandWrittenLinesAreShownAfterTheEntries(t *testing.T) {
	fixture := newMemoryFixture()
	handWritten := strings.Join([]string{
		"# My rules", "- Never send email on Sundays", "- **ok**: loaded", "- **timezone:** Asia/Kolkata", "* one question at a time",
		"Plain sentence without a bullet", "<!-- a note", "to myself -->", "- my key is " + fakeOpenRouterKey, "- " + strings.Repeat("long ", 100) + "END",
		"-----BEGIN PRIVATE KEY-----", "shortpiece/of+a/key", "-----END PRIVATE KEY-----",
	}, "\n")
	if err := fixture.projectStore.WriteFile("memory/facts.md", []byte(handWritten)); err != nil {
		t.Fatal(err)
	}

	block := fixture.service.SessionContext()
	notes := fixture.service.MemoryOverview().Sections[2].Notes

	for _, wanted := range []string{"- **ok**: loaded\n- Never send email on Sundays\n", "\n- **timezone:** Asia/Kolkata\n", "\n- one question at a time\n", "\n- Plain sentence without a bullet\n"} {
		if !strings.Contains(block, wanted) {
			t.Errorf("session context lacks %q:\n%s", wanted, block)
		}
	}
	for _, unwanted := range []string{"My rules", "a note", "to myself", "sk-or", "END", "shortpiece"} {
		if strings.Contains(block, unwanted) {
			t.Errorf("session context holds %q:\n%s", unwanted, block)
		}
	}
	if len(notes) != 6 || notes[0].Name != "ok" || notes[1].Name != "" || len([]rune(notes[5].Description)) > 301 {
		t.Errorf("notes = %+v; want the entry, then five lines without a name, each cut to 300 characters", notes)
	}
}

func TestALongHandWrittenFileNeverPushesOutTheOtherMemory(t *testing.T) {
	fixture := newMemoryFixture()
	longFile := []byte(strings.Repeat("- "+strings.Repeat("x", 200)+"\n", 130))
	for _, path := range []string{"memory/facts.md", "memory/procedures.md"} {
		if err := fixture.globalStore.WriteFile(path, longFile); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := fixture.service.Remember(rememberRequest("project", "fact", "project-rule", "IMPORTANT")); err != nil {
		t.Fatal(err)
	}

	block := fixture.service.SessionContext()

	if !strings.Contains(block, "- **project-rule**: IMPORTANT") || !strings.Contains(block, "Recent sessions in this project") {
		t.Fatalf("the global files pushed out the project memory; the block has %d characters", len(block))
	}
	if strings.Count(block, strings.Repeat("x", 200)) != 40 || strings.Count(block, "- (not loaded: 110 more lines of this file;") != 2 {
		t.Fatalf("want the first 20 lines of each global file and a line that says 110 were left out:\n%s", block)
	}
}

func TestRecordEpisodeCutsTheTextByTheKindOfEpisode(t *testing.T) {
	testCases := []struct {
		kind         string
		wantSaved    int
		wantInPrompt int
	}{
		{kind: agentmodels.EpisodeKindTurn, wantSaved: 240, wantInPrompt: 240},
		{kind: agentmodels.EpisodeKindSessionEnd, wantSaved: 800, wantInPrompt: 800},
		{kind: agentmodels.EpisodeKindSummary, wantSaved: 2000, wantInPrompt: 800},
	}
	for _, testCase := range testCases {
		t.Run(testCase.kind, func(t *testing.T) {
			fixture := newMemoryFixture()

			fixture.service.RecordEpisode(agentmodels.Episode{Kind: testCase.kind, Outcome: strings.Repeat("z", 3000)})

			episodes, _ := agentrepositories.NewMemoryRepository(fixture.projectStore).FindEpisodes()
			if len(episodes) != 1 || strings.Count(episodes[0].Outcome, "z") != testCase.wantSaved {
				t.Fatalf("saved %d characters, want %d", strings.Count(episodes[0].Outcome, "z"), testCase.wantSaved)
			}
			shown := fixture.service.MemoryOverview().RecentEpisodes[0]
			if strings.Count(shown, "z") != testCase.wantInPrompt {
				t.Fatalf("shown %d characters, want %d", strings.Count(shown, "z"), testCase.wantInPrompt)
			}
		})
	}
}

func TestRecordEpisodeSavesTheWholeSessionEndSummary(t *testing.T) {
	fixture := newMemoryFixture()
	summary := strings.Repeat("a", 580) + " and still open: deploy"

	fixture.service.RecordEpisode(agentmodels.Episode{Kind: agentmodels.EpisodeKindSessionEnd, Outcome: summary})

	shown := fixture.service.MemoryOverview().RecentEpisodes[0]
	if !strings.HasSuffix(shown, summary) {
		t.Fatalf("shown episode = %q, want the whole summary", shown)
	}
}

func TestRecordEpisodeLeavesOutASecretThatTheCutWouldSplit(t *testing.T) {
	fixture := newMemoryFixture()

	fixture.service.RecordEpisode(agentmodels.Episode{Kind: agentmodels.EpisodeKindTurn, Prompt: strings.Repeat("words ", 37) + fakeOpenRouterKey})

	episodes, _ := agentrepositories.NewMemoryRepository(fixture.projectStore).FindEpisodes()
	if len(episodes) != 1 || episodes[0].Prompt != agent.SecretLeftOutNotice {
		t.Fatalf("episodes = %+v, want only the notice", episodes)
	}
}
