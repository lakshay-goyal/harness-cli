package verifyrepositories

import (
	"encoding/json"
	"io/fs"
	"path"
	"strconv"
	"strings"
	"time"

	"harness_cli/internal/apperrors/monitorerrors"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/storage"
)

// Where verification reports live and how their files are named (06-contracts.md §2):
// reports/verify-2026-11-28T09-00.json, then -2 … -99 for more reports in the same minute.
const (
	reportsDirectory      = "reports"
	reportFilePrefix      = "verify-"
	reportFileExtension   = ".json"
	reportTimestampLayout = "2006-01-02T15-04" // UTC, minute precision (06-contracts.md §2)
	maxReportsPerMinute   = 99
)

// firstNumberedReport is the number of the first report in a minute whose name carries a "-N".
// The first report of a minute has no number (it counts as 1).
const firstNumberedReport = 2

// ReportRepository saves verification reports and finds them again.
type ReportRepository interface {
	// SaveReport writes the report under its UTC minute stamp and returns the relative path it used.
	SaveReport(report *verifymodels.VerifyReport) (path string, err error)
	// FindLatestReport loads the newest report in reports/, or returns an fs.ErrNotExist error.
	FindLatestReport() (*verifymodels.VerifyReport, error)
	// FindLatestReportPath returns the forge-folder path of the newest report in reports/, or an fs.ErrNotExist error.
	FindLatestReportPath() (string, error)
	// FindReport loads the report at a path relative to the forge folder.
	FindReport(relativePath string) (*verifymodels.VerifyReport, error)
}

type reportRepository struct {
	fileStore storage.FileStore
}

// NewReportRepository creates a ReportRepository on the FORGE_DIR file store.
func NewReportRepository(fileStore storage.FileStore) ReportRepository {
	return &reportRepository{fileStore: fileStore}
}

// SaveReport writes the report as pretty JSON to reports/verify-<UTC stamp>.json. A name that is
// already taken is never overwritten: the next free "-2" … "-99" name is used instead.
func (repository *reportRepository) SaveReport(report *verifymodels.VerifyReport) (string, error) {
	if report == nil {
		return "", fs.ErrInvalid
	}

	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return "", err
	}

	stamp := report.CreatedAt.UTC().Format(reportTimestampLayout)
	reportPath, err := repository.findFreeReportPath(stamp)
	if err != nil {
		return "", err
	}

	if err := repository.fileStore.WriteFile(reportPath, data); err != nil {
		return "", err
	}
	return reportPath, nil
}

// FindLatestReport lists reports/, picks the report name with the latest stamp (and, for equal
// stamps, the highest number) and loads it. A newest report that cannot be read is an error;
// an older report is never shown instead, because it would describe a state the project left.
func (repository *reportRepository) FindLatestReport() (*verifymodels.VerifyReport, error) {
	latestPath, err := repository.FindLatestReportPath()
	if err != nil {
		return nil, err
	}
	return repository.FindReport(latestPath)
}

// FindLatestReportPath returns "reports/<newest report name>". No recognised report gives an fs.ErrNotExist
// error; a failing list gives the store error unchanged.
func (repository *reportRepository) FindLatestReportPath() (string, error) {
	listedFiles, err := repository.fileStore.ListFiles(reportsDirectory)
	if err != nil {
		return "", err
	}

	latestName, found := pickLatestReportName(listedFiles)
	if !found {
		return "", &fs.PathError{Op: "find latest report", Path: reportsDirectory, Err: fs.ErrNotExist}
	}
	return path.Join(reportsDirectory, latestName), nil
}

// FindReport reads and decodes one report. Store and decode errors come back unchanged.
func (repository *reportRepository) FindReport(relativePath string) (*verifymodels.VerifyReport, error) {
	data, err := repository.fileStore.ReadFile(relativePath)
	if err != nil {
		return nil, err
	}
	return decodeReport(relativePath, data)
}

