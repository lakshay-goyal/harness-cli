package services

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"harness_cli/internal/apperrors"
	"harness_cli/internal/models"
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
	var personaInvalid *apperrors.ErrExecPersonaInvalid
	if !errors.As(err, &personaInvalid) {
		t.Fatalf("expected ErrExecPersonaInvalid, got %T: %v", err, err)
	}
	if personaInvalid.Path != path {
		t.Errorf("expected path %q, got %q", path, personaInvalid.Path)
	}
	if apperrors.ExitCodeFor(err) != apperrors.ExitCodeInvalidInput {
		t.Errorf("expected exit 2, got %d", apperrors.ExitCodeFor(err))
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
	opener := NewExecInputOpener()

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
	var notFound *apperrors.ErrExecInputNotFound
	if !errors.As(missingError, &notFound) || notFound.Flag != "persona" || notFound.Path != missingPath {
		t.Errorf("expected ErrExecInputNotFound for persona, got %T: %v", missingError, missingError)
	}
	if apperrors.ExitCodeFor(missingError) != apperrors.ExitCodeNotFound {
		t.Errorf("expected exit 3, got %d", apperrors.ExitCodeFor(missingError))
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
	opener := NewExecInputOpener()

	_, answersError := opener.OpenAnswerFile(missingAnswers)
	_, schemaError := opener.ReadOutputSchema(missingSchema)

	var answerFileMissing *apperrors.ErrAnswerFileNotFound
	if !errors.As(answersError, &answerFileMissing) || apperrors.ExitCodeFor(answersError) != apperrors.ExitCodeNotFound {
		t.Errorf("expected S19's ErrAnswerFileNotFound (3), got %T: %v", answersError, answersError)
	}
	var schemaMissing *apperrors.ErrExecInputNotFound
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
	question := models.Question{ID: "q-trigger", Slot: "trigger", Kind: models.QuestionKindSingleChoice, Text: "When?",
		Options: []models.QuestionOption{{Value: "daily"}, {Value: "weekly"}}, Default: "weekly"}

	answerFilePrompter, openError := NewExecInputOpener().OpenAnswerFile(path)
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

	persona, err := NewExecInputOpener().OpenPersona(path)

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
	opener := NewExecInputOpener()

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

	_, err := NewExecInputOpener().OpenPersona(path)

	execTestRequirePersonaInvalid(t, err, path)
}
