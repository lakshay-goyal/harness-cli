package designrepositories_test

import (
	"encoding/json"
	"errors"
	"io/fs"
	"strings"
	"testing"
	"time"

	designrepositories "harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/storage"
)

// variantRepositoryTestTime is the created_at of every test record.
var variantRepositoryTestTime = time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)

// variantRepositoryTestHash is a 64-hex spec hash used by the test files.
const variantRepositoryTestHash = "3f1c0d2b4a5968778695a4b3c2d1e0f00112233445566778899aabbccddeeff0"

// variantRepositoryTestRecord returns a full variant.json record for letter b.
func variantRepositoryTestRecord() *designmodels.VariantRecord {
	return &designmodels.VariantRecord{
		SchemaVersion:   designmodels.CurrentVariantRecordSchemaVersion,
		Letter:          designmodels.VariantLetterB,
		Style:           designmodels.VariantStyleCheapest,
		Title:           "Auto-post after 10 approved drafts",
		Summary:         "Drafts one post a day; the owner approves the first 10, then posting is automatic.",
		Tradeoffs:       []string{"10 approvals up front"},
		DesignRunID:     "run-20261128T090000-a1b2c3",
		SessionID:       "sess-1-fork-2",
		SpecPath:        "variants/b/spec.yaml",
		SpecHash:        variantRepositoryTestHash,
		Attempts:        1,
		ProposalCostUSD: 0.0412,
		CostProjection: &sharedmodels.CostProjection{
			RunsPerMonth:     30,
			LLMUSDPerMonth:   2.1,
			TotalUSDPerMonth: 2.1,
			PerNode:          map[string]float64{"draft": 2.1},
			Assumptions:      []string{},
		},
		CostUnknownReason: "",
		CreatedAt:         variantRepositoryTestTime,
	}
}

// variantRepositoryTestLint returns a failed lint.json with one error finding.
func variantRepositoryTestLint() *designmodels.VariantLint {
	return &designmodels.VariantLint{
		SchemaVersion: designmodels.CurrentVariantLintSchemaVersion,
		Passed:        false,
		ErrorCount:    1,
		WarningCount:  0,
		Report: designmodels.LintReport{
			SpecPath: "variants/b/spec.yaml",
			Findings: []designmodels.LintFinding{{RuleID: "L0-03", Severity: "error", NodeID: "publish", Path: "nodes[4]", Message: "missing idempotency key"}},
			RulesRun: 9,
			Passed:   false,
		},
	}
}

// variantRepositoryTestReview returns a review.json with one major finding.
func variantRepositoryTestReview() *designmodels.SpecReview {
	return &designmodels.SpecReview{
		SchemaVersion: designmodels.SpecReviewSchemaVersion,
		Tag:           designmodels.SpecReviewTag,
		Reviewer:      "codex",
		SpecPath:      "variants/b/spec.yaml",
		SpecHash:      variantRepositoryTestHash,
		Verdict:       designmodels.SpecReviewVerdictFix,
		Findings:      []designmodels.SpecReviewFinding{{ID: "F1", Severity: designmodels.SpecReviewSeverityMajor, Node: "publish", Problem: "no monitor", Fix: "add one"}},
		RunID:         "run-20261128T090000-a1b2c3-review",
		ModelFamily:   "gpt",
		RubricHash:    variantRepositoryTestHash,
		ReviewedAt:    variantRepositoryTestTime,
	}
}

// variantRepositoryTestScore returns a score.json with one criterion.
func variantRepositoryTestScore() *designmodels.DesignScore {
	return &designmodels.DesignScore{
		SchemaVersion: designmodels.CurrentDesignScoreSchemaVersion,
		SpecID:        "x-scheduled-posts",
		Total:         0.88,
		Weights:       designmodels.DesignWeights{IntentCoverage: 30, Reliability: 20, BestPractice: 15, RiskCompliance: 15, RunCost: 10, HumanEffort: 10},
		Criteria: []designmodels.DesignCriterionScore{
			{Criterion: designmodels.DesignCriterionIntentCoverage, Weight: 30, Points: 6667, Score: 0.6667, WeightedScore: 0.2, Measured: "2 of 3", Notes: []string{}},
		},
		CostKnown:               true,
		MonthlyCostUSD:          2.1,
		ApprovalsKnown:          true,
		OneTimeApprovals:        10,
		UncoveredCriteria:       []string{"SC3"},
		UnimplementedMustClaims: []string{},
		UngatedExternalWrites:   []string{},
	}
}

