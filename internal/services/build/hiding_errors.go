package build

import (
	"fmt"
	"regexp"
	"strings"
)

// Kinds of code that hides an error (S07 step 5).
const (
	HidingEmptyCatch      = "empty_catch"
	HidingExceptPass      = "except_pass"
	HidingBareExcept      = "bare_except"
	HidingReturnFromError = "return_normal_from_error"
)

// BodyHidingProblem is one place in a step body that hides an error, with its 1-based line number.
type BodyHidingProblem struct {
	Line   int
	Kind   string
	Detail string
}

var (
	tsCatchPattern  = regexp.MustCompile(`\bcatch\s*(\([^)]*\))?\s*\{`)
	tsReturnToken   = regexp.MustCompile(`\breturn\b`)
	pyExceptPattern = regexp.MustCompile(`^(\s*)except\b[^:]*:`)
)

// FindHidingProblems finds code that hides errors: an empty catch in TypeScript, except: pass or a bare except
// in Python, and a normal return from an error block without a matching fallback rule in the spec.
func FindHidingProblems(language string, body string, rules []string) []BodyHidingProblem {
	if strings.HasPrefix(strings.ToLower(language), "python") {
		return findPythonHidingProblems(body, rules)
	}
	return findTypeScriptHidingProblems(body, rules)
}

// findTypeScriptHidingProblems scans TypeScript with brace-aware block scanning, ignoring comments and strings.
func findTypeScriptHidingProblems(body string, rules []string) []BodyHidingProblem {
	cleaned := stripTypeScriptComments(body)
	problems := []BodyHidingProblem{}
	for offset := 0; offset < len(cleaned); {
		location := tsCatchPattern.FindStringIndex(cleaned[offset:])
		if location == nil {
			break
		}
		start := offset + location[0]
		brace := offset + location[1] - 1
		endBrace := matchingBrace(cleaned, brace)
		if endBrace < 0 {
			break
		}
		lineNumber := lineOfByte(body, start)
		block := cleaned[brace+1 : endBrace]
		trimmed := strings.TrimSpace(block)
		if trimmed == "" || onlyPunctuation(trimmed) {
			problems = append(problems, BodyHidingProblem{Line: lineNumber, Kind: HidingEmptyCatch, Detail: "empty catch block hides the error"})
		} else if !SpecAllowsErrorFallback(rules) && hasTSNormalReturn(block) {
			problems = append(problems, BodyHidingProblem{Line: lineNumber, Kind: HidingReturnFromError, Detail: "catch returns a normal value without a spec rule"})
		}
		offset = endBrace + 1
	}
	return problems
}

// stripTypeScriptComments removes // and /* */ comments and blanks the contents of string literals, keeping
// newlines so line numbers stay. Strings are blanked so text like "catch {}" is never scanned as code.
func stripTypeScriptComments(text string) string {
	out := []byte{}
	inBlock := false
	inString := byte(0)
	escaped := false
	for index := 0; index < len(text); index++ {
		current := text[index]
		if inBlock {
			if current == '*' && index+1 < len(text) && text[index+1] == '/' {
				out = append(out, ' ', ' ')
				index++
				inBlock = false
				continue
			}
			if current == '\n' {
				out = append(out, '\n')
			} else {
				out = append(out, ' ')
			}
			continue
		}
		if inString != 0 {
			if current == '\n' {
				out = append(out, '\n')
			} else {
				out = append(out, ' ')
			}
			if escaped {
				escaped = false
				continue
			}
			if current == '\\' {
				escaped = true
				continue
			}
			if current == inString {
				inString = 0
			}
			continue
		}
		if current == '"' || current == '\'' || current == '`' {
			inString = current
			out = append(out, current)
			continue
		}
		if current == '/' && index+1 < len(text) && text[index+1] == '/' {
			for index < len(text) && text[index] != '\n' {
				out = append(out, ' ')
				index++
			}
			if index < len(text) {
				out = append(out, '\n')
			}
			continue
		}
		if current == '/' && index+1 < len(text) && text[index+1] == '*' {
			inBlock = true
			out = append(out, ' ', ' ')
			index++
			continue
		}
		out = append(out, current)
	}
	return string(out)
}

// matchingBrace finds the closing brace matching the opening one, ignoring strings and braces inside them.
func matchingBrace(text string, openIndex int) int {
	depth := 0
	inString := byte(0)
	escaped := false
	for index := openIndex; index < len(text); index++ {
		current := text[index]
		if inString != 0 {
			if escaped {
				escaped = false
				continue
			}
			if current == '\\' {
				escaped = true
				continue
			}
			if current == inString {
				inString = 0
			}
			continue
		}
		if current == '"' || current == '\'' || current == '`' {
			inString = current
			continue
		}
		if current == '{' {
			depth++
		}
		if current == '}' {
			depth--
			if depth == 0 {
				return index
			}
		}
	}
	return -1
}

// onlyPunctuation reports whether a block only holds semicolons (for example `;`).
func onlyPunctuation(text string) bool {
	for _, character := range text {
		if character != ';' && character != '\n' && character != '\t' && character != ' ' {
			return false
		}
	}
	return true
}

// hasTSNormalReturn reports whether a catch block has a return not followed by throw on the same line.
func hasTSNormalReturn(block string) bool {
	for _, line := range strings.Split(block, "\n") {
		if tsReturnToken.MatchString(line) && !strings.Contains(line, "throw") {
			return true
		}
	}
	return false
}

