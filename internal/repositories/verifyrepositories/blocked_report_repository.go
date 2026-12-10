package verifyrepositories

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"path"
	"strconv"

	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/storage"
)

// How blocked reports are named (06-contracts.md §2): reports/blocked-2026-11-28T09-00.json,
// then -2 … -99 for more reports in the same minute. The folder, the UTC stamp layout and the
// per-minute limit are the ones verify reports use (report_repository.go).
const (
	blockedReportFilePrefix    = "blocked-"
	blockedReportFileExtension = ".json"
)

// BlockedReportRepository saves fix-loop blocked reports.
type BlockedReportRepository interface {
	// SaveBlockedReport writes reports/blocked-<CreatedAt UTC yyyy-mm-ddThh-mm>.json atomically and returns the
	// FORGE_DIR-relative path. A taken name gets -2 … -99; past -99 it returns an error.
	SaveBlockedReport(report *verifymodels.BlockedReport) (string, error)
}

type blockedReportRepository struct {
	forgeFileStore storage.FileStore
}

// NewBlockedReportRepository creates a BlockedReportRepository on the FORGE_DIR file store.
func NewBlockedReportRepository(forgeFileStore storage.FileStore) BlockedReportRepository {
	return &blockedReportRepository{forgeFileStore: forgeFileStore}
}

// SaveBlockedReport writes the report as JSON indented by 2 spaces, ending with a newline, under the
// first free name of its UTC minute. A name that is already taken is never overwritten.
func (repository *blockedReportRepository) SaveBlockedReport(report *verifymodels.BlockedReport) (string, error) {
	if report == nil {
		return "", fs.ErrInvalid
	}

	data, err := encodeBlockedReport(report)
	if err != nil {
		return "", err
	}

	stamp := report.CreatedAt.UTC().Format(reportTimestampLayout)
	reportPath, err := repository.findFreeBlockedReportPath(stamp)
	if err != nil {
		return "", err
	}

	if err := repository.forgeFileStore.WriteFile(reportPath, data); err != nil {
		return "", err
	}
	return reportPath, nil
}

// encodeBlockedReport turns the report into indented JSON. HTML characters such as "<" stay readable,
// because assertions like "out.text.length <= 280" are meant for a human.
func encodeBlockedReport(report *verifymodels.BlockedReport) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(report); err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

// findFreeBlockedReportPath returns the first blocked report path for the stamp that is not taken yet.
// A store error while checking is returned as it is, so a name is never guessed to be free.
func (repository *blockedReportRepository) findFreeBlockedReportPath(stamp string) (string, error) {
	for number := 1; number <= maxReportsPerMinute; number++ {
		candidatePath := path.Join(reportsDirectory, blockedReportFileName(stamp, number))
		exists, err := repository.forgeFileStore.FileExists(candidatePath)
		if err != nil {
			return "", err
		}
		if !exists {
			return candidatePath, nil
		}
	}
	return "", fs.ErrExist
}

// blockedReportFileName builds "blocked-<stamp>.json" for number 1 and "blocked-<stamp>-<number>.json" after that.
func blockedReportFileName(stamp string, number int) string {
	if number < firstNumberedReport {
		return blockedReportFilePrefix + stamp + blockedReportFileExtension
	}
	return blockedReportFilePrefix + stamp + "-" + strconv.Itoa(number) + blockedReportFileExtension
}
