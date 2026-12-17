package build

import (
	"regexp"
	"strconv"
	"strings"

	compiletarget "harness_cli/compile-target"
	"harness_cli/internal/apperrors/sharederrors"
)

// pythonVersionPattern reads what `python --version` prints, also for a release candidate such as "Python 3.13.0rc1".
var pythonVersionPattern = regexp.MustCompile(`^Python (([0-9]+)\.([0-9]+)[0-9A-Za-z.+-]*)`)

// pythonVersion is one Python version. Ranges compare only the first two numbers.
type pythonVersion struct {
	major int
	minor int
	text  string // the whole version, for example "3.12.4"
}

// pythonRange is the Pythons a framework can run on: from minimum, and below the limit when there is one.
type pythonRange struct {
	minimum  pythonVersion
	below    pythonVersion
	hasLimit bool
}

// pythonRangeOf reads the range of a framework from versions.json.
func pythonRangeOf(framework string) (pythonRange, error) {
	frameworkVersion, err := compiletarget.FrameworkVersionOf(framework)
	if err != nil {
		return pythonRange{}, err
	}
	minimum, hasMinimum := parseShortPythonVersion(frameworkVersion.PythonMin)
	if !hasMinimum {
		return pythonRange{}, sharederrors.NewErrInvalidInput("framework", framework+" does not run on Python")
	}
	below, hasLimit := parseShortPythonVersion(frameworkVersion.PythonBelow)
	return pythonRange{minimum: minimum, below: below, hasLimit: hasLimit}, nil
}

// contains reports whether a version is in the range.
func (allowedRange pythonRange) contains(version pythonVersion) bool {
	if isPythonOlder(version, allowedRange.minimum) {
		return false
	}
	return !allowedRange.hasLimit || isPythonOlder(version, allowedRange.below)
}

// describe is the range in words: "3.11 or newer, below 3.14".
func (allowedRange pythonRange) describe() string {
	description := allowedRange.minimum.text + " or newer"
	if allowedRange.hasLimit {
		description += ", below " + allowedRange.below.text
	}
	return description
}

// uvRequest is the range as uv reads it: ">=3.11,<3.14".
func (allowedRange pythonRange) uvRequest() string {
	request := ">=" + allowedRange.minimum.text
	if allowedRange.hasLimit {
		request += ",<" + allowedRange.below.text
	}
	return request
}

// isPythonOlder reports whether one version comes before another.
func isPythonOlder(version pythonVersion, other pythonVersion) bool {
	if version.major != other.major {
		return version.major < other.major
	}
	return version.minor < other.minor
}

// parseShortPythonVersion reads a version of versions.json, such as "3.11". "" is no version.
func parseShortPythonVersion(text string) (pythonVersion, bool) {
	return parsePythonVersion("Python " + text)
}

// parsePythonVersion reads the output of `python --version`, or says that it is not a Python version.
func parsePythonVersion(output string) (pythonVersion, bool) {
	match := pythonVersionPattern.FindStringSubmatch(strings.TrimSpace(output))
	if match == nil {
		return pythonVersion{}, false
	}
	major, majorError := strconv.Atoi(match[2])
	minor, minorError := strconv.Atoi(match[3])
	if majorError != nil || minorError != nil {
		return pythonVersion{}, false
	}
	return pythonVersion{major: major, minor: minor, text: match[1]}, true
}