// lineOfByte returns the 1-based line number of a byte offset in text.
func lineOfByte(text string, offset int) int {
	if offset > len(text) {
		offset = len(text)
	}
	return strings.Count(text[:offset], "\n") + 1
}

// findPythonHidingProblems scans Python with indentation-aware blocks, ignoring comments and string literals.
func findPythonHidingProblems(body string, rules []string) []BodyHidingProblem {
	problems := []BodyHidingProblem{}
	lines := strings.Split(maskPythonLiterals(body), "\n")
	for index := 0; index < len(lines); index++ {
		line := lines[index]
		trimmedLine := strings.TrimSpace(line)
		if strings.HasPrefix(trimmedLine, "#") {
			continue
		}
		match := pyExceptPattern.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		exceptIndent := len(match[1])
		header := strings.TrimSpace(line[strings.Index(line, ":")+1:])
		blockLines := []string{}
		if header != "" {
			blockLines = append(blockLines, header)
		}
		for next := index + 1; next < len(lines); next++ {
			nextLine := lines[next]
			if strings.TrimSpace(nextLine) == "" || strings.HasPrefix(strings.TrimSpace(nextLine), "#") {
				continue
			}
			if leadingSpaces(nextLine) <= exceptIndent {
				break
			}
			blockLines = append(blockLines, nextLine)
		}
		lineNumber := index + 1
		if isExceptPass(blockLines) {
			problems = append(problems, BodyHidingProblem{Line: lineNumber, Kind: HidingExceptPass, Detail: "except pass hides the error"})
			continue
		}
		headerKeyword := strings.TrimSpace(line[:strings.Index(line, ":")])
		if headerKeyword == "except" {
			problems = append(problems, BodyHidingProblem{Line: lineNumber, Kind: HidingBareExcept, Detail: "bare except hides the error"})
			continue
		}
		if !SpecAllowsErrorFallback(rules) && pythonBlockReturns(blockLines) {
			problems = append(problems, BodyHidingProblem{Line: lineNumber, Kind: HidingReturnFromError, Detail: "except returns a normal value without a spec rule"})
		}
	}
	return problems
}

// maskPythonLiterals blanks comments and string literal contents (single, double and triple quoted) with spaces,
// preserving newlines and indentation so line numbers stay exact. Code inside a docstring or prompt string is not
// scanned as Python.
func maskPythonLiterals(body string) string {
	out := []byte(body)
	inString := byte(0)
	triple := false
	escaped := false
	inComment := false
	for index := 0; index < len(body); index++ {
		current := body[index]
		if current == '\n' {
			out[index] = '\n'
			inComment = false
			if inString != 0 && !triple {
				inString = 0
				escaped = false
			}
			continue
		}
		if inComment {
			out[index] = ' '
			continue
		}
		if inString != 0 {
			out[index] = ' '
			if escaped {
				escaped = false
				continue
			}
			if current == '\\' {
				escaped = true
				continue
			}
			if triple {
				if current == inString && index+2 < len(body) && body[index+1] == inString && body[index+2] == inString {
					out[index+1] = ' '
					out[index+2] = ' '
					index += 2
					inString = 0
					triple = false
				}
				continue
			}
			if current == inString {
				inString = 0
			}
			continue
		}
		if current == '#' {
			inComment = true
			out[index] = ' '
			continue
		}
		if current == '"' || current == '\'' {
			if index+2 < len(body) && body[index+1] == current && body[index+2] == current {
				out[index], out[index+1], out[index+2] = ' ', ' ', ' '
				index += 2
				inString = current
				triple = true
				continue
			}
			out[index] = ' '
			inString = current
			triple = false
			continue
		}
	}
	return string(out)
}

// leadingSpaces counts spaces before the first non-space character.
func leadingSpaces(line string) int {
	count := 0
	for _, character := range line {
		if character == ' ' {
			count++
			continue
		}
		if character == '\t' {
			count += 4
			continue
		}
		break
	}
	return count
}

// isExceptPass reports whether every statement of an except block is pass.
func isExceptPass(blockLines []string) bool {
	hasStatement := false
	for _, line := range blockLines {
		trimmed := strings.TrimSpace(strings.SplitN(line, "#", 2)[0])
		if trimmed == "" {
			continue
		}
		hasStatement = true
		if trimmed != "pass" {
			return false
		}
	}
	return hasStatement
}

// pythonBlockReturns reports whether an except block returns a normal value.
func pythonBlockReturns(blockLines []string) bool {
	for _, line := range blockLines {
		trimmed := strings.TrimSpace(strings.SplitN(line, "#", 2)[0])
		if strings.HasPrefix(trimmed, "return") {
			return true
		}
	}
	return false
}

// SpecAllowsErrorFallback says whether the node's spec rules allow returning a normal fallback from an error.
func SpecAllowsErrorFallback(rules []string) bool {
	fallbackWords := []string{"fallback", "default value", "return a normal", "continue on error", "skip the item", "ignore the error", "graceful"}
	for _, rule := range rules {
		lowered := strings.ToLower(rule)
		for _, word := range fallbackWords {
			if strings.Contains(lowered, word) {
				return true
			}
		}
	}
	return false
}

// HidingProblemText formats a hiding problem for the one retry prompt, naming its line.
func HidingProblemText(problem BodyHidingProblem) string {
	return fmt.Sprintf("line %d: %s (%s). Fix the error handling instead of hiding it.", problem.Line, problem.Detail, problem.Kind)
}
