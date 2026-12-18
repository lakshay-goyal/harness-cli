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

// typeScriptScanState tracks whether the scanner is inside a block comment or string.
type typeScriptScanState struct {
	inBlock  bool
	inString byte
	escaped  bool
}

// stripTypeScriptComments removes // and /* */ comments and blanks the contents of string literals, keeping
// newlines so line numbers stay. Strings are blanked so text like "catch {}" is never scanned as code.
func stripTypeScriptComments(text string) string {
	out := []byte{}
	state := typeScriptScanState{}
	for index := 0; index < len(text); index++ {
		current := text[index]
		if state.inBlock {
			index = stripBlockCommentByte(&out, text, index, &state)
			continue
		}
		if state.inString != 0 {
			out = append(out, blankKeepingNewline(current))
			state.escaped, state.inString = advanceStringState(current, state.inString, state.escaped)
			continue
		}
		if current == '"' || current == '\'' || current == '`' {
			state.inString = current
			out = append(out, current)
			continue
		}
		if nextIndex, started := startTypeScriptComment(&out, text, index, &state); started {
			index = nextIndex
			continue
		}
		out = append(out, current)
	}
	return string(out)
}

// stripBlockCommentByte blanks one byte of a block comment and closes it on */.
func stripBlockCommentByte(out *[]byte, text string, index int, state *typeScriptScanState) int {
	current := text[index]
	if current == '*' && index+1 < len(text) && text[index+1] == '/' {
		*out = append(*out, ' ', ' ')
		state.inBlock = false
		return index + 1
	}
	*out = append(*out, blankKeepingNewline(current))
	return index
}

// startTypeScriptComment starts a line or block comment when one begins at index.
func startTypeScriptComment(out *[]byte, text string, index int, state *typeScriptScanState) (int, bool) {
	if text[index] != '/' || index+1 >= len(text) {
		return index, false
	}
	switch text[index+1] {
	case '/':
		return appendLineComment(out, text, index), true
	case '*':
		state.inBlock = true
		*out = append(*out, ' ', ' ')
		return index + 1, true
	}
	return index, false
}

// appendLineComment blanks the rest of a line comment up to its newline.
func appendLineComment(out *[]byte, text string, index int) int {
	for index < len(text) && text[index] != '\n' {
		*out = append(*out, ' ')
		index++
	}
	if index < len(text) {
		*out = append(*out, '\n')
	}
	return index
}

// blankKeepingNewline blanks one byte but keeps a newline so line numbers stay exact.
func blankKeepingNewline(current byte) byte {
	if current == '\n' {
		return '\n'
	}
	return ' '
}

// advanceStringState updates the escaped flag and closes a plain string when its quote is reached.
func advanceStringState(current byte, inString byte, escaped bool) (bool, byte) {
	if escaped {
		return false, inString
	}
	if current == '\\' {
		return true, inString
	}
	if current == inString {
		return false, 0
	}
	return false, inString
}

// matchingBrace finds the closing brace matching the opening one, ignoring strings and braces inside them.
func matchingBrace(text string, openIndex int) int {
	depth := 0
	inString := byte(0)
	escaped := false
	for index := openIndex; index < len(text); index++ {
		current := text[index]
		if inString != 0 {
			escaped, inString = advanceStringState(current, inString, escaped)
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
		if strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}
		match := pyExceptPattern.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		blockLines, headerKeyword := pythonExceptBlock(lines, index, line, len(match[1]))
		lineNumber := index + 1
		if isExceptPass(blockLines) {
			problems = append(problems, BodyHidingProblem{Line: lineNumber, Kind: HidingExceptPass, Detail: "except pass hides the error"})
			continue
		}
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

// pythonExceptBlock collects the lines of one except block and the header keyword before its colon.
func pythonExceptBlock(lines []string, index int, line string, exceptIndent int) ([]string, string) {
	colon := strings.Index(line, ":")
	if colon < 0 {
		return nil, ""
	}
	blockLines := []string{}
	if header := strings.TrimSpace(line[colon+1:]); header != "" {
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
	return blockLines, strings.TrimSpace(line[:colon])
}

// pythonMaskState tracks the literal or comment a Python byte is in.
type pythonMaskState struct {
	inString  byte
	triple    bool
	escaped   bool
	inComment bool
}

// maskPythonLiterals blanks comments and string literal contents (single, double and triple quoted) with spaces,
// preserving newlines and indentation so line numbers stay exact. Code inside a docstring or prompt string is not
// scanned as Python.
func maskPythonLiterals(body string) string {
	out := []byte(body)
	state := pythonMaskState{}
	for index := 0; index < len(body); index++ {
		current := body[index]
		if current == '\n' {
			resetPythonMaskOnNewline(out, index, &state)
			continue
		}
		if state.inComment {
			out[index] = ' '
			continue
		}
		if state.inString != 0 {
			index = maskPythonStringAt(out, body, index, &state)
			continue
		}
		if current == '#' {
			state.inComment = true
			out[index] = ' '
			continue
		}
		if current == '"' || current == '\'' {
			index = openPythonString(out, body, index, &state)
		}
	}
	return string(out)
}

// resetPythonMaskOnNewline ends a line comment and a plain string at a newline.
func resetPythonMaskOnNewline(out []byte, index int, state *pythonMaskState) {
	out[index] = '\n'
	state.inComment = false
	if state.inString != 0 && !state.triple {
		state.inString = 0
		state.escaped = false
	}
}

// maskPythonStringAt blanks one byte inside a Python string literal and returns the next index to scan.
func maskPythonStringAt(out []byte, body string, index int, state *pythonMaskState) int {
	current := body[index]
	if state.escaped {
		out[index] = ' '
		state.escaped = false
		return index
	}
	if current == '\\' {
		out[index] = ' '
		state.escaped = true
		return index
	}
	if state.triple {
		if current == state.inString && index+2 < len(body) && body[index+1] == state.inString && body[index+2] == state.inString {
			out[index] = ' '
			out[index+1] = ' '
			out[index+2] = ' '
			state.inString = 0
			state.triple = false
			return index + 2
		}
		out[index] = ' '
		return index
	}
	out[index] = ' '
	if current == state.inString {
		state.inString = 0
	}
	return index
}

// openPythonString blanks an opening quote or triple quote and starts a string literal.
func openPythonString(out []byte, body string, index int, state *pythonMaskState) int {
	current := body[index]
	if index+2 < len(body) && body[index+1] == current && body[index+2] == current {
		out[index], out[index+1], out[index+2] = ' ', ' ', ' '
		state.inString = current
		state.triple = true
		return index + 2
	}
	out[index] = ' '
	state.inString = current
	state.triple = false
	return index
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
