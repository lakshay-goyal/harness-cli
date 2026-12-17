package lintrules_test

import (
	"testing"

	"harness_cli/compile-target/definitions"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/services/design"
	"harness_cli/internal/services/lintrules"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// T3: the demo news-email regression spec fails L0-10, L0-12, L0-13, L0-14 and L0-15; the fixed spec passes them.
func TestDemoNewsEmailRegressionSpecFailsTheNewRules(t *testing.T) {
	brokenInput := demoNewsEmailInput(t, "demo_news_email.yaml")
	brokenRules := []types.Rule{
		lintrules.NewConcreteSourceRule(), lintrules.NewApprovalPayloadRule(), lintrules.NewFailureRouteRule(),
		lintrules.NewTestDataRule(), lintrules.NewTriggerOutputRule(), lintrules.NewTruthfulEffectsRule(),
	}
	failedIDs := map[string]bool{}
	for _, rule := range brokenRules {
		for _, finding := range policyCheckWithoutPanic(t, rule, brokenInput) {
			if finding.Severity == designmodels.LintSeverityError {
				failedIDs[finding.RuleID] = true
			}
		}
	}
	for _, wanted := range []string{"L0-10", "L0-12", "L0-13", "L0-14", "L0-15"} {
		if !failedIDs[wanted] {
			t.Errorf("expected the demo regression spec to fail %s, got %v", wanted, failedIDs)
		}
	}
	fixedInput := demoNewsEmailInput(t, "demo_news_email_fixed.yaml")
	for _, rule := range brokenRules {
		if findings := policyCheckWithoutPanic(t, rule, fixedInput); len(findings) != 0 {
			t.Errorf("expected the fixed demo spec to pass %s, got %+v", rule.ID(), findings)
		}
	}
}

func demoNewsEmailInput(t *testing.T, fileName string) types.LintInput {
	t.Helper()
	store := storage.NewMemoryFileStore()
	if err := store.WriteFile("spec.yaml", testutil.SpecTestdata(t, fileName)); err != nil {
		t.Fatal(err)
	}
	spec, err := designrepositories.NewSpecRepository(store).FindSpec("spec.yaml")
	if err != nil {
		t.Fatal(err)
	}
	intent := testutil.NewXPostingIntent()
	intent.Target = &sharedmodels.ProductTarget{Framework: "typescript"}
	return types.LintInput{Spec: spec, Intent: intent, Now: testutil.FixedTime}
}

// T3: the fixed demo design uses blocks ready for all six frameworks, with the same blocks.
func TestFixedDemoSpecIsValidForAllSixFrameworksWithTheSameBlocks(t *testing.T) {
	catalogue, err := definitions.DefaultBlockCatalogue()
	if err != nil {
		t.Fatal(err)
	}
	spec := demoNewsEmailInput(t, "demo_news_email_fixed.yaml").Spec
	blocks := []string{}
	for _, node := range spec.Nodes {
		if node.Block != "" {
			blocks = append(blocks, node.Block)
		}
	}
	if len(blocks) == 0 {
		t.Fatal("expected the fixed demo spec to use blocks")
	}
	for _, framework := range intakemodels.FrameworkOptions() {
		for _, blockName := range blocks {
			if !catalogue.FrameworkSupports(framework, blockName) {
				t.Errorf("block %s is not ready for %s", blockName, framework)
			}
		}
		copySpec := *spec
		copySpec.Target = &sharedmodels.ProductTarget{Framework: framework}
		if problems := newDemoSpecService(storage.NewMemoryFileStore()).CheckSpec(&copySpec); len(problems) != 0 {
			t.Errorf("%s: fixed demo spec must pass CheckSpec, got %+v", framework, problems)
		}
	}
}

// newDemoSpecService builds the real spec service used by the demo CheckSpec check.
func newDemoSpecService(store types.FileStore) types.SpecService {
	return design.NewSpecService(designrepositories.NewSpecRepository(store), testutil.DiscardLogger())
}
