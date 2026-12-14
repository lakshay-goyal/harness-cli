package execution_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	execution "harness_cli/internal/services/execution"

	"harness_cli/internal/apperrors/executionerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
)

// execTestPersonaYAMLBody is a valid persona file without its name line or gates block.
const execTestPersonaYAMLBody = `schema_version: %VERSION%
id: exec-tester
%NAME%
default_free_text_answer: No preference.
hidden_requirements:
  - id: H1
    text: Only remote roles.
    slots: [preferences]
    keywords: [remote]
    answer: Remote only, please.
    recall:
      fields: [constraints]
      contains_any: [remote]
`

// execTestPersonaYAML returns a persona file with the given schema version, name line and gates block.
func execTestPersonaYAML(version string, nameLine string, gatesBlock string) string {
	body := strings.ReplaceAll(execTestPersonaYAMLBody, "%VERSION%", version)
	body = strings.ReplaceAll(body, "%NAME%", nameLine)
	return body + gatesBlock
}

// execTestValidPersonaYAML is a persona file that passes every check and approves the sign gate.
func execTestValidPersonaYAML() string {
	return execTestPersonaYAML("1", "name: Robin", "gates:\n  sign_intent: approve\n")
}

// execTestWritePersona writes content to folder/fileName (making the folder) and returns the full path.
func execTestWritePersona(t *testing.T, folder string, fileName string, content string) string {
	t.Helper()
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatalf("could not make %s: %v", folder, err)
	}
	path := filepath.Join(folder, fileName)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("could not write %s: %v", path, err)
	}
	return path
}

// execTestRequirePersonaInvalid fails unless err is ErrExecPersonaInvalid for the path, exit 2.
func execTestRequirePersonaInvalid(t *testing.T, err error, path string) {
	t.Helper()
	var personaInvalid *executionerrors.ErrExecPersonaInvalid
	if !errors.As(err, &personaInvalid) {
		t.Fatalf("expected ErrExecPersonaInvalid, got %T: %v", err, err)
	}
	if personaInvalid.Path != path {
		t.Errorf("expected path %q, got %q", path, personaInvalid.Path)
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput {
		t.Errorf("expected exit 2, got %d", sharederrors.ExitCodeFor(err))
	}
}

// T12 (R10, E06, E07): OpenPersona loads a persona file from its folder and checks it; a missing file is
// ErrExecInputNotFound for persona (3); a broken file or one that fails CheckPersona is ErrExecPersonaInvalid (2).
func TestOpenPersonaLoadsFromFolderAndChecksIt(t *testing.T) {
	folder := t.TempDir()
	validPath := execTestWritePersona(t, folder, "p.yaml", execTestValidPersonaYAML())
	brokenPath := execTestWritePersona(t, folder, "broken.yaml", "schema_version: 1\nid: [not, a, string\n")
	unknownKeyPath := execTestWritePersona(t, folder, "unknown.yaml", execTestValidPersonaYAML()+"favourite_colour: blue\n")
	blankNamePath := execTestWritePersona(t, folder, "blank.yaml", execTestPersonaYAML("1", `name: "  "`, ""))
	missingPath := filepath.Join(folder, "missing.yaml")
	opener := execution.NewExecInputOpener()

	persona, validError := opener.OpenPersona(validPath)
	_, missingError := opener.OpenPersona(missingPath)
	_, brokenError := opener.OpenPersona(brokenPath)
	_, unknownKeyError := opener.OpenPersona(unknownKeyPath)
	_, blankNameError := opener.OpenPersona(blankNamePath)

	if validError != nil {
		t.Fatalf("expected the persona to load, got %v", validError)
	}
	if persona.ID != "exec-tester" || persona.Gates["sign_intent"] != "approve" || len(persona.HiddenRequirements) != 1 {
		t.Errorf("unexpected persona %#v", persona)
	}
	var notFound *executionerrors.ErrExecInputNotFound
	if !errors.As(missingError, &notFound) || notFound.Flag != "persona" || notFound.Path != missingPath {
		t.Errorf("expected ErrExecInputNotFound for persona, got %T: %v", missingError, missingError)
	}
	if sharederrors.ExitCodeFor(missingError) != sharederrors.ExitCodeNotFound {
		t.Errorf("expected exit 3, got %d", sharederrors.ExitCodeFor(missingError))
	}
	execTestRequirePersonaInvalid(t, brokenError, brokenPath)
	execTestRequirePersonaInvalid(t, unknownKeyError, unknownKeyPath)
	execTestRequirePersonaInvalid(t, blankNameError, blankNamePath)
}

// T12 (R02, §4.6): the real opener passes S19's answer-file errors through unchanged and reads the schema with
// ReadOutputSchemaFile, so a missing schema is ErrExecInputNotFound for output-schema (3).
func TestExecInputOpenerPassesAnswerFileAndSchemaErrorsThrough(t *testing.T) {
	folder := t.TempDir()
	missingAnswers := filepath.Join(folder, "answers.json")
	missingSchema := filepath.Join(folder, "schema.json")
	opener := execution.NewExecInputOpener()

	_, answersError := opener.OpenAnswerFile(missingAnswers)
	_, schemaError := opener.ReadOutputSchema(missingSchema)

	var answerFileMissing *sharederrors.ErrAnswerFileNotFound
	if !errors.As(answersError, &answerFileMissing) || sharederrors.ExitCodeFor(answersError) != sharederrors.ExitCodeNotFound {
		t.Errorf("expected S19's ErrAnswerFileNotFound (3), got %T: %v", answersError, answersError)
	}
	var schemaMissing *executionerrors.ErrExecInputNotFound
	if !errors.As(schemaError, &schemaMissing) || schemaMissing.Flag != "output-schema" {
		t.Errorf("expected ErrExecInputNotFound for output-schema, got %T: %v", schemaError, schemaError)
	}
}

// T12 (R02; review F05): the real opener opens a valid S19 answer file, and the prompter it returns answers from it.
func TestExecInputOpenerOpensAValidAnswerFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "answers.json")
	if err := os.WriteFile(path, []byte(`{"schema_version": 1, "answers": {"q-trigger": "daily"}}`), 0o600); err != nil {
		t.Fatalf("could not write %s: %v", path, err)
	}
	question := sharedmodels.Question{ID: "q-trigger", Slot: "trigger", Kind: sharedmodels.QuestionKindSingleChoice, Text: "When?",
		Options: []sharedmodels.QuestionOption{{Value: "daily"}, {Value: "weekly"}}, Default: "weekly"}

	answerFilePrompter, openError := execution.NewExecInputOpener().OpenAnswerFile(path)
	if openError != nil || answerFilePrompter == nil {
		t.Fatalf("expected the answer file to open, got %v", openError)
	}
	answer, askError := answerFilePrompter.Ask(question)

	if askError != nil {
		t.Fatalf("expected an answer, got %v", askError)
	}
	if answer.QuestionID != "q-trigger" || strings.Join(answer.Values, ",") != "daily" || answer.UsedDefault {
		t.Errorf("expected daily from the file, got %#v", answer)
	}
}

