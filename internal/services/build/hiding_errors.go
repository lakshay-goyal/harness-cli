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

// The hidden-error patterns. Go scans line by line so the line number is exact.
var (
	tsEmptyCatchPattern = regexp.MustCompile(`catch\s*(\([^)]*\))?\s*\{\s*\}`)
	tsCatchLinePattern  = regexp.MustCompile(`\bcatch\s*(\([^)]*\))?\s*\{`)
	tsReturnPattern     = regexp.MustCompile(`\breturn\b`)
	pyExceptLinePattern = regexp.MustCompile(`^\s*except\b[^:]*:`)
	pyReturnPattern     = regexp.MustCompile(`^\s*return\b`)
)

// FindHidingProblems finds code that hides errors: an empty catch in TypeScript, except: pass or a bare except
// in Python, and a normal return from an error block without a matching fallback rule in the spec.
func FindHidingProblems(language string, body string, rules []string) []BodyHidingProblem {
	if strings.HasPrefix(strings.ToLower(language), "python") {
		return findPythonHidingProblems(body, rules)
	}
	return findTypeScriptHidingProblems(body, rules)
}

// findTypeScriptHidingProblems scans TypeScript lines for empty catches and normal returns from a catch.
func findTypeScriptHidingProblems(body string, rules []string) []BodyHidingProblem {
	problems := []BodyHidingProblem{}
	for index, line := range strings.Split(body, "\n") {
		lineNumber := index + 1
		if tsEmptyCatchPattern.MatchString(line) {
			problems = append(problems, BodyHidingProblem{Line: lineNumber, Kind: HidingEmptyCatch, Detail: "empty catch block hides the error"})
			continue
		}
		if tsCatchLinePattern.MatchString(line) && !SpecAllowsErrorFallback(rules) {
			if hidden := returnFromCatchBlock(strings.Split(body, "\n"), index); hidden {
				problems = append(problems, BodyHidingProblem{Line: lineNumber, Kind: HidingReturnFromError, Detail: "catch returns a normal value without a spec rule"})
			}
		}
	}
	return problems
}

// returnFromCatchBlock reports whether a catch block returns a normal value instead of throwing.
func returnFromCatchBlock(lines []string, catchIndex int) bool {
	for index := catchIndex; index < len(lines); index++ {
		line := lines[index]
		if index == catchIndex {
			if brace := strings.Index(line, "{"); brace >= 0 {
				line = line[brace+1:]
			}
		}
		if tsReturnPattern.MatchString(line) {
			if !strings.Contains(line, "throw") {
				return true
			}
		}
		if strings.Contains(line, "}") && index > catchIndex {
			return false
		}
	}
	return false
}

// findPythonHidingProblems scans Python lines for except pass, a bare except, and normal returns from except.
func findPythonHidingProblems(body string, rules []string) []BodyHidingProblem {
	problems := []BodyHidingProblem{}
	lines := strings.Split(body, "\n")
	for index, line := range lines {
		lineNumber := index + 1
		if !pyExceptLinePattern.MatchString(line) {
			continue
		}
		colon := strings.Index(line, ":")
		tail := strings.TrimSpace(line[colon+1:])
		bare := !strings.Contains(strings.TrimSpace(line[:colon]), " ")
		nextLine := nextNonBlankLine(lines, index+1)
		isPass := strings.HasPrefix(tail, "pass") || (tail == "" && strings.HasPrefix(strings.TrimSpace(nextLine), "pass"))
		if isPass {
			problems = append(problems, BodyHidingProblem{Line: lineNumber, Kind: HidingExceptPass, Detail: "except pass hides the error"})
			continue
		}
		if bare {
			problems = append(problems, BodyHidingProblem{Line: lineNumber, Kind: HidingBareExcept, Detail: "bare except hides the error"})
			continue
		}
		if !SpecAllowsErrorFallback(rules) && pythonExceptReturns(lines, index) {
			problems = append(problems, BodyHidingProblem{Line: lineNumber, Kind: HidingReturnFromError, Detail: "except returns a normal value without a spec rule"})
		}
	}
	return problems
}

// nextNonBlankLine returns the next non-blank line after start, or "".
func nextNonBlankLine(lines []string, start int) string {
	for index := start; index < len(lines); index++ {
		if strings.TrimSpace(lines[index]) != "" {
			return lines[index]
		}
	}
	return ""
}

// pythonExceptReturns reports whether the except block returns a normal value.
func pythonExceptReturns(lines []string, exceptIndex int) bool {
	for index := exceptIndex; index < len(lines); index++ {
		if index > exceptIndex && pyExceptLinePattern.MatchString(lines[index]) {
			return false
		}
		if index == exceptIndex {
			colon := strings.Index(lines[index], ":")
			if tail := strings.TrimSpace(lines[index][colon+1:]); tail != "" && strings.HasPrefix(tail, "return") {
				return true
			}
			continue
		}
		if pyReturnPattern.MatchString(lines[index]) {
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
