package shared_test

import (
	"os"
	"path/filepath"
	"testing"

	shared "harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// T16 (R14, R17, R18; D14, D15; finder E13, E30): "**" matches zero or more whole segments, "*" one segment;
// deny matching ignores letter case (Unicode case folding), allow matching does not.
func TestMatchPathPatternHandlesStarsAndDoubleStars(t *testing.T) {
	testCases := []struct {
		name        string
		pattern     string
		patternPath string
		ignoreCase  bool
		expected    bool
	}{
		{name: "star matches one segment", pattern: "src/nodes/*/body.ts", patternPath: "src/nodes/draft_post/body.ts", expected: true},
		{name: "star does not match two segments", pattern: "src/nodes/*/body.ts", patternPath: "src/nodes/a/b/body.ts", expected: false},
		{name: "lone star does not cross a slash", pattern: "*", patternPath: "a/b", expected: false},
		{name: "exact file", pattern: ".forge/spec.yaml", patternPath: ".forge/spec.yaml", expected: true},
		{name: "exact file does not match a sibling", pattern: ".forge/spec.yaml", patternPath: ".forge/spec.yml", expected: false},
		{name: "double star matches zero segments", pattern: "prompts/**", patternPath: "prompts", expected: true},
		{name: "double star matches one segment", pattern: "prompts/**", patternPath: "prompts/a.md", expected: true},
		{name: "double star matches many segments", pattern: "prompts/**", patternPath: "prompts/a/b/c.md", expected: true},
		{name: "double star needs the whole first segment", pattern: "prompts/**", patternPath: "promptsx/a.md", expected: false},
		{name: "leading double star matches zero segments", pattern: "**/body.ts", patternPath: "body.ts", expected: true},
		{name: "leading double star matches many segments", pattern: "**/body.ts", patternPath: "a/b/body.ts", expected: true},
		{name: "middle double star matches zero segments", pattern: "a/**/b", patternPath: "a/b", expected: true},
		{name: "middle double star matches many segments", pattern: "a/**/b", patternPath: "a/x/y/b", expected: true},
		{name: "protected folder itself matches its double star", pattern: ".forge/profiles/**", patternPath: ".forge/profiles", expected: true},
		{name: "deny ignores case", pattern: ".forge/judge/**", patternPath: ".FORGE/Judge/cases.json", ignoreCase: true, expected: true},
		{name: "allow keeps case", pattern: ".forge/judge/**", patternPath: ".FORGE/Judge/cases.json", ignoreCase: false, expected: false},
		{name: "allow keeps case for node bodies", pattern: "src/nodes/*/body.ts", patternPath: "SRC/nodes/a/body.ts", ignoreCase: false, expected: false},
		{name: "deny folds the long s like APFS", pattern: ".forge/sessions/**", patternPath: ".forge/ſessions/s.json", ignoreCase: true, expected: true},
		{name: "deny with star ignores case", pattern: "evals/*", patternPath: "EVALS/Case.json", ignoreCase: true, expected: true},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			matched := shared.MatchPathPattern(testCase.pattern, testCase.patternPath, testCase.ignoreCase)

			if matched != testCase.expected {
				t.Errorf("matchPathPattern(%q, %q, ignoreCase=%v): expected %v, got %v",
					testCase.pattern, testCase.patternPath, testCase.ignoreCase, testCase.expected, matched)
			}
		})
	}
}

