package build_test

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/adapters/processadapters"
	"harness_cli/internal/config"
	"harness_cli/internal/models/sharedmodels"
	build "harness_cli/internal/services/build"
	"harness_cli/internal/storage"
)

// environmentReportingTest is a step test that writes down what it can see of the shell.
const environmentReportingTest = `import { writeFileSync } from "node:fs";
import { test } from "node:test";

test("writes a shell variable", () => {
  writeFileSync("seen.txt", ` + "`${process.env.DEMO_SHELL_SECRET} ${process.env.FORGE_DIR}`" + `);
});
`

// SI-6: a step test run by real node does not see a secret of the user's shell. It still sees FORGE_DIR.
func TestNodeTestFileRunnerHidesTheShellEnvironment(t *testing.T) {
	nodeCommand := typeScriptNodeCommandOrSkip(t)
	t.Setenv("DEMO_SHELL_SECRET", "shell-secret-4711")
	t.Setenv(config.ForgeDirectoryEnvName, ".forge")
	nodeConfig, err := config.LoadNodeConfig()
	if err != nil {
		t.Fatalf("could not load the node settings: %v", err)
	}
	folder := t.TempDir()
	fileStore := storage.NewLocalFileStore(folder)
	if err := fileStore.WriteFile(l1TestFilePath, []byte(environmentReportingTest)); err != nil {
		t.Fatalf("could not write the test file: %v", err)
	}
	nodeRunner := processadapters.NewCheckNodeRunner(nodeCommand, processadapters.NewProcessRunner(), time.Now, nodeConfig.CheckEnvironment)
	testFileRunner := build.NewNodeTestFileRunner(nodeRunner, fileStore, build.DefaultNodeTestFileRunnerSettings())

	result, err := testFileRunner.RunTestFile(context.Background(), l1TestFilePath)

	if err != nil || result.Status != sharedmodels.CheckStatusPass {
		t.Fatalf("expected the step test to pass, got %+v, %v", result, err)
	}
	seen, err := fileStore.ReadFile("seen.txt")
	if err != nil {
		t.Fatalf("could not read what the test saw: %v", err)
	}
	if strings.TrimSpace(string(seen)) != "undefined .forge" {
		t.Errorf("expected the secret to be undefined and FORGE_DIR to be .forge, got %q", seen)
	}
	if os.Getenv("DEMO_SHELL_SECRET") == "" {
		t.Error("the variable was not set in Forge's own environment, so the test proved nothing")
	}
}