// T29 (R10, E29; finder E-13): a persona whose gates block lists an _override gate is refused by CheckPersona,
// so OpenPersona returns ErrExecPersonaInvalid (exit 2).
func TestOpenPersonaRefusesAnOverrideGate(t *testing.T) {
	path := execTestWritePersona(t, t.TempDir(), "p.yaml", execTestPersonaYAML("1", "name: Robin", "gates:\n  G1_override: approve\n"))

	persona, err := execution.NewExecInputOpener().OpenPersona(path)

	execTestRequirePersonaInvalid(t, err, path)
	if persona != nil {
		t.Errorf("expected no persona, got %#v", persona)
	}
}

// T31 (R10; finder E-10, E-11): the persona folder is the file's folder, so absolute paths, folders with spaces,
// bare file names and relative paths all load; a folder, an old schema version or an unreadable file is
// ErrExecPersonaInvalid (2), never exit 1 or a panic.
func TestOpenPersonaHandlesRelativePathsSpacesAndBadFiles(t *testing.T) {
	workingFolder := t.TempDir()
	execTestWritePersona(t, workingFolder, "p.yaml", execTestValidPersonaYAML())
	spacedPath := execTestWritePersona(t, filepath.Join(workingFolder, "sub dir"), "my persona.yaml", execTestValidPersonaYAML())
	oldVersionPath := execTestWritePersona(t, workingFolder, "old.yaml", execTestPersonaYAML("0", "name: Robin", ""))
	newerVersionPath := execTestWritePersona(t, workingFolder, "newer.yaml", execTestPersonaYAML("2", "name: Robin", ""))
	folderPath := filepath.Join(workingFolder, "sub dir")
	t.Chdir(workingFolder)
	opener := execution.NewExecInputOpener()

	for _, loadablePath := range []string{"p.yaml", "./p.yaml", "sub dir/my persona.yaml", spacedPath} {
		persona, err := opener.OpenPersona(loadablePath)
		if err != nil || persona == nil || persona.ID != "exec-tester" {
			t.Errorf("expected %q to load, got %v", loadablePath, err)
		}
	}
	_, folderError := opener.OpenPersona(folderPath)
	_, oldVersionError := opener.OpenPersona(oldVersionPath)
	_, newerVersionError := opener.OpenPersona(newerVersionPath)

	execTestRequirePersonaInvalid(t, folderError, folderPath)
	execTestRequirePersonaInvalid(t, oldVersionError, oldVersionPath)
	execTestRequirePersonaInvalid(t, newerVersionError, newerVersionPath)
}