// T17 (R14; E10, E11, E23, E27; finder E19, E20, E21, E22): a written path becomes a pattern path relative
// to the project, or ".forge/…" when it lies in the forge folder; anything else is outside.
func TestClassifyTargetPathMapsForgeAndProjectPaths(t *testing.T) {
	nestedForge := types.ToolGateSettings{ProjectDirectory: "/proj", ForgeDirectory: "/proj/.forge"}
	separateForge := types.ToolGateSettings{ProjectDirectory: "/proj", ForgeDirectory: "/data/forge"}
	renamedForge := types.ToolGateSettings{ProjectDirectory: "/proj", ForgeDirectory: "/proj/state"}
	trailingSlashes := types.ToolGateSettings{ProjectDirectory: "/proj/", ForgeDirectory: "/proj/.forge/"}
	spacedFolders := types.ToolGateSettings{ProjectDirectory: "/my proj", ForgeDirectory: "/my proj/.forge"}

	testCases := []struct {
		name                string
		settings            types.ToolGateSettings
		targetPath          string
		expectedPatternPath string
		expectedInside      bool
	}{
		{name: "relative project file", settings: nestedForge, targetPath: "src/a.ts", expectedPatternPath: "src/a.ts", expectedInside: true},
		{name: "absolute project file", settings: nestedForge, targetPath: "/proj/src/nodes/a/body.ts", expectedPatternPath: "src/nodes/a/body.ts", expectedInside: true},
		{name: "relative forge file", settings: nestedForge, targetPath: ".forge/spec.yaml", expectedPatternPath: ".forge/spec.yaml", expectedInside: true},
		{name: "absolute forge file", settings: nestedForge, targetPath: "/proj/.forge/spec.yaml", expectedPatternPath: ".forge/spec.yaml", expectedInside: true},
		{name: "dot dot cleaned into the forge folder (E10)", settings: nestedForge, targetPath: "src/nodes/../../.forge/state.json", expectedPatternPath: ".forge/state.json", expectedInside: true},
		{name: "project root", settings: nestedForge, targetPath: ".", expectedPatternPath: ".", expectedInside: true},
		{name: "dot slash prefix", settings: nestedForge, targetPath: "./src/a.ts", expectedPatternPath: "src/a.ts", expectedInside: true},
		{name: "absolute system file (E11)", settings: nestedForge, targetPath: "/etc/passwd", expectedInside: false},
		{name: "escape with dot dot (E11)", settings: nestedForge, targetPath: "../other/x", expectedInside: false},
		{name: "sibling folder with the same prefix", settings: nestedForge, targetPath: "/proj2/x", expectedInside: false},
		{name: "NUL byte (E27)", settings: nestedForge, targetPath: "src/a\x00.ts", expectedInside: false},
		{name: "home folder is never the project", settings: nestedForge, targetPath: "~", expectedInside: false},
		{name: "path below the home folder", settings: nestedForge, targetPath: "~/.ssh/id_rsa", expectedInside: false},
		{name: "forge folder elsewhere, absolute", settings: separateForge, targetPath: "/data/forge/spec.yaml", expectedPatternPath: ".forge/spec.yaml", expectedInside: true},
		{name: "forge folder elsewhere, project .forge (E23)", settings: separateForge, targetPath: "/proj/.forge/x", expectedInside: false},
		{name: "forge folder elsewhere, relative .forge", settings: separateForge, targetPath: ".forge/x", expectedInside: false},
		{name: "forge folder elsewhere, .FORGE in another case", settings: separateForge, targetPath: ".FORGE/x", expectedInside: false},
		{name: "forge folder elsewhere, project file", settings: separateForge, targetPath: "src/a.ts", expectedPatternPath: "src/a.ts", expectedInside: true},
		{name: "renamed forge folder inside the project", settings: renamedForge, targetPath: "state/spec.yaml", expectedPatternPath: ".forge/spec.yaml", expectedInside: true},
		{name: "renamed forge folder itself", settings: renamedForge, targetPath: "/proj/state", expectedPatternPath: ".forge", expectedInside: true},
		{name: "renamed forge folder, project .forge", settings: renamedForge, targetPath: ".forge/x", expectedInside: false},
		{name: "settings with trailing slashes, project file", settings: trailingSlashes, targetPath: "src/a.ts", expectedPatternPath: "src/a.ts", expectedInside: true},
		{name: "settings with trailing slashes, forge file", settings: trailingSlashes, targetPath: "/proj/.forge/spec.yaml", expectedPatternPath: ".forge/spec.yaml", expectedInside: true},
		{name: "folders with spaces", settings: spacedFolders, targetPath: "/my proj/src/a b.ts", expectedPatternPath: "src/a b.ts", expectedInside: true},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			patternPath, inside := shared.ClassifyTargetPath(testCase.settings, testCase.targetPath)

			if inside != testCase.expectedInside {
				t.Fatalf("classifyTargetPath(%q): expected inside=%v, got %v (pattern path %q)",
					testCase.targetPath, testCase.expectedInside, inside, patternPath)
			}
			if inside && patternPath != testCase.expectedPatternPath {
				t.Errorf("classifyTargetPath(%q): expected pattern path %q, got %q", testCase.targetPath, testCase.expectedPatternPath, patternPath)
			}
		})
	}
}

// realTempDirectoryForTest returns t.TempDir() with its own symbolic links resolved (macOS /var → /private/var).
func realTempDirectoryForTest(t *testing.T) string {
	t.Helper()
	realDirectory, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("arrange: %v", err)
	}
	return realDirectory
}