// findFreeReportPath returns the first report path for the stamp that is not taken yet.
// A store error while checking is returned as it is, so a name is never guessed to be free.
func (repository *reportRepository) findFreeReportPath(stamp string) (string, error) {
	for number := 1; number <= maxReportsPerMinute; number++ {
		candidatePath := path.Join(reportsDirectory, reportFileName(stamp, number))
		exists, err := repository.fileStore.FileExists(candidatePath)
		if err != nil {
			return "", err
		}
		if !exists {
			return candidatePath, nil
		}
	}
	return "", fs.ErrExist
}

// reportFileName builds "verify-<stamp>.json" for number 1 and "verify-<stamp>-<number>.json" after that.
func reportFileName(stamp string, number int) string {
	if number < firstNumberedReport {
		return reportFilePrefix + stamp + reportFileExtension
	}
	return reportFilePrefix + stamp + "-" + strconv.Itoa(number) + reportFileExtension
}

// pickLatestReportName returns the base name of the newest report among the listed files.
// It matches on the base name, so both "verify-x.json" and "reports/verify-x.json" work.
func pickLatestReportName(listedFiles []string) (string, bool) {
	latestName := ""
	latestStamp := time.Time{}
	latestNumber := 0
	found := false

	for _, listedFile := range listedFiles {
		baseName := path.Base(listedFile)
		stamp, number, isReport := parseReportFileName(baseName)
		if !isReport {
			continue
		}
		if !found || isNewerReport(stamp, number, latestStamp, latestNumber) {
			latestName = baseName
			latestStamp = stamp
			latestNumber = number
			found = true
		}
	}
	return latestName, found
}

// parseReportFileName reads the stamp and number out of a report file name. It only accepts
// names that reportFileName could have written, so odd names never count as reports.
func parseReportFileName(baseName string) (time.Time, int, bool) {
	if !strings.HasPrefix(baseName, reportFilePrefix) || !strings.HasSuffix(baseName, reportFileExtension) {
		return time.Time{}, 0, false
	}
	nameMiddle := strings.TrimSuffix(strings.TrimPrefix(baseName, reportFilePrefix), reportFileExtension)
	if len(nameMiddle) < len(reportTimestampLayout) {
		return time.Time{}, 0, false
	}

	stampText := nameMiddle[:len(reportTimestampLayout)]
	stamp, err := time.Parse(reportTimestampLayout, stampText)
	if err != nil || stamp.Format(reportTimestampLayout) != stampText {
		return time.Time{}, 0, false
	}

	number, isValidNumber := parseReportNumber(nameMiddle[len(reportTimestampLayout):])
	if !isValidNumber {
		return time.Time{}, 0, false
	}
	return stamp, number, true
}

// parseReportNumber reads the "-N" part after the stamp: empty means 1, otherwise "-2" … "-99"
// written without a sign or leading zeros.
func parseReportNumber(numberSuffix string) (int, bool) {
	if numberSuffix == "" {
		return 1, true
	}
	if !strings.HasPrefix(numberSuffix, "-") {
		return 0, false
	}

	numberText := strings.TrimPrefix(numberSuffix, "-")
	number, err := strconv.Atoi(numberText)
	if err != nil || strconv.Itoa(number) != numberText {
		return 0, false
	}
	if number < firstNumberedReport || number > maxReportsPerMinute {
		return 0, false
	}
	return number, true
}

// isNewerReport reports whether (stamp, number) comes after (latestStamp, latestNumber).
func isNewerReport(stamp time.Time, number int, latestStamp time.Time, latestNumber int) bool {
	if stamp.After(latestStamp) {
		return true
	}
	return stamp.Equal(latestStamp) && number > latestNumber
}

// decodeReport turns bytes into a report and refuses a schema_version this code cannot read.
// Unknown extra fields are allowed, so reports from the PRD text or a later forge still decode.
func decodeReport(relativePath string, data []byte) (*verifymodels.VerifyReport, error) {
	var report verifymodels.VerifyReport
	if err := json.Unmarshal(data, &report); err != nil {
		return nil, err
	}

	if report.SchemaVersion < 1 || report.SchemaVersion > verifymodels.CurrentVerifyReportSchemaVersion {
		return nil, monitorerrors.NewErrUnsupportedReportVersion(relativePath, report.SchemaVersion, verifymodels.CurrentVerifyReportSchemaVersion)
	}
	return &report, nil
}
