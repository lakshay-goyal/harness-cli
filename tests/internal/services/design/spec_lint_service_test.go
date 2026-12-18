package design_test

import (
	"bytes"
	"errors"
	"log/slog"
	"reflect"
	"strings"
	"testing"

	design "harness_cli/internal/services/design"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/apperrors/researcherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/repositories/researchrepositories"
	"harness_cli/internal/services/lintrules"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// lintClaimsFile is the claims file the lint service reads, relative to the .forge store.
const lintClaimsFile = "runs/current/work/research/claims.jsonl"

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

// lintExistsFailingFileStore fails every existence check with ErrDiskFull.
type lintExistsFailingFileStore struct {
	types.FileStore
}

// FileExists always fails.
func (lintExistsFailingFileStore) FileExists(string) (bool, error) {
	return false, testutil.ErrDiskFull
}

// lintUnreadableClaimsFileStore fails to read the claims file with ErrDiskFull; everything else passes through.
type lintUnreadableClaimsFileStore struct {
	types.FileStore
}

// ReadFile fails for the claims file only.
func (store lintUnreadableClaimsFileStore) ReadFile(relativePath string) ([]byte, error) {
	if relativePath == lintClaimsFile {
		return nil, testutil.ErrDiskFull
	}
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

// T14 (R03, D08): no rules or a duplicate rule id is a misconfiguration; nothing is read and no pass is reported.
func TestLintSpecWithNoRulesOrDuplicateRuleIDsReturnsMisconfigured(t *testing.T) {
	testCases := []struct {
		name            string
		rules           []types.Rule
		expectedMessage string
	}{
		{name: "nil rules", rules: nil, expectedMessage: "lint is misconfigured: no rules were given"},
		{name: "empty rules", rules: []types.Rule{}, expectedMessage: "lint is misconfigured: no rules were given"},
		{name: "duplicate ids", rules: []types.Rule{&fakeLintRule{identifier: "L0-01"}, &fakeLintRule{identifier: "L0-01"}},
			expectedMessage: "lint is misconfigured: rule L0-01 is registered twice"},
		{name: "missing rule", rules: []types.Rule{lintPassingRule(), nil},
			expectedMessage: "lint is misconfigured: a rule in the list is missing"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			countingStore := &lintCountingFileStore{FileStore: newLintSpecStore(t, "x_posting_valid.yaml")}
			service := newTestSpecLintService(countingStore, testCase.rules)

			report, err := service.LintSpec("spec.yaml")

			var misconfiguredError *designerrors.ErrLintRulesMisconfigured
			if !errors.As(err, &misconfiguredError) {
				t.Fatalf("expected ErrLintRulesMisconfigured, got %v", err)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError || misconfiguredError.ErrorCode() != "lint_rules_misconfigured" {
				t.Errorf("expected exit 1 and code lint_rules_misconfigured, got %d and %q", sharederrors.ExitCodeFor(err), misconfiguredError.ErrorCode())
			}
			if err.Error() != testCase.expectedMessage {
				t.Errorf("expected message %q, got %q", testCase.expectedMessage, err.Error())
			}
			if !reflect.DeepEqual(report, designmodels.LintReport{}) {
				t.Errorf("expected an empty report that does not pass, got %+v", report)
			}
			if len(countingStore.touchedPaths) != 0 {
				t.Errorf("expected nothing read, got %v", countingStore.touchedPaths)
			}
		})
	}
}

// T15 (R04, E18, E19): paths outside the .forge folder are refused before any read; a valid path is cleaned.
func TestLintSpecRejectsPathsOutsideTheProject(t *testing.T) {
	refusedPaths := []string{"", "   ", "../outside.yaml", "variants/../../outside.yaml", "a/../b.yaml", "/etc/x.yaml", "a\x00b",
		".", "./", "variants/a", "spec.json"}

	for _, refusedPath := range refusedPaths {
		t.Run("refuses "+refusedPath, func(t *testing.T) {
			countingStore := &lintCountingFileStore{FileStore: newLintSpecStore(t, "x_posting_valid.yaml")}
			service := newTestSpecLintService(countingStore, []types.Rule{lintPassingRule()})

			report, err := service.LintSpec(refusedPath)

			var invalidInputError *sharederrors.ErrInvalidInput
			if !errors.As(err, &invalidInputError) || invalidInputError.Field != "file" {
				t.Fatalf("expected ErrInvalidInput for field file, got %v", err)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput {
				t.Errorf("expected exit 2, got %d", sharederrors.ExitCodeFor(err))
			}
			if report.RulesRun != 0 || report.Passed {
				t.Errorf("expected an empty report, got %+v", report)
			}
			if len(countingStore.touchedPaths) != 0 {
				t.Errorf("expected nothing read, got %v", countingStore.touchedPaths)
			}
		})
	}

	t.Run("cleans ./variants/a/spec.yaml", func(t *testing.T) {
		memoryStore := storage.NewMemoryFileStore()
		lintWriteFile(t, memoryStore, "variants/a/spec.yaml", string(testutil.SpecTestdata(t, "x_posting_valid.yaml")))
		countingStore := &lintCountingFileStore{FileStore: memoryStore}
		service := newTestSpecLintService(countingStore, []types.Rule{lintPassingRule()})

		report, err := service.LintSpec("./variants/a/spec.yaml")

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if report.SpecPath != "variants/a/spec.yaml" {
			t.Errorf("expected the cleaned path in the report, got %q", report.SpecPath)
		}
		for _, touchedPath := range countingStore.touchedPaths {
			if strings.HasPrefix(touchedPath, "./") {
				t.Errorf("expected only cleaned paths to reach the store, got %q", touchedPath)
			}
		}
		if !lintContainsText(countingStore.touchedPaths, "variants/a/spec.yaml") {
			t.Errorf("expected variants/a/spec.yaml to be read, got %v", countingStore.touchedPaths)
		}
	})
}

// lintContainsText reports whether texts holds wanted.
func lintContainsText(texts []string, wanted string) bool {
	for _, text := range texts {
		if text == wanted {
			return true
		}
	}
	return false
}

// T16 (R05, E20, E35): a missing spec is exit 3; a failing existence check is a load failure (exit 1), never exit 3.
func TestLintSpecWithoutASpecFileReturnsNotFound(t *testing.T) {
	missingService := newTestSpecLintService(storage.NewMemoryFileStore(), []types.Rule{lintPassingRule()})
	failingService := newTestSpecLintService(lintExistsFailingFileStore{FileStore: storage.NewMemoryFileStore()}, []types.Rule{lintPassingRule()})

	missingReport, missingErr := missingService.LintSpec("spec.yaml")
	failingReport, failingErr := failingService.LintSpec("spec.yaml")

	var notFoundError *designerrors.ErrLintSpecNotFound
	if !errors.As(missingErr, &notFoundError) || notFoundError.SpecPath != "spec.yaml" {
		t.Fatalf("expected ErrLintSpecNotFound for spec.yaml, got %v", missingErr)
	}
	if sharederrors.ExitCodeFor(missingErr) != sharederrors.ExitCodeNotFound || missingErr.Error() != "no workflow spec at spec.yaml" {
		t.Errorf("expected exit 3 and \"no workflow spec at spec.yaml\", got %d and %q", sharederrors.ExitCodeFor(missingErr), missingErr.Error())
	}
	if missingReport.RulesRun != 0 || missingReport.Passed {
		t.Errorf("expected an empty report, got %+v", missingReport)
	}
	var loadingError *designerrors.ErrLoadingLintInput
	if !errors.As(failingErr, &loadingError) || errors.As(failingErr, &notFoundError) {
		t.Fatalf("expected ErrLoadingLintInput (not not-found), got %v", failingErr)
	}
	if sharederrors.ExitCodeFor(failingErr) != sharederrors.ExitCodeInternalError || !errors.Is(failingErr, testutil.ErrDiskFull) {
		t.Errorf("expected exit 1 that keeps the disk error, got %d and %v", sharederrors.ExitCodeFor(failingErr), failingErr)
	}
	if failingReport.RulesRun != 0 || failingReport.Passed {
		t.Errorf("expected an empty report, got %+v", failingReport)
	}
}

// T17 (R06, E02, E21, E22, E23): load failures are logged and sorted into pass-through, exit 2 and exit 1 errors.
func TestLintSpecClassifiesLoadFailures(t *testing.T) {
	testCases := []struct {
		name              string
		fileStore         func(t *testing.T) types.FileStore
		expectedExitCode  int
		expectedArtifact  string
		expectedMalformed bool
		expectedCause     error
	}{
		{name: "malformed spec", expectedExitCode: sharederrors.ExitCodeInvalidInput, expectedArtifact: "spec.yaml", expectedMalformed: true,
			fileStore: func(t *testing.T) types.FileStore {
				t.Helper()
				return newLintSpecStore(t, "broken_unknown_field.yaml")
			}},
		{name: "malformed intent", expectedExitCode: sharederrors.ExitCodeInvalidInput, expectedArtifact: "intent.yaml", expectedMalformed: true,
			fileStore: func(t *testing.T) types.FileStore {
				t.Helper()

				fileStore := newLintSpecStore(t, "x_posting_valid.yaml")
				lintWriteFile(t, fileStore, "intent.yaml", "goal: [unclosed\n")
				return fileStore
			}},
		{name: "unreadable spec", expectedExitCode: sharederrors.ExitCodeInternalError, expectedArtifact: "spec.yaml", expectedCause: testutil.ErrDiskFull,
			fileStore: func(t *testing.T) types.FileStore {
				t.Helper()

				return testutil.UnreadableSpecFileStore{FileStore: newLintSpecStore(t, "x_posting_valid.yaml")}
			}},
		{name: "unreadable intent", expectedExitCode: sharederrors.ExitCodeInternalError, expectedArtifact: "intent.yaml", expectedCause: testutil.ErrDiskFull,
			fileStore: func(t *testing.T) types.FileStore {
				t.Helper()

				return testutil.UnreadableIntentFileStore{FileStore: newLintSpecStore(t, "x_posting_valid.yaml")}
			}},
		{name: "unreadable claims", expectedExitCode: sharederrors.ExitCodeInternalError, expectedArtifact: lintClaimsFile, expectedCause: testutil.ErrDiskFull,
			fileStore: func(t *testing.T) types.FileStore {
				t.Helper()

				return lintUnreadableClaimsFileStore{FileStore: newLintSpecStore(t, "x_posting_valid.yaml")}
			}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			var logOutput bytes.Buffer
			service := newTestSpecLintServiceWithLogger(testCase.fileStore(t), []types.Rule{lintPassingRule()}, slog.New(slog.NewTextHandler(&logOutput, nil)))

			report, err := service.LintSpec("spec.yaml")

			if sharederrors.ExitCodeFor(err) != testCase.expectedExitCode {
				t.Errorf("expected exit %d, got %d (%v)", testCase.expectedExitCode, sharederrors.ExitCodeFor(err), err)
			}
			lintAssertLoadErrorArtifact(t, err, testCase.expectedMalformed, testCase.expectedArtifact)
			if testCase.expectedCause != nil && errors.Unwrap(err) != testCase.expectedCause { //nolint:errorlint // errors.Unwrap must give exactly this cause
				t.Errorf("expected errors.Unwrap to give %v, got %v", testCase.expectedCause, errors.Unwrap(err))
			}
			if report.RulesRun != 0 || report.Passed {
				t.Errorf("expected an empty report, got %+v", report)
			}
			if logOutput.Len() == 0 {
				t.Error("expected the load failure to be logged")
			}
		})
	}

	t.Run("malformed spec keeps the decode error", func(t *testing.T) {
		service := newTestSpecLintService(newLintSpecStore(t, "broken_unknown_field.yaml"), []types.Rule{lintPassingRule()})

		_, err := service.LintSpec("spec.yaml")

		var decodeError *designrepositories.SpecDecodeError
		if !errors.As(err, &decodeError) {
			t.Errorf("expected the SpecDecodeError kept as the cause, got %v", err)
		}
	})
	t.Run("corrupt claims error is returned unchanged", func(t *testing.T) {
		fileStore := newLintSpecStore(t, "x_posting_valid.yaml")
		lintWriteFile(t, fileStore, lintClaimsFile, "not json\n")
		service := newTestSpecLintService(fileStore, []types.Rule{lintPassingRule()})

		_, err := service.LintSpec("spec.yaml")

		if _, isCorrupt := err.(*researcherrors.ErrResearchFileCorrupt); !isCorrupt { //nolint:errorlint // the test checks the error is returned unwrapped
			t.Errorf("expected *ErrResearchFileCorrupt unchanged, got %T: %v", err, err)
		}
	})
	t.Run("nil spec without an error", func(t *testing.T) {
		var logOutput bytes.Buffer
		memoryStore := storage.NewMemoryFileStore()
		service := design.NewSpecLintService(lintNilSpecRepository{}, intakerepositories.NewIntentRepository(memoryStore),
			researchrepositories.NewResearchRepository(memoryStore), []types.Rule{lintPassingRule()},
			testutil.FixedClock(), slog.New(slog.NewTextHandler(&logOutput, nil)))

		report, err := service.LintSpec("spec.yaml")

		var loadingError *designerrors.ErrLoadingLintInput
		if !errors.As(err, &loadingError) || loadingError.Artifact != "spec.yaml" || loadingError.Cause != nil {
			t.Fatalf("expected ErrLoadingLintInput for spec.yaml with no cause, got %v", err)
		}
		if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError || !strings.Contains(err.Error(), "no data returned") {
			t.Errorf("expected exit 1 and \"no data returned\", got %d and %q", sharederrors.ExitCodeFor(err), err.Error())
		}
		if report.RulesRun != 0 || logOutput.Len() == 0 {
			t.Errorf("expected an empty report and a log line, got %+v and log %q", report, logOutput.String())
		}
	})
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

// T18 (R07, R08, E24): the rule input holds the spec, intent, claims and clock; missing intent or claims are not errors.
func TestLintSpecBuildsTheRuleInputFromTheProject(t *testing.T) {
	t.Run("with intent and claims", func(t *testing.T) {
		fileStore := newLintSpecStore(t, "x_posting_valid.yaml")
		if err := intakerepositories.NewIntentRepository(fileStore).SaveIntent(testutil.NewJobSearchIntent()); err != nil {
			t.Fatalf("could not save the intent: %v", err)
		}
		claims := []researchmodels.Claim{testutil.NewTestClaim("C7", researchmodels.ClaimFacetPlatform, researchmodels.ClaimLevelMust)}
		if err := researchrepositories.NewResearchRepository(fileStore).ReplaceClaims(claims); err != nil {
			t.Fatalf("could not save the claims: %v", err)
		}
		capturingRule := lintPassingRule()
		service := newTestSpecLintService(fileStore, []types.Rule{capturingRule})

		_, err := service.LintSpec("spec.yaml")

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		input := lintOnlySeenInput(t, capturingRule)
		if input.Spec == nil || input.Spec.ID != "x-scheduled-posts" {
			t.Errorf("expected the x-posting spec, got %+v", input.Spec)
		}
		if input.Intent == nil || input.Intent.Goal != testutil.NewJobSearchIntent().Goal {
			t.Errorf("expected the saved intent, got %+v", input.Intent)
		}
		if len(input.Claims) != 1 || input.Claims[0].ID != "C7" {
			t.Errorf("expected claim C7, got %+v", input.Claims)
		}
		lintAssertLaterFieldsAreEmpty(t, input)
	})

	t.Run("without intent and claims", func(t *testing.T) {
		capturingRule := lintPassingRule()
		service := newTestSpecLintService(newLintSpecStore(t, "x_posting_valid.yaml"), []types.Rule{capturingRule})

		_, err := service.LintSpec("spec.yaml")

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		input := lintOnlySeenInput(t, capturingRule)
		if input.Intent != nil {
			t.Errorf("expected no intent, got %+v", input.Intent)
		}
		if len(input.Claims) != 0 {
			t.Errorf("expected no claims, got %+v", input.Claims)
		}
		lintAssertLaterFieldsAreEmpty(t, input)
	})
}

// lintOnlySeenInput returns the one input the rule was given, or fails the test.
func lintOnlySeenInput(t *testing.T, rule *fakeLintRule) types.LintInput {
	t.Helper()

	if len(rule.seenInputs) != 1 {
		t.Fatalf("expected the rule to run once, it ran %d times", len(rule.seenInputs))
	}
	return rule.seenInputs[0]
}

// lintAssertLaterFieldsAreEmpty checks R08: Now from the clock, an empty non-nil TestIndex, and no cost yet.
func lintAssertLaterFieldsAreEmpty(t *testing.T, input types.LintInput) {
	t.Helper()

	if !input.Now.Equal(testutil.FixedTime) {
		t.Errorf("expected Now %v, got %v", testutil.FixedTime, input.Now)
	}
	if input.TestIndex == nil || len(input.TestIndex) != 0 {
		t.Errorf("expected an empty non-nil TestIndex, got %#v", input.TestIndex)
	}
	if input.CostKnown || input.ProjectedMonthlyCostUSD != 0 {
		t.Errorf("expected no cost yet, got known %v and %v", input.CostKnown, input.ProjectedMonthlyCostUSD)
	}
}

// T19 (R01, R09, E25, E30): rules run in id order; findings are normalised and sorted by rule, node, path and message.
func TestLintSpecRunsRulesInIDOrderAndSortsFindings(t *testing.T) {
	callHistory := []string{}
	secondRule := &fakeLintRule{identifier: "L0-02", callHistory: &callHistory, findings: []designmodels.LintFinding{
		{RuleID: "", Severity: "fatal", NodeID: "b", Path: "nodes[1]", Message: "second rule error"},
		{RuleID: "L0-02", Severity: designmodels.LintSeverityWarning, NodeID: "a", Path: "nodes[0]", Message: "second rule warning"},
	}}
	firstRule := &fakeLintRule{identifier: "L0-01", callHistory: &callHistory, findings: []designmodels.LintFinding{
		{RuleID: "L0-01", Severity: "", NodeID: "z", Path: "nodes[2]", Message: "blank severity"},
		{RuleID: "L0-01", Severity: designmodels.LintSeverityError, NodeID: "a", Path: "nodes[0]", Message: "beta"},
		{RuleID: "L0-01", Severity: designmodels.LintSeverityError, NodeID: "a", Path: "nodes[0]", Message: "alpha"},
	}}
	service := newTestSpecLintService(newLintSpecStore(t, "x_posting_valid.yaml"), []types.Rule{secondRule, firstRule})

	report, err := service.LintSpec("spec.yaml")

	expectedFindings := []designmodels.LintFinding{
		{RuleID: "L0-01", Severity: designmodels.LintSeverityError, NodeID: "a", Path: "nodes[0]", Message: "alpha"},
		{RuleID: "L0-01", Severity: designmodels.LintSeverityError, NodeID: "a", Path: "nodes[0]", Message: "beta"},
		{RuleID: "L0-01", Severity: designmodels.LintSeverityError, NodeID: "z", Path: "nodes[2]", Message: "blank severity"},
		{RuleID: "L0-02", Severity: designmodels.LintSeverityWarning, NodeID: "a", Path: "nodes[0]", Message: "second rule warning"},
		{RuleID: "L0-02", Severity: designmodels.LintSeverityError, NodeID: "b", Path: "nodes[1]", Message: "second rule error"},
	}
	if !reflect.DeepEqual(report.Findings, expectedFindings) {
		t.Errorf("expected findings\n%+v\ngot\n%+v", expectedFindings, report.Findings)
	}
	if !reflect.DeepEqual(callHistory, []string{"L0-01", "L0-02"}) {
		t.Errorf("expected rules to run in id order, got %v", callHistory)
	}
	if report.RulesRun != 2 || report.SpecPath != "spec.yaml" || report.Passed {
		t.Errorf("expected 2 rules run on spec.yaml and a failed report, got %+v", report)
	}
	var lintFailedError *designerrors.ErrLintFailed
	if !errors.As(err, &lintFailedError) || lintFailedError.ErrorCount != 4 {
		t.Errorf("expected ErrLintFailed with 4 errors, got %v", err)
	}
}

// T20 (R02): warnings never fail; no findings gives an empty, non-nil list.
func TestLintSpecWithOnlyWarningsPasses(t *testing.T) {
	warningRule := &fakeLintRule{identifier: "L0-02", findings: []designmodels.LintFinding{
		{RuleID: "L0-02", Severity: designmodels.LintSeverityWarning, NodeID: "publish", Path: "nodes[4].in.link", Message: "optional"},
	}}
	warningService := newTestSpecLintService(newLintSpecStore(t, "x_posting_valid.yaml"), []types.Rule{warningRule})
	cleanService := newTestSpecLintService(newLintSpecStore(t, "x_posting_valid.yaml"), []types.Rule{lintPassingRule()})

	warningReport, warningErr := warningService.LintSpec("spec.yaml")
	cleanReport, cleanErr := cleanService.LintSpec("spec.yaml")

	if warningErr != nil || !warningReport.Passed || len(warningReport.Findings) != 1 || warningReport.RulesRun != 1 {
		t.Errorf("expected a passing report with one warning and no error, got %+v and %v", warningReport, warningErr)
	}
	if cleanErr != nil || !cleanReport.Passed {
		t.Errorf("expected a passing report, got %+v and %v", cleanReport, cleanErr)
	}
	if cleanReport.Findings == nil || len(cleanReport.Findings) != 0 {
		t.Errorf("expected an empty non-nil findings list, got %#v", cleanReport.Findings)
	}
}

// T21 (R02, D09): error findings give the full report together with ErrLintFailed (exit 6) and the error count.
func TestLintSpecWithAnErrorFindingReturnsReportAndLintFailed(t *testing.T) {
	testCases := []struct {
		name            string
		errorCount      int
		expectedMessage string
	}{
		{name: "one error", errorCount: 1, expectedMessage: "lint found 1 error in spec.yaml"},
		{name: "two errors", errorCount: 2, expectedMessage: "lint found 2 errors in spec.yaml"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			findings := []designmodels.LintFinding{{RuleID: "L0-01", Severity: designmodels.LintSeverityWarning, Path: "edges", Message: "just a warning"}}
			for index := 0; index < testCase.errorCount; index++ {
				findings = append(findings, designmodels.LintFinding{RuleID: "L0-01", Severity: designmodels.LintSeverityError, Path: "nodes", Message: "error " + string(rune('a'+index))})
			}
			service := newTestSpecLintService(newLintSpecStore(t, "x_posting_valid.yaml"), []types.Rule{&fakeLintRule{identifier: "L0-01", findings: findings}})

			report, err := service.LintSpec("spec.yaml")

			var lintFailedError *designerrors.ErrLintFailed
			if !errors.As(err, &lintFailedError) {
				t.Fatalf("expected ErrLintFailed, got %v", err)
			}
			if lintFailedError.SpecPath != "spec.yaml" || lintFailedError.ErrorCount != testCase.errorCount {
				t.Errorf("expected spec.yaml with %d errors, got %+v", testCase.errorCount, lintFailedError)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeCheckFailed || lintFailedError.ErrorCode() != "lint_failed" || err.Error() != testCase.expectedMessage {
				t.Errorf("expected exit 6, code lint_failed and %q, got %d, %q and %q", testCase.expectedMessage, sharederrors.ExitCodeFor(err), lintFailedError.ErrorCode(), err.Error())
			}
			if report.Passed || report.RulesRun != 1 || len(report.Findings) != testCase.errorCount+1 || report.SpecPath != "spec.yaml" {
				t.Errorf("expected the full failed report, got %+v", report)
			}
		})
	}
}

// lintLinkWarning is the warning every x-posting fixture gives: DraftPost requires only text.
var lintLinkWarning = designmodels.LintFinding{
	RuleID: "L0-02", Severity: designmodels.LintSeverityWarning, NodeID: "publish", Path: "nodes[4].in.link",
	Message: "input link of publish binds draft.out.link, which DraftPost does not require and has no default; publish may receive no value; mark the binding optional with a trailing ? (for example draft.out.link?) or add a default",
}

// lintFixtureError builds one expected error finding for T22.
func lintFixtureError(ruleIdentifier string, nodeIdentifier string, path string, message string) designmodels.LintFinding {
	return designmodels.LintFinding{RuleID: ruleIdentifier, Severity: designmodels.LintSeverityError, NodeID: nodeIdentifier, Path: path, Message: message}
}

// T22 (R01, R02, R12, R13, R15, R16, R17; PRD §17 M0): the real rules pass and fail the x-posting examples correctly.
func TestLintSpecOnTheXPostingExamplesPassesAndFailsCorrectly(t *testing.T) {
	testCases := []struct {
		fileName         string
		expectedFindings []designmodels.LintFinding
		expectedErrors   int
	}{
		{fileName: "x_posting_valid.yaml", expectedFindings: []designmodels.LintFinding{lintLinkWarning}},
		{fileName: "lint_l0_01_cycle.yaml", expectedErrors: 2, expectedFindings: []designmodels.LintFinding{
			lintFixtureError("L0-01", "", "edges", "no node can start the workflow: every node has an incoming edge"),
			lintFixtureError("L0-01", "approve", "edges", "nodes approve, draft, guard, next_post, publish, record form a cycle that does not pass through a map node"),
			lintLinkWarning,
		}},
		{fileName: "lint_l0_01_unreachable.yaml", expectedErrors: 2, expectedFindings: []designmodels.LintFinding{
			lintFixtureError("L0-01", "archive", "nodes[6]", "archive has no edges, so it is not connected to the workflow"),
			lintFixtureError("L0-02", "archive", "nodes[6].in.row", "input row of archive binds next_post, but next_post is not upstream of archive (no edge path)"),
			lintLinkWarning,
		}},
		{fileName: "lint_l0_02_binding_not_upstream.yaml", expectedErrors: 1, expectedFindings: []designmodels.LintFinding{
			lintFixtureError("L0-02", "draft", "nodes[1].in.row", "input row of draft binds publish, but publish is not upstream of draft (no edge path)"),
			lintLinkWarning,
		}},
		{fileName: "lint_l0_02_unknown_field.yaml", expectedErrors: 1, expectedFindings: []designmodels.LintFinding{
			lintLinkWarning,
			lintFixtureError("L0-02", "publish", "nodes[4].in.text", "input text of publish binds draft.out.body: DraftPost has no field body"),
		}},
		{fileName: "broken_bindings.yaml", expectedErrors: 2, expectedFindings: []designmodels.LintFinding{
			lintFixtureError("L0-02", "draft", "nodes[1].in.row", "input row of draft binds unknown node ghost"),
			lintLinkWarning,
			lintFixtureError("L0-02", "publish", "nodes[4].in.text", "input text of publish binds draft.text, which is not <node>.out or <node>.out.<field>"),
		}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.fileName, func(t *testing.T) {
			service := newTestSpecLintService(newLintSpecStore(t, testCase.fileName), lintRealRules())

			report, err := service.LintSpec("spec.yaml")

			if !reflect.DeepEqual(report.Findings, testCase.expectedFindings) {
				t.Errorf("expected findings\n%+v\ngot\n%+v", testCase.expectedFindings, report.Findings)
			}
			if report.RulesRun != 2 || report.Passed != (testCase.expectedErrors == 0) {
				t.Errorf("expected 2 rules run and passed=%v, got %+v", testCase.expectedErrors == 0, report)
			}
			lintAssertFailedErrorCount(t, err, testCase.expectedErrors)
		})
	}
}

// lintAssertFailedErrorCount checks that err is nil for zero errors, and ErrLintFailed with the count otherwise.
func lintAssertFailedErrorCount(t *testing.T, err error, expectedErrors int) {
	t.Helper()

	if expectedErrors == 0 {
		if err != nil {
			t.Errorf("expected no error, got %v", err)
		}
		return
	}
	var lintFailedError *designerrors.ErrLintFailed
	if !errors.As(err, &lintFailedError) || lintFailedError.ErrorCount != expectedErrors {
		t.Errorf("expected ErrLintFailed with %d errors, got %v", expectedErrors, err)
	}
}

// T23 (R18, E29): linting the same spec twice gives identical reports and errors.
func TestLintSpecTwiceGivesIdenticalReports(t *testing.T) {
	for _, fileName := range []string{"x_posting_valid.yaml", "lint_l0_01_cycle.yaml", "broken_bindings.yaml"} {
		t.Run(fileName, func(t *testing.T) {
			service := newTestSpecLintService(newLintSpecStore(t, fileName), lintRealRules())

			firstReport, firstErr := service.LintSpec("spec.yaml")
			secondReport, secondErr := service.LintSpec("spec.yaml")

			if !reflect.DeepEqual(firstReport, secondReport) {
				t.Errorf("expected identical reports, got\n%+v\nand\n%+v", firstReport, secondReport)
			}
			if (firstErr == nil) != (secondErr == nil) || (firstErr != nil && firstErr.Error() != secondErr.Error()) {
				t.Errorf("expected identical errors, got %v and %v", firstErr, secondErr)
			}
		})
	}
}

// T37 (E32 of the edge-case list): a path with spaces passes the guard unchanged and is linted.
func TestLintSpecAcceptsAPathWithSpaces(t *testing.T) {
	memoryStore := storage.NewMemoryFileStore()
	lintWriteFile(t, memoryStore, "my variants/a/spec.yaml", string(testutil.SpecTestdata(t, "x_posting_valid.yaml")))
	countingStore := &lintCountingFileStore{FileStore: memoryStore}
	service := newTestSpecLintService(countingStore, []types.Rule{lintPassingRule()})

	report, err := service.LintSpec("my variants/a/spec.yaml")

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if report.SpecPath != "my variants/a/spec.yaml" || !report.Passed || report.RulesRun != 1 {
		t.Errorf("expected a passing report for the path with spaces, got %+v", report)
	}
	if !lintContainsText(countingStore.touchedPaths, "my variants/a/spec.yaml") {
		t.Errorf("expected the path to reach the store unchanged, got %v", countingStore.touchedPaths)
	}
}

// R14: L0-02 uses exactly the binding pattern of S05's rule W21, so `forge lint` and `forge spec validate`
// never disagree about the shape of a binding.
func TestLintBindingsRuleUsesTheSameBindingPatternAsSpecValidate(t *testing.T) {
	specValidatePattern := design.BindingPattern.String()

	lintPattern := lintrules.InputBindingPatternText

	if lintPattern != specValidatePattern {
		t.Errorf("expected the L0-02 binding pattern %q to equal the W21 pattern %q", lintPattern, specValidatePattern)
	}
}