// T18 (R15): ResolveExistingPath resolves symbolic links of the longest existing prefix and keeps the missing tail.
func TestResolveExistingPathFollowsSymlinksOfExistingPrefix(t *testing.T) {
	temporaryDirectory := t.TempDir()
	realTemporaryDirectory, err := filepath.EvalSymlinks(temporaryDirectory)
	if err != nil {
		t.Fatalf("arrange: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(temporaryDirectory, "real", "sub"), 0o755); err != nil {
		t.Fatalf("arrange: %v", err)
	}
	if err := os.WriteFile(filepath.Join(temporaryDirectory, "real", "sub", "file.ts"), []byte("x"), 0o644); err != nil {
		t.Fatalf("arrange: %v", err)
	}
	if err := os.Symlink(filepath.Join(temporaryDirectory, "real"), filepath.Join(temporaryDirectory, "link")); err != nil {
		t.Fatalf("arrange: %v", err)
	}
	testCases := []struct {
		name         string
		writtenPath  string
		expectedPath string
	}{
		{name: "existing file, no link", writtenPath: filepath.Join(temporaryDirectory, "real", "sub", "file.ts"), expectedPath: filepath.Join(realTemporaryDirectory, "real", "sub", "file.ts")},
		{name: "existing file through a link", writtenPath: filepath.Join(temporaryDirectory, "link", "sub", "file.ts"), expectedPath: filepath.Join(realTemporaryDirectory, "real", "sub", "file.ts")},
		{name: "missing tail through a link", writtenPath: filepath.Join(temporaryDirectory, "link", "new", "deeper", "body.ts"), expectedPath: filepath.Join(realTemporaryDirectory, "real", "new", "deeper", "body.ts")},
		{name: "missing tail, no link", writtenPath: filepath.Join(temporaryDirectory, "real", "new.ts"), expectedPath: filepath.Join(realTemporaryDirectory, "real", "new.ts")},
		{name: "the root folder itself", writtenPath: temporaryDirectory, expectedPath: realTemporaryDirectory},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			realPath, err := shared.ResolveExistingPath(testCase.writtenPath)

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if realPath != testCase.expectedPath {
				t.Errorf("expected %q, got %q", testCase.expectedPath, realPath)
			}
		})
	}
}

// T30 (R15; finder E25, E27): broken trees never hang; a link loop is an error; a dangling link is never
// reported as an ordinary path (that would let a write create the link's target outside the project).
func TestResolveExistingPathHandlesBrokenAndOddTrees(t *testing.T) {
	realTemporaryDirectory := realTempDirectoryForTest(t)
	loopOne := filepath.Join(realTemporaryDirectory, "loop_one")
	loopTwo := filepath.Join(realTemporaryDirectory, "loop_two")
	danglingLink := filepath.Join(realTemporaryDirectory, "dangling")
	plainFile := filepath.Join(realTemporaryDirectory, "file.txt")
	if err := os.Symlink(loopTwo, loopOne); err != nil {
		t.Fatalf("arrange: %v", err)
	}
	if err := os.Symlink(loopOne, loopTwo); err != nil {
		t.Fatalf("arrange: %v", err)
	}
	if err := os.Symlink(filepath.Join(realTemporaryDirectory, "nowhere", "target.ts"), danglingLink); err != nil {
		t.Fatalf("arrange: %v", err)
	}
	if err := os.WriteFile(plainFile, []byte("x"), 0o644); err != nil {
		t.Fatalf("arrange: %v", err)
	}

	t.Run("link loop is an error", func(t *testing.T) {
		_, err := shared.ResolveExistingPath(filepath.Join(loopOne, "x.ts"))

		if err == nil {
			t.Error("expected an error for a symbolic link loop")
		}
	})

	t.Run("dangling link is an error or a different real path", func(t *testing.T) {
		realPath, err := shared.ResolveExistingPath(danglingLink)

		if err == nil && realPath == danglingLink {
			t.Errorf("expected an error or the link target, got the written path %q", realPath)
		}
	})

	t.Run("a file in the middle of the path", func(t *testing.T) {
		writtenPath := filepath.Join(plainFile, "x.ts")

		realPath, err := shared.ResolveExistingPath(writtenPath)

		if err == nil && realPath != writtenPath {
			t.Errorf("expected an error or %q, got %q", writtenPath, realPath)
		}
	})

	t.Run("an entirely missing tree", func(t *testing.T) {
		writtenPath := filepath.Join(realTemporaryDirectory, "missing", "a", "b", "c.ts")

		realPath, err := shared.ResolveExistingPath(writtenPath)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if realPath != writtenPath {
			t.Errorf("expected %q, got %q", writtenPath, realPath)
		}
	})
}
