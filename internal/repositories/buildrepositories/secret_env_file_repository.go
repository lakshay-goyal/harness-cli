package buildrepositories

import (
	"errors"
	"io/fs"
	"path/filepath"
	"strings"

	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/storage"
)

// Fixed text of the secret files (feature 006).
const (
	projectGitignoreFileName = ".gitignore"
	envExportPrefix          = "export "
	envCommentPrefix         = "#"
	envAssignment            = "="
	envInlineCommentStart    = " #"
	envExampleHeader         = "# The secrets this workflow needs. Copy the names into .env and fill in the values there.\n" +
		"# Forge never asks for them while it builds; run \"forge resume\" once .env is filled in.\n"
	envFileHeader = "# Fill in every value, then run \"forge resume\". Forge keeps this file out of git.\n"
)

// SecretEnvFileRepository reads and writes the project's .env and .env.example files.
type SecretEnvFileRepository interface {
	// FindEnvEntries reads .env. A missing file gives no entries and no error.
	FindEnvEntries() ([]buildmodels.SecretEnvEntry, error)
	// AppendEnvNames adds "NAME=" for each name to the end of .env, creating it when missing. Lines already in the
	// file are kept byte for byte. The file is readable by its owner only.
	AppendEnvNames(names []string) error
	// SaveEnvExample writes .env.example with "NAME=" for each name.
	SaveEnvExample(names []string) error
	// IgnoreEnvFileInGit adds ".env" to the project's .gitignore when the line is not there yet.
	IgnoreEnvFileInGit() error
	// EnvFilePath and EnvExamplePath say where the files are kept (used in messages).
	EnvFilePath() string
	EnvExamplePath() string
}

type secretEnvFileRepository struct {
	fileStore storage.SecretFileStore
}

// NewSecretEnvFileRepository creates a SecretEnvFileRepository on the project folder's store.
func NewSecretEnvFileRepository(fileStore storage.SecretFileStore) SecretEnvFileRepository {
	return &secretEnvFileRepository{fileStore: fileStore}
}

// FindEnvEntries reads .env and returns its NAME=value lines in file order.
func (repository *secretEnvFileRepository) FindEnvEntries() ([]buildmodels.SecretEnvEntry, error) {
	data, err := repository.fileStore.ReadFile(buildmodels.SecretEnvFileName)
	if errors.Is(err, fs.ErrNotExist) {
		return []buildmodels.SecretEnvEntry{}, nil
	}
	if err != nil {
		return nil, err
	}
	return ParseEnvText(string(data)), nil
}

// AppendEnvNames adds one empty "NAME=" line per name, after the lines the user already wrote.
func (repository *secretEnvFileRepository) AppendEnvNames(names []string) error {
	existing, err := repository.fileStore.ReadFile(buildmodels.SecretEnvFileName)
	if errors.Is(err, fs.ErrNotExist) {
		existing = []byte(envFileHeader)
		err = nil
	}
	if err != nil {
		return err
	}
	text := string(existing)
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	return repository.fileStore.WriteSecretFile(buildmodels.SecretEnvFileName, []byte(text+emptyEnvLines(names)))
}

// SaveEnvExample writes the example file from scratch: it only ever holds names.
func (repository *secretEnvFileRepository) SaveEnvExample(names []string) error {
	return repository.fileStore.WriteFile(buildmodels.SecretEnvExampleFileName, []byte(envExampleHeader+emptyEnvLines(names)))
}

// IgnoreEnvFileInGit keeps the user's filled-in .env out of git; other .gitignore lines are kept.
func (repository *secretEnvFileRepository) IgnoreEnvFileInGit() error {
	existing, err := repository.fileStore.ReadFile(projectGitignoreFileName)
	if errors.Is(err, fs.ErrNotExist) {
		return repository.fileStore.WriteFile(projectGitignoreFileName, []byte(buildmodels.SecretEnvFileName+"\n"))
	}
	if err != nil {
		return err
	}
	if textHasLine(string(existing), buildmodels.SecretEnvFileName) {
		return nil
	}
	updated := string(existing)
	if updated != "" && !strings.HasSuffix(updated, "\n") {
		updated += "\n"
	}
	return repository.fileStore.WriteFile(projectGitignoreFileName, []byte(updated+buildmodels.SecretEnvFileName+"\n"))
}

// EnvFilePath returns the absolute path of .env.
func (repository *secretEnvFileRepository) EnvFilePath() string {
	return filepath.Join(repository.fileStore.RootDirectory(), buildmodels.SecretEnvFileName)
}

// EnvExamplePath returns the absolute path of .env.example.
func (repository *secretEnvFileRepository) EnvExamplePath() string {
	return filepath.Join(repository.fileStore.RootDirectory(), buildmodels.SecretEnvExampleFileName)
}

// ParseEnvText reads NAME=value lines. Blank lines, CR line ends and # comment lines are skipped, a leading
// "export " is dropped, and a line without "=" or with a blank name is skipped. See parseEnvValue for the value.
func ParseEnvText(text string) []buildmodels.SecretEnvEntry {
	entries := []buildmodels.SecretEnvEntry{}
	for _, rawLine := range strings.Split(text, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, envCommentPrefix) {
			continue
		}
		line = strings.TrimPrefix(line, envExportPrefix)
		name, value, hasAssignment := strings.Cut(line, envAssignment)
		name = strings.TrimSpace(name)
		if !hasAssignment || name == "" {
			continue
		}
		entries = append(entries, buildmodels.SecretEnvEntry{Name: name, Value: parseEnvValue(value)})
	}
	return entries
}

// parseEnvValue reads one value the way dotenv files are usually read. A value that starts with a quote ends at the
// next same quote, and anything after it (such as a comment) is dropped; a value with no closing quote is kept as
// written. An unquoted value ends before " #", so "secret # note" is "secret"; a "#" inside a word is kept.
func parseEnvValue(rawValue string) string {
	value := strings.TrimSpace(rawValue)
	if value == "" {
		return value
	}
	quote := value[0]
	if quote == '"' || quote == '\'' {
		closing := strings.IndexByte(value[1:], quote)
		if closing < 0 {
			return value
		}
		return value[1 : closing+1]
	}
	if commentStart := strings.Index(value, envInlineCommentStart); commentStart >= 0 {
		return strings.TrimSpace(value[:commentStart])
	}
	return value
}

// emptyEnvLines is one "NAME=" line per name.
func emptyEnvLines(names []string) string {
	var lines strings.Builder
	for _, name := range names {
		lines.WriteString(name + envAssignment + "\n")
	}
	return lines.String()
}

// textHasLine reports whether one line of the text is exactly wantedLine (spaces around it ignored).
func textHasLine(text string, wantedLine string) bool {
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) == wantedLine {
			return true
		}
	}
	return false
}
