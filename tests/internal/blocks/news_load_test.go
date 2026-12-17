package blocks_test

import (
	"os/exec"
	"testing"

	agentsdk "harness_cli/compile-target/agent-sdk"
	n8n "harness_cli/compile-target/n8n"
	python "harness_cli/compile-target/python"
	typeScript "harness_cli/compile-target/typescript"
	"harness_cli/internal/assets"
	"harness_cli/internal/storage"
)

func TestNewsEmailCompiledProjectsLoad(t *testing.T) {
	for _, tc := range []struct {
		name string
		run  func(*storage.LocalFileStore) error
	}{
		{"ts", func(s *storage.LocalFileStore) error {
			target, err := typeScript.NewTarget(assets.TypeScriptTemplateFiles, assets.TypeScriptRuntimeFiles, blockTestHashSpec)
			if err != nil {
				return err
			}
			_, err = target.Compile(newsEmailSpec(), intentForFramework("typescript"), s)
			return err
		}},
		{"agent-sdk", func(s *storage.LocalFileStore) error {
			target, err := agentsdk.NewTarget(assets.AgentSDKTemplateFiles, blockTestHashSpec)
			if err != nil {
				return err
			}
			_, err = target.Compile(newsEmailSpec(), intentForFramework("agent-sdk"), s)
			return err
		}},
		{"python", func(s *storage.LocalFileStore) error {
			target, err := python.NewTarget("python", assets.PythonProjectFiles, assets.PythonNodeBodyStubTemplate, blockTestHashSpec)
			if err != nil {
				return err
			}
			_, err = target.Compile(newsEmailSpec(), intentForFramework("python"), s)
			return err
		}},
		{"n8n", func(s *storage.LocalFileStore) error {
			target, err := n8n.NewTarget(assets.N8nNodeTypesJSON, blockTestHashSpec)
			if err != nil {
				return err
			}
			_, err = target.Compile(newsEmailSpec(), intentForFramework("n8n"), s)
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			store := storage.NewLocalFileStore(dir)
			if err := tc.run(store); err != nil {
				t.Fatalf("compile: %v", err)
			}
			if tc.name == "ts" || tc.name == "agent-sdk" {
				cmd := exec.CommandContext(t.Context(), "node", "src/main.ts", "--check")
				cmd.Dir = dir
				out, err := cmd.CombinedOutput()
				if err != nil {
					t.Fatalf("node check: %v\n%s", err, out)
				}
				t.Logf("node check: %s", out)
			}
			if tc.name == "python" {
				cmd := exec.CommandContext(t.Context(), "python3", "main.py", "--check")
				cmd.Dir = dir
				out, err := cmd.CombinedOutput()
				if err != nil {
					t.Fatalf("python check: %v\n%s", err, out)
				}
				t.Logf("python check: %s", out)
			}
		})
	}
}
