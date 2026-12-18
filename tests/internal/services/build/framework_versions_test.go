package build_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	python "harness_cli/compile-target/python"
	"harness_cli/internal/assets"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// frameworkVersionEntry is one entry of internal/assets/frameworks/versions.json.
type frameworkVersionEntry struct {
	Package     string `json:"package"`
	Version     string `json:"version"`
	PythonMin   string `json:"python_min"`
	PythonBelow string `json:"python_below"`
	Module      string `json:"module"`
	Megabytes   int    `json:"install_megabytes"`
}

// frameworkVersionsFile is versions.json.
type frameworkVersionsFile struct {
	SchemaVersion int                              `json:"schema_version"`
	Frameworks    map[string]frameworkVersionEntry `json:"frameworks"`
}

// readFrameworkVersions decodes the embedded versions file.
func readFrameworkVersions(t *testing.T) frameworkVersionsFile {
	t.Helper()

	// Read from the folder, not from the assets package, so that a missing file fails this test and nothing else.
	content, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "internal", "assets", "frameworks", "versions.json"))
	if err != nil {
		t.Fatalf("versions.json is missing: %v", err)
	}
	var versions frameworkVersionsFile
	if err := json.Unmarshal(content, &versions); err != nil {
		t.Fatalf("versions.json is not valid JSON of the expected shape: %v", err)
	}
	return versions
}

// mcpVersionOf returns the pinned mcp version: the entry whose package is "mcp".
func mcpVersionOf(versions frameworkVersionsFile) string {
	for _, entry := range versions.Frameworks {
		if entry.Package == "mcp" {
			return entry.Version
		}
	}
	return ""
}

// T6 (S01-094, S01-095): the version file is valid and every Python framework has an entry with its Python range.
func TestFrameworkVersionsFileHasAnEntryForEveryPythonFramework(t *testing.T) {
	versions := readFrameworkVersions(t)

	if versions.SchemaVersion != 1 {
		t.Errorf("schema_version = %d, want 1", versions.SchemaVersion)
	}
	plain, found := versions.Frameworks["python"]
	if !found || plain.PythonMin != "3.11" || plain.PythonBelow != "" || plain.Package != "" {
		t.Errorf("python entry = %+v (found %v), want python_min 3.11, no upper limit, no package", plain, found)
	}
	for _, framework := range []string{"crewai", "langgraph"} {
		entry, found := versions.Frameworks[framework]
		if !found || entry.Package != framework || entry.Version == "" || entry.PythonMin != "3.11" || entry.PythonBelow != "3.14" {
			t.Errorf("%s entry = %+v (found %v), want its package, a pinned version and Python 3.11 to below 3.14", framework, entry, found)
		}
		if entry.Module == "" || entry.Megabytes <= 0 { // the short real start imports it; the install line names the size
			t.Errorf("%s entry = %+v, want its module and its install size", framework, entry)
		}
		if strings.ContainsAny(entry.Version, "<>=~^*") {
			t.Errorf("%s version %q must be one exact version", framework, entry.Version)
		}
	}
	if mcpVersionOf(versions) == "" {
		t.Errorf("expected a pinned mcp version in versions.json")
	}
}

// T6 (S01-095, S01-148): the generated requirements.txt of all three Python frameworks pins with == and has one
// entry per package; the versions are the ones in versions.json.
func TestGeneratedRequirementsPinEveryPackageWithDoubleEquals(t *testing.T) {
	versions := readFrameworkVersions(t)
	mcpVersion := mcpVersionOf(versions)
	for _, framework := range []string{"python", "crewai", "langgraph"} {
		t.Run(framework, func(t *testing.T) {
			outputStore := storage.NewMemoryFileStore()
			target, err := python.NewTarget(framework, assets.PythonProjectFiles, assets.PythonNodeBodyStubTemplate, typeScriptTargetFixedHash)
			if err != nil {
				t.Fatalf("could not build the %s target: %v", framework, err)
			}
			if _, err := target.Compile(newXPostingCompileSpec(), testutil.NewJobSearchIntent(), outputStore); err != nil {
				t.Fatalf("could not compile: %v", err)
			}

			requirements, err := outputStore.ReadFile("requirements.txt")

			if err != nil {
				t.Fatalf("no requirements.txt: %v", err)
			}
			text := string(requirements)
			if strings.Contains(text, ">=") || strings.Contains(text, "~=") {
				t.Errorf("requirements.txt must pin with ==, got %q", text)
			}
			wantLines := []string{"mcp==" + mcpVersion}
			if framework != "python" {
				wantLines = append(wantLines, framework+"=="+versions.Frameworks[framework].Version)
			}
			lines := strings.Fields(text)
			if len(lines) != len(wantLines) {
				t.Errorf("requirements.txt = %q, want exactly %q", lines, wantLines)
			}
			for _, wantLine := range wantLines {
				if !strings.Contains("\n"+strings.Join(lines, "\n")+"\n", "\n"+wantLine+"\n") {
					t.Errorf("requirements.txt = %q, missing %q", lines, wantLine)
				}
			}
		})
	}
}
