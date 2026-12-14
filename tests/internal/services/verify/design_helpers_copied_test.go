package verify_test

import (
	"errors"
	"log/slog"
	"testing"

	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/repositories/researchrepositories"
	"harness_cli/internal/services/design"
	"harness_cli/internal/services/lintrules"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// Test helpers copied from the design package tests, because a test can only use helpers of its own package.

// fakeLintRule is a lint rule that returns fixed findings and remembers every input it was given.
type fakeLintRule struct {
	identifier  string
	findings    []designmodels.LintFinding
	seenInputs  []types.LintInput
	callHistory *[]string
}

// ID returns the fake rule's id.
func (rule *fakeLintRule) ID() string { return rule.identifier }

// Title returns a fixed title.
func (rule *fakeLintRule) Title() string { return "fake-" + rule.identifier }

// Check remembers the input (and the call order, when asked) and returns a copy of the fixed findings.
func (rule *fakeLintRule) Check(input types.LintInput) []designmodels.LintFinding {
	rule.seenInputs = append(rule.seenInputs, input)
	if rule.callHistory != nil {
		*rule.callHistory = append(*rule.callHistory, rule.identifier)
	}
	return append([]designmodels.LintFinding(nil), rule.findings...)
}

// lintCountingFileStore records every path that is checked or read, then passes the call on.
type lintCountingFileStore struct {
	types.FileStore
	touchedPaths []string
}

// FileExists records the path and asks the store inside.
func (store *lintCountingFileStore) FileExists(relativePath string) (bool, error) {
	store.touchedPaths = append(store.touchedPaths, relativePath)
	return store.FileStore.FileExists(relativePath)
}

// ReadFile records the path and asks the store inside.
func (store *lintCountingFileStore) ReadFile(relativePath string) ([]byte, error) {
	store.touchedPaths = append(store.touchedPaths, relativePath)
	return store.FileStore.ReadFile(relativePath)
}

// lintNilSpecRepository says a spec exists but returns a nil spec and no error.
type lintNilSpecRepository struct {
	types.SpecRepository
}

// SpecExists always says yes.
func (lintNilSpecRepository) SpecExists(string) (bool, error) { return true, nil }

// FindSpec returns nothing and no error.
func (lintNilSpecRepository) FindSpec(string) (*designmodels.WorkflowSpec, error) { return nil, nil }

// StorageLocation names the path inside a fake folder.
func (lintNilSpecRepository) StorageLocation(path string) string { return "fake:///" + path }

// newTestSpecLintService builds a real lint service whose three repositories share one .forge store.
func newTestSpecLintService(fileStore types.FileStore, rules []types.Rule) types.SpecLintService {
	return newTestSpecLintServiceWithLogger(fileStore, rules, testutil.DiscardLogger())
}

// newTestSpecLintServiceWithLogger is newTestSpecLintService with a chosen logger.
func newTestSpecLintServiceWithLogger(fileStore types.FileStore, rules []types.Rule, logger *slog.Logger) types.SpecLintService {
	return design.NewSpecLintService(
		designrepositories.NewSpecRepository(fileStore),
		intakerepositories.NewIntentRepository(fileStore),
		researchrepositories.NewResearchRepository(fileStore),
		rules,
		testutil.FixedClock(),
		logger,
	)
}

// newLintSpecStore returns a memory store holding the named S05 test-data file at spec.yaml.
func newLintSpecStore(t *testing.T, fileName string) types.FileStore {
	t.Helper()

	return testutil.NewMemoryStoreWithSpec(t, fileName, designmodels.DefaultSpecPath)
}

// lintWriteFile writes one file into the store or fails the test.
func lintWriteFile(t *testing.T, fileStore types.FileStore, path string, content string) {
	t.Helper()

	if err := fileStore.WriteFile(path, []byte(content)); err != nil {
		t.Fatalf("could not write %s: %v", path, err)
	}
}

// lintRealRules returns the two graph rules, built fresh.
func lintRealRules() []types.Rule {
	return []types.Rule{lintrules.NewDAGRule(), lintrules.NewBindingsRule()}
}

// lintPassingRule returns a fake L0-01 rule with no findings.
func lintPassingRule() *fakeLintRule {
	return &fakeLintRule{identifier: "L0-01"}
}

// lintAssertLoadErrorArtifact checks the load error's type and the artifact it names.
func lintAssertLoadErrorArtifact(t *testing.T, err error, expectedMalformed bool, expectedArtifact string) {
	t.Helper()

	if expectedMalformed {
		var malformedError *designerrors.ErrLintInputMalformed
		if !errors.As(err, &malformedError) || malformedError.Artifact != expectedArtifact {
			t.Errorf("expected ErrLintInputMalformed for %s, got %v", expectedArtifact, err)
		}
		return
	}
	var loadingError *designerrors.ErrLoadingLintInput
	if !errors.As(err, &loadingError) || loadingError.Artifact != expectedArtifact {
		t.Errorf("expected ErrLoadingLintInput for %s, got %v", expectedArtifact, err)
	}
}