// variantRepositoryJSON turns a value into compact JSON so two values can be compared.
func variantRepositoryJSON(t *testing.T, value any) string {
	t.Helper()

	data, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("could not marshal %T: %v", value, err)
	}
	return string(data)
}

// variantRepositorySaveAll saves the four JSON files of variant b.
func variantRepositorySaveAll(t *testing.T, repository types.VariantRepository) {
	t.Helper()

	if err := repository.SaveVariantRecord(variantRepositoryTestRecord()); err != nil {
		t.Fatalf("save record failed: %v", err)
	}
	if err := repository.SaveVariantLint(designmodels.VariantLetterB, variantRepositoryTestLint()); err != nil {
		t.Fatalf("save lint failed: %v", err)
	}
	if err := repository.SaveVariantReview(designmodels.VariantLetterB, variantRepositoryTestReview()); err != nil {
		t.Fatalf("save review failed: %v", err)
	}
	if err := repository.SaveVariantScore(designmodels.VariantLetterB, variantRepositoryTestScore()); err != nil {
		t.Fatalf("save score failed: %v", err)
	}
}

// variantRepositoryFinder loads one of the four JSON files of variant b and returns only the error.
type variantRepositoryFinder struct {
	fileName string
	find     func(repository types.VariantRepository) error
}

// variantRepositoryFinders lists the four finders in the order pick checks them.
func variantRepositoryFinders() []variantRepositoryFinder {
	return []variantRepositoryFinder{
		{fileName: "variant.json", find: func(repository types.VariantRepository) error {
			_, err := repository.FindVariantRecord(designmodels.VariantLetterB)
			return err
		}},
		{fileName: "lint.json", find: func(repository types.VariantRepository) error {
			_, err := repository.FindVariantLint(designmodels.VariantLetterB)
			return err
		}},
		{fileName: "review.json", find: func(repository types.VariantRepository) error {
			_, err := repository.FindVariantReview(designmodels.VariantLetterB)
			return err
		}},
		{fileName: "score.json", find: func(repository types.VariantRepository) error {
			_, err := repository.FindVariantScore(designmodels.VariantLetterB)
			return err
		}},
	}
}

// T01 (R23): every JSON file comes back equal after a save, at the §4.3 paths, two-space indented.
func TestVariantRepositorySaveThenFindReturnsEqualFiles(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	repository := designrepositories.NewVariantRepository(fileStore)

	variantRepositorySaveAll(t, repository)
	foundRecord, recordError := repository.FindVariantRecord(designmodels.VariantLetterB)
	foundLint, lintError := repository.FindVariantLint(designmodels.VariantLetterB)
	foundReview, reviewError := repository.FindVariantReview(designmodels.VariantLetterB)
	foundScore, scoreError := repository.FindVariantScore(designmodels.VariantLetterB)

	if err := errors.Join(recordError, lintError, reviewError, scoreError); err != nil {
		t.Fatalf("find failed: %v", err)
	}
	if variantRepositoryJSON(t, foundRecord) != variantRepositoryJSON(t, variantRepositoryTestRecord()) {
		t.Errorf("record changed in the round trip:\n%s\nwant\n%s", variantRepositoryJSON(t, foundRecord), variantRepositoryJSON(t, variantRepositoryTestRecord()))
	}
	if !foundRecord.CreatedAt.Equal(variantRepositoryTestTime) {
		t.Errorf("expected created_at %v, got %v", variantRepositoryTestTime, foundRecord.CreatedAt)
	}
	if variantRepositoryJSON(t, foundLint) != variantRepositoryJSON(t, variantRepositoryTestLint()) {
		t.Errorf("lint changed in the round trip: %s", variantRepositoryJSON(t, foundLint))
	}
	if variantRepositoryJSON(t, foundReview) != variantRepositoryJSON(t, variantRepositoryTestReview()) {
		t.Errorf("review changed in the round trip: %s", variantRepositoryJSON(t, foundReview))
	}
	if variantRepositoryJSON(t, foundScore) != variantRepositoryJSON(t, variantRepositoryTestScore()) {
		t.Errorf("score changed in the round trip: %s", variantRepositoryJSON(t, foundScore))
	}
	if repository.VariantSpecPath(designmodels.VariantLetterB) != "variants/b/spec.yaml" {
		t.Errorf("unexpected spec path %q", repository.VariantSpecPath(designmodels.VariantLetterB))
	}
	if repository.VariantFilePath(designmodels.VariantLetterB, "score.json") != "variants/b/score.json" {
		t.Errorf("unexpected file path %q", repository.VariantFilePath(designmodels.VariantLetterB, "score.json"))
	}
	for _, fileName := range []string{"variant.json", "lint.json", "review.json", "score.json"} {
		data, err := fileStore.ReadFile("runs/current/work/variants/b/" + fileName)
		if err != nil {
			t.Fatalf("expected variants/b/%s to be written: %v", fileName, err)
		}
		if !strings.HasPrefix(string(data), "{\n  \"schema_version\": 1,") {
			t.Errorf("expected two-space indented JSON in %s, got %q", fileName, string(data))
		}
	}
}