// T31 (R10; finder E-11): a persona file nobody may read is ErrExecPersonaInvalid (2).
func TestOpenPersonaWithAnUnreadableFileReturnsPersonaInvalid(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can read a file with mode 000, so the unreadable case cannot be made")
	}
	path := execTestWritePersona(t, t.TempDir(), "p.yaml", execTestValidPersonaYAML())
	if err := os.Chmod(path, 0o000); err != nil {
		t.Fatalf("could not make the file unreadable: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0o600) })

	_, err := execution.NewExecInputOpener().OpenPersona(path)

	execTestRequirePersonaInvalid(t, err, path)
}

// T47 (S75 R36, §4.7; finder E20, E21, E22): the real opener's BenchWorkspaceMarkerExists is true only for a
// regular .forge-bench-workspace file in an absolute folder (spaces allowed); a missing marker, a folder named like
// the marker, a dangling link, a blank or a relative folder are false (fail closed); a folder that cannot be read
// is an error.
func TestBenchWorkspaceMarkerExistsNeedsARegularMarkerFile(t *testing.T) {
	opener := execution.NewExecInputOpener()
	root := t.TempDir()
	withMarker := filepath.Join(root, "bench task", "workspace")
	withoutMarker := filepath.Join(root, "plain project")
	markerIsFolder := filepath.Join(root, "folder marker")
	danglingLink := filepath.Join(root, "dangling link")
	for _, folder := range []string{withMarker, withoutMarker, markerIsFolder, danglingLink} {
		if err := os.MkdirAll(folder, 0o755); err != nil {
			t.Fatalf("could not make %s: %v", folder, err)
		}
	}
	if err := os.WriteFile(filepath.Join(withMarker, ".forge-bench-workspace"), []byte("job-search-agent\n"), 0o644); err != nil {
		t.Fatalf("could not write the marker: %v", err)
	}
	if err := os.Mkdir(filepath.Join(markerIsFolder, ".forge-bench-workspace"), 0o755); err != nil {
		t.Fatalf("could not make the marker folder: %v", err)
	}
	if err := os.Symlink(filepath.Join(root, "nowhere"), filepath.Join(danglingLink, ".forge-bench-workspace")); err != nil {
		t.Fatalf("could not make the dangling link: %v", err)
	}
	testCases := []struct {
		name     string
		folder   string
		expected bool
	}{
		{name: "marker file in a folder with spaces (finder E21)", folder: withMarker, expected: true},
		{name: "no marker", folder: withoutMarker, expected: false},
		{name: "marker is a folder (finder E20)", folder: markerIsFolder, expected: false},
		{name: "marker is a dangling link (finder E20)", folder: danglingLink, expected: false},
		{name: "blank folder (finder E22)", folder: "", expected: false},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			exists, err := opener.BenchWorkspaceMarkerExists(testCase.folder)

			if err != nil || exists != testCase.expected {
				t.Errorf("expected (%t, nil), got (%t, %v)", testCase.expected, exists, err)
			}
		})
	}

	t.Run("a relative folder is never trusted (finder E20)", func(t *testing.T) {
		t.Chdir(filepath.Join(root, "bench task"))

		exists, err := opener.BenchWorkspaceMarkerExists("workspace")

		if err != nil || exists {
			t.Errorf("expected (false, nil) for a relative folder, got (%t, %v)", exists, err)
		}
	})

	t.Run("a folder that cannot be read is an error", func(t *testing.T) {
		lockedParent := filepath.Join(root, "locked")
		lockedFolder := filepath.Join(lockedParent, "workspace")
		if err := os.MkdirAll(lockedFolder, 0o755); err != nil {
			t.Fatalf("could not make %s: %v", lockedFolder, err)
		}
		if err := os.Chmod(lockedParent, 0o000); err != nil {
			t.Fatalf("could not lock %s: %v", lockedParent, err)
		}
		t.Cleanup(func() { _ = os.Chmod(lockedParent, 0o755) })
		if os.Geteuid() == 0 {
			t.Skip("root can read every folder, so the permission error cannot happen")
		}

		exists, err := opener.BenchWorkspaceMarkerExists(lockedFolder)

		if err == nil || exists {
			t.Errorf("expected an error, got (%t, %v)", exists, err)
		}
	})
}
