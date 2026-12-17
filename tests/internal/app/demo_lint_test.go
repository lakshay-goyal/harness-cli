package app_test

import (
	"testing"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// T3: the fixed demo design passes every lint rule with the demo intent.
func TestFixedDemoSpecPassesEveryLintRuleWithDemoIntent(t *testing.T) {
	forgeFileStore := storage.NewMemoryFileStore()
	if err := forgeFileStore.WriteFile(designmodels.DefaultSpecPath, testutil.SpecTestdata(t, "demo_news_email_fixed.yaml")); err != nil {
		t.Fatal(err)
	}
	intent := testutil.NewNewsEmailIntent()
	if err := intakerepositories.NewIntentRepository(forgeFileStore).SaveIntent(intent); err != nil {
		t.Fatal(err)
	}
	application := buildCheckApp(t, forgeFileStore)
	report, err := application.SpecLintService.LintSpec(designmodels.DefaultSpecPath)
	if err != nil {
		t.Fatalf("fixed demo spec must pass lint, got error %v and report %+v", err, report)
	}
	if !report.Passed || len(report.Findings) != 0 {
		t.Errorf("expected zero findings for the fixed demo spec, got %+v", report.Findings)
	}
}