// T02 (R23, edge cases E-39): unknown fields, trailing data, another version or an empty file are ErrVariantFileCorrupt (exit 2).
func TestVariantRepositoryRejectsUnknownFieldsTrailingDataAndOtherVersions(t *testing.T) {
	changes := []struct {
		name   string
		change func(text string) string
	}{
		{name: "unknown field", change: func(text string) string { return strings.Replace(text, "{", `{"notes": "x",`, 1) }},
		{name: "trailing data", change: func(text string) string { return text + "{}" }},
		{name: "version 2", change: func(text string) string {
			return strings.Replace(text, `"schema_version": 1`, `"schema_version": 2`, 1)
		}},
		{name: "empty file", change: func(text string) string { return "" }},
	}

	for _, finder := range variantRepositoryFinders() {
		for _, change := range changes {
			t.Run(finder.fileName+" "+change.name, func(t *testing.T) {
				fileStore := storage.NewMemoryFileStore()
				repository := designrepositories.NewVariantRepository(fileStore)
				variantRepositorySaveAll(t, repository)
				path := "runs/current/work/variants/b/" + finder.fileName
				savedBytes, err := fileStore.ReadFile(path)
				if err != nil {
					t.Fatalf("arrange: %v", err)
				}
				if err := fileStore.WriteFile(path, []byte(change.change(string(savedBytes)))); err != nil {
					t.Fatalf("arrange: %v", err)
				}

				findError := finder.find(repository)

				var corruptError *designerrors.ErrVariantFileCorrupt
				if !errors.As(findError, &corruptError) {
					t.Fatalf("expected ErrVariantFileCorrupt, got %v", findError)
				}
				if corruptError.Path != "variants/b/"+finder.fileName {
					t.Errorf("expected logical path %q, got %q", "variants/b/"+finder.fileName, corruptError.Path)
				}
				if sharederrors.ExitCodeFor(findError) != sharederrors.ExitCodeInvalidInput {
					t.Errorf("expected exit code 2, got %d", sharederrors.ExitCodeFor(findError))
				}
			})
		}
	}
}

// T03 (R23): a missing file is an fs.ErrNotExist error, so the service can turn it into ErrVariantNotFound.
func TestVariantRepositoryMissingFileIsNotExist(t *testing.T) {
	repository := designrepositories.NewVariantRepository(storage.NewMemoryFileStore())

	for _, finder := range variantRepositoryFinders() {
		t.Run(finder.fileName, func(t *testing.T) {
			findError := finder.find(repository)

			if !errors.Is(findError, fs.ErrNotExist) {
				t.Errorf("expected an fs.ErrNotExist error, got %v", findError)
			}
		})
	}
}

// T04 (R05, R23): DeleteVariant removes all five files of one letter only, and a second delete is fine.
func TestVariantRepositoryDeleteVariantRemovesEveryFileAndIgnoresMissingOnes(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	repository := designrepositories.NewVariantRepository(fileStore)
	variantRepositorySaveAll(t, repository)
	if err := fileStore.WriteFile("variants/b/spec.yaml", []byte("version: 1\n")); err != nil {
		t.Fatalf("arrange: %v", err)
	}
	if err := fileStore.WriteFile("variants/a/spec.yaml", []byte("version: 1\n")); err != nil {
		t.Fatalf("arrange: %v", err)
	}

	firstError := repository.DeleteVariant(designmodels.VariantLetterB)
	secondError := repository.DeleteVariant(designmodels.VariantLetterB)

	if firstError != nil || secondError != nil {
		t.Fatalf("expected both deletes to succeed, got %v and %v", firstError, secondError)
	}
	for _, fileName := range []string{"spec.yaml", "variant.json", "lint.json", "review.json", "score.json"} {
		exists, err := fileStore.FileExists("variants/b/" + fileName)
		if err != nil || exists {
			t.Errorf("expected variants/b/%s to be gone (exists %v, error %v)", fileName, exists, err)
		}
	}
	otherExists, err := fileStore.FileExists("variants/a/spec.yaml")
	if err != nil || !otherExists {
		t.Errorf("expected variant a to be untouched (exists %v, error %v)", otherExists, err)
	}
}
