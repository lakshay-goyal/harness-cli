package monitor_test

import (
	"io/fs"
	"strings"

	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
)

// reportRenderFakeRepository is a ReportRepository that returns canned reports and records every call.
type reportRenderFakeRepository struct {
	latestReport  *verifymodels.VerifyReport
	latestError   error
	reportsByPath map[string]*verifymodels.VerifyReport
	findError     error
	latestCalls   int
	findPaths     []string
}

// SaveReport is not used by the report render service.
func (repository *reportRenderFakeRepository) SaveReport(report *verifymodels.VerifyReport) (string, error) {
	return "", fs.ErrInvalid
}

// FindLatestReport counts the call and returns the canned latest report or error.
func (repository *reportRenderFakeRepository) FindLatestReport() (*verifymodels.VerifyReport, error) {
	repository.latestCalls++
	if repository.latestError != nil {
		return nil, repository.latestError
	}
	if repository.latestReport == nil {
		return nil, &fs.PathError{Op: "find latest report", Path: "reports", Err: fs.ErrNotExist}
	}
	return repository.latestReport, nil
}

// FindLatestReportPath is not used by the report render service.
func (repository *reportRenderFakeRepository) FindLatestReportPath() (string, error) {
	return "", fs.ErrInvalid
}

// FindReport records the path and returns the canned report, error, or a not-exist error.
func (repository *reportRenderFakeRepository) FindReport(relativePath string) (*verifymodels.VerifyReport, error) {
	repository.findPaths = append(repository.findPaths, relativePath)
	if repository.findError != nil {
		return nil, repository.findError
	}
	report, found := repository.reportsByPath[relativePath]
	if !found {
		return nil, &fs.PathError{Op: "open", Path: relativePath, Err: fs.ErrNotExist}
	}
	return report, nil
}

// reportRenderFakeSecretScanner finds every occurrence of one literal secret and remembers every text it scanned.
type reportRenderFakeSecretScanner struct {
	secret       string
	scannedTexts []string
}

// FindLiteralSecrets returns one match per occurrence of the secret.
func (scanner *reportRenderFakeSecretScanner) FindLiteralSecrets(text string) []sharedmodels.SecretMatch {
	scanner.scannedTexts = append(scanner.scannedTexts, text)
	matches := []sharedmodels.SecretMatch{}
	searchStart := 0
	for {
		foundAt := strings.Index(text[searchStart:], scanner.secret)
		if foundAt < 0 {
			return matches
		}
		start := searchStart + foundAt
		end := start + len(scanner.secret)
		matches = append(matches, sharedmodels.SecretMatch{Rule: sharedmodels.SecretRuleHighEntropyString, Start: start, End: end})
		searchStart = end
	}
}
