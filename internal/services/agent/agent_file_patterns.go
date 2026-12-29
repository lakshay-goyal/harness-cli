package agent

import (
	"errors"
	"path"
	"regexp"
	"strings"

	"harness_cli/internal/apperrors/agenterrors"
)

// What a part of a glob means as a regular expression. * and ? never go into another folder; only ** does.
const (
	anyFoldersExpression       = `(?:.*/)?`
	anyPathExpression          = `.*`
	anyNamePartExpression      = `[^/]*`
	anyNameCharacterExpression = `[^/]`
)

// The reasons the model sees when a glob cannot be used.
var (
	errUnclosedSet     = errors.New("a [ is never closed, or nothing is between [ and ]")
	errUnclosedChoice  = errors.New("a { is never closed")
	errNothingToEscape = errors.New(`nothing follows the last \`)
)

// filePattern is a glob that list_project_files and grep_project can match files with.
type filePattern struct {
	// expression is nil when no glob was given; then every file matches.
	expression *regexp.Regexp
	// matchesPath is true for a glob with a slash: it is about the path below the searched folder. Any other glob is
	// about the name alone.
	matchesPath bool
}

// compileFilePattern turns a glob such as src/**/*.ts or *.{ts,go} into a filePattern. A malformed glob such as "[a-"
// is refused.
func compileFilePattern(glob string) (filePattern, error) {
	if glob == "" {
		return filePattern{}, nil
	}
	// ./src and /src both mean src in the searched folder, and src/ means everything in it.
	relativeGlob := strings.TrimPrefix(strings.TrimPrefix(glob, "./"), "/")
	if strings.HasSuffix(relativeGlob, "/") {
		relativeGlob += "**"
	}
	translator := &globTranslator{glob: []rune(relativeGlob)}
	expressionText, err := translator.translate()
	if err != nil {
		return filePattern{}, agenterrors.NewErrInvalidSearchPattern(glob, err)
	}
	expression, err := regexp.Compile(`(?s)\A(?:` + expressionText + `)\z`)
	if err != nil {
		return filePattern{}, agenterrors.NewErrInvalidSearchPattern(glob, err)
	}
	return filePattern{expression: expression, matchesPath: strings.Contains(glob, "/")}, nil
}

// matches reports whether a file or folder matches. relativePath is its path below the searched folder, with forward
// slashes.
func (pattern filePattern) matches(relativePath string) bool {
	if pattern.expression == nil {
		return true
	}
	if pattern.matchesPath {
		return pattern.expression.MatchString(relativePath)
	}
	return pattern.expression.MatchString(path.Base(relativePath))
}

// globTranslator writes a glob as a regular expression, one character after another.
type globTranslator struct {
	glob        []rune
	position    int // of the next character to read
	openChoices int // how many { are not closed yet
	expression  strings.Builder
}

// translate returns the regular expression of the whole glob.
func (translator *globTranslator) translate() (string, error) {
	for translator.position < len(translator.glob) {
		if err := translator.translateNext(); err != nil {
			return "", err
		}
	}
	if translator.openChoices > 0 {
		return "", errUnclosedChoice
	}
	return translator.expression.String(), nil
}

// translateNext writes the expression of the next character, or of the group that starts with it.
func (translator *globTranslator) translateNext() error {
	character := translator.glob[translator.position]
	translator.position++
	isInsideChoice := translator.openChoices > 0
	switch {
	case character == '*':
		translator.translateStar()
	case character == '?':
		translator.expression.WriteString(anyNameCharacterExpression)
	case character == '[':
		return translator.translateSet()
	case character == '\\':
		return translator.translateEscaped()
	case character == '{':
		translator.openChoices++
		translator.expression.WriteString("(?:")
	case character == ',' && isInsideChoice:
		translator.expression.WriteString("|")
	case character == '}' && isInsideChoice:
		translator.openChoices--
		translator.expression.WriteString(")")
	default:
		translator.expression.WriteString(regexp.QuoteMeta(string(character)))
	}
	return nil
}

// translateStar writes * (any part of a name), ** (any path) or **/ (any number of folders, also none).
func (translator *globTranslator) translateStar() {
	rest := string(translator.glob[translator.position:])
	switch {
	case strings.HasPrefix(rest, "*/"):
		translator.position += len("*/")
		translator.expression.WriteString(anyFoldersExpression)
	case strings.HasPrefix(rest, "*"):
		translator.position += len("*")
		translator.expression.WriteString(anyPathExpression)
	default:
		translator.expression.WriteString(anyNamePartExpression)
	}
}

// translateEscaped writes the character after a backslash as itself.
func (translator *globTranslator) translateEscaped() error {
	if translator.position >= len(translator.glob) {
		return errNothingToEscape
	}
	translator.expression.WriteString(regexp.QuoteMeta(string(translator.glob[translator.position])))
	translator.position++
	return nil
}

// translateSet writes a character set such as [a-z], or [!a-z] and [^a-z] for every other character.
func (translator *globTranslator) translateSet() error {
	set, _, isClosed := strings.Cut(string(translator.glob[translator.position:]), "]")
	translator.position += len([]rune(set)) + len("]")
	isNegated := strings.HasPrefix(set, "!") || strings.HasPrefix(set, "^")
	if isNegated {
		set = set[1:]
	}
	if !isClosed || set == "" {
		return errUnclosedSet
	}
	quotedSet := regexp.QuoteMeta(set) // the - of a range stays as it is
	if isNegated {
		quotedSet = "^/" + quotedSet // a set never matches the slash between two folders
	}
	translator.expression.WriteString("[" + quotedSet + "]")
	return nil
}
