package build_test

import (
	"testing"

	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// T3: the fixed demo news-email design uses the same blocks and compiles for all six frameworks.
func TestDemoIntentIsValidInAllSixFrameworksWithTheSameBlocks(t *testing.T) {
	store := storage.NewMemoryFileStore()
	if err := store.WriteFile("spec.yaml", testutil.SpecTestdata(t, "demo_news_email_fixed.yaml")); err != nil {
		t.Fatal(err)
	}
	spec, err := designrepositories.NewSpecRepository(store).FindSpec("spec.yaml")
	if err != nil {
		t.Fatal(err)
	}
	blockNames := map[string]bool{}
	for _, node := range spec.Nodes {
		if node.Block != "" {
			blockNames[node.Block] = true
		}
	}
	if len(blockNames) == 0 {
		t.Fatal("expected the fixed demo spec to use blocks")
	}
	targets := oneCheckAllTargets(t)
	for _, framework := range oneCheckAllFrameworks {
		t.Run(framework, func(t *testing.T) {
			intent := testutil.NewXPostingIntent()
			intent.Target = &sharedmodels.ProductTarget{Framework: framework}
			copySpec := *spec
			copySpec.Target = &sharedmodels.ProductTarget{Framework: framework}
			if problems := targets[framework].CheckSpec(&copySpec, intent); len(problems) != 0 {
				t.Fatalf("CheckSpec refused the demo design: %+v", problems)
			}
			if _, err := targets[framework].Compile(&copySpec, intent, storage.NewMemoryFileStore()); err != nil {
				t.Fatalf("Compile refused the demo design: %v", err)
			}
		})
	}
}
