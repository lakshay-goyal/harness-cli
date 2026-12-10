package monitorrepositories

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"

	"harness_cli/internal/apperrors/monitorerrors"
	"harness_cli/internal/models/monitormodels"
	"harness_cli/internal/storage"
)

// The files of the monitors inside the forge folder (06-contracts.md §2, S55 D02).
const (
	alertsFileName          = "alerts.jsonl"
	regressionsDirectory    = "regressions"
	regressionFileExtension = ".json"
)

// The reasons ErrAlertLogCorrupt gives for a line that is not a valid alert.
const (
	alertLineBlankReason          = "the line is blank"
	alertLineVersionUnknownReason = "schema_version is missing or not 1"
)

// AlertRepository appends and lists monitor alerts in alerts.jsonl.
type AlertRepository interface {
	// AppendAlert writes the alert as one compact JSON line (HTML escaping off) with one AppendFile call.
	AppendAlert(alert monitormodels.Alert) error
	// ListAlerts returns the alerts in file order. A missing file is an empty, non-nil list; a bad line is
	// ErrAlertLogCorrupt naming its 1-based line number.
	ListAlerts() ([]monitormodels.Alert, error)
}

type alertRepository struct {
	fileStore storage.FileStore
}

// NewAlertRepository creates an AlertRepository on top of any FileStore.
func NewAlertRepository(fileStore storage.FileStore) AlertRepository {
	return &alertRepository{fileStore: fileStore}
}

// AppendAlert encodes the alert and appends it. The encoder ends the line with "\n", and JSON escapes newlines
// inside text, so one alert is always exactly one line.
func (repository *alertRepository) AppendAlert(alert monitormodels.Alert) error {
	var line bytes.Buffer
	encoder := json.NewEncoder(&line)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(alert); err != nil {
		return err
	}
	return repository.fileStore.AppendFile(alertsFileName, line.Bytes())
}

// ListAlerts reads the whole log. Only the newline that ends the file is allowed to be followed by nothing;
// a blank line anywhere else is corrupt, because the repository never writes one.
func (repository *alertRepository) ListAlerts() ([]monitormodels.Alert, error) {
	data, err := repository.fileStore.ReadFile(alertsFileName)
	if errors.Is(err, fs.ErrNotExist) {
		return []monitormodels.Alert{}, nil
	}
	if err != nil {
		return nil, err
	}

	alerts := []monitormodels.Alert{}
	if len(data) == 0 {
		return alerts, nil
	}
	lines := bytes.Split(bytes.TrimSuffix(data, []byte("\n")), []byte("\n"))
	for index, line := range lines {
		alert, err := decodeAlertLine(index+1, line)
		if err != nil {
			return nil, err
		}
		alerts = append(alerts, alert)
	}
	return alerts, nil
}

// decodeAlertLine turns one line into an alert and checks it is a version 1 alert.
func decodeAlertLine(lineNumber int, line []byte) (monitormodels.Alert, error) {
	if len(bytes.TrimSpace(line)) == 0 {
		return monitormodels.Alert{}, monitorerrors.NewErrAlertLogCorrupt(lineNumber, alertLineBlankReason)
	}
	var alert monitormodels.Alert
	if err := json.Unmarshal(line, &alert); err != nil {
		return monitormodels.Alert{}, monitorerrors.NewErrAlertLogCorrupt(lineNumber, err.Error())
	}
	if alert.SchemaVersion != monitormodels.CurrentAlertSchemaVersion {
		return monitormodels.Alert{}, monitorerrors.NewErrAlertLogCorrupt(lineNumber, alertLineVersionUnknownReason)
	}
	return alert, nil
}
