package build_test

import (
	"testing"
)

// Checkpoint C B1: a plain Python product without connectors needs no framework packages, so an empty or
// comment-only requirements.txt is still proof of plain Python. A missing file and CrewAI/LangGraph packages still
// fail.
func TestPlainPythonEmptyRequirementsIsDetected(t *testing.T) {
	for _, testCase := range []struct {
		name    string
		content string
	}{
		{name: "empty", content: ""},
		{name: "comment-only", content: "# Written by Forge.\n"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			product := compileFrameworkProduct(t, "python")
			if err := product.store.WriteFile(product.filePath("requirements.txt"), []byte(testCase.content)); err != nil {
				t.Fatal(err)
			}

			detection := product.detect()

			if detection.Framework != "python" {
				t.Fatalf("plain Python with %s requirements.txt was detected as %q (%q)", testCase.name, detection.Framework, detection.Reasons)
			}
		})
	}
}
