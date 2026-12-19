package build_test

import (
	"strings"
	"testing"

	python "harness_cli/compile-target/python"
	"harness_cli/internal/assets"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// T8 (S01-103, S01-153): the export carries a .gitignore that keeps .venv out of git, and .venv is in no file list.
func TestPythonExportWritesAGitignoreForTheEnvironment(t *testing.T) {
	for _, framework := range []string{"python", "crewai", "langgraph"} {
		t.Run(framework, func(t *testing.T) {
			outputStore := storage.NewMemoryFileStore()
			target, err := python.NewTarget(framework, assets.PythonProjectFiles, assets.PythonNodeBodyStubTemplate, typeScriptTargetFixedHash)
			if err != nil {
				t.Fatalf("could not build the %s target: %v", framework, err)
			}

			result, err := target.Compile(newXPostingCompileSpec(), testutil.NewJobSearchIntent(), outputStore)

			if err != nil {
				t.Fatalf("could not compile: %v", err)
			}
			ignore, readError := outputStore.ReadFile(".gitignore")
			if readError != nil || !strings.Contains(string(ignore), ".venv/") {
				t.Errorf(".gitignore = %q (%v), want a .venv/ line", ignore, readError)
			}
			foundIgnore := false
			for _, path := range result.Files {
				foundIgnore = foundIgnore || path == ".gitignore"
				if strings.HasPrefix(path, ".venv") {
					t.Errorf("the file list must never hold %q", path)
				}
			}
			if !foundIgnore {
				t.Errorf("expected .gitignore in the file list, got %v", result.Files)
			}
		})
	}
}

// T8 (S01-103): compiling again into a folder that already has a .venv keeps every file of it and does not list it.
func TestPythonExportRebuildKeepsTheEnvironment(t *testing.T) {
	outputStore := storage.NewMemoryFileStore()
	if err := outputStore.WriteFile(".venv/bin/python", []byte("environment python")); err != nil {
		t.Fatal(err)
	}
	if err := outputStore.WriteFile(".venv/lib/site-packages/crewai/__init__.py", []byte("package")); err != nil {
		t.Fatal(err)
	}
	target, err := python.NewTarget("crewai", assets.PythonProjectFiles, assets.PythonNodeBodyStubTemplate, typeScriptTargetFixedHash)
	if err != nil {
		t.Fatalf("could not build the target: %v", err)
	}

	result, err := target.Compile(newXPostingCompileSpec(), testutil.NewJobSearchIntent(), outputStore)

	if err != nil {
		t.Fatalf("could not compile: %v", err)
	}
	for _, path := range []string{".venv/bin/python", ".venv/lib/site-packages/crewai/__init__.py"} {
		exists, existsError := outputStore.FileExists(path)
		if existsError != nil || !exists {
			t.Errorf("expected %s kept by the rebuild", path)
		}
	}
	for _, path := range result.Files {
		if strings.HasPrefix(path, ".venv") {
			t.Errorf("the file list must never hold %q", path)
		}
	}
}
