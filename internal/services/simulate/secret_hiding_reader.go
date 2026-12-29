package simulate

import (
	"encoding/json"

	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/services/build"
	"harness_cli/internal/types"
)

// secretHidingReader reads simulation files and hides the .env values in them. Its other methods are the wrapped
// reader's: result.json was saved with the values hidden already.
type secretHidingReader struct {
	types.SimulationOutputReader
	secretEnvFileService types.SecretEnvFileService
}

// NewSecretHidingReader returns a reader for the steps that copy simulation text into a model prompt or a label. Failure
// messages arrive with the workflow's secrets hidden already; the ledger and the other texts of the harness files keep
// what the workflow wrote, because Forge judges that.
func NewSecretHidingReader(reader types.SimulationOutputReader, secretEnvFileService types.SecretEnvFileService) types.SimulationOutputReader {
	return &secretHidingReader{SimulationOutputReader: reader, secretEnvFileService: secretEnvFileService}
}

// FindOutputs reads the three harness files of a run and hides the .env values in every text. When .env cannot be read
// it returns that error and no outputs, so nothing leaks.
func (reader *secretHidingReader) FindOutputs(runID string) (*verifymodels.SimulationOutputs, error) {
	outputs, err := reader.SimulationOutputReader.FindOutputs(runID)
	if err != nil {
		return nil, err
	}
	secretEnvironment, err := reader.secretEnvFileService.SecretEnvironment()
	if err != nil {
		return nil, err
	}
	secretTexts := build.SecretTextsInJSON(secretEnvironment.SecretValues)
	hideSecretsInSummary(&outputs.Summary, secretTexts)
	for index := range outputs.Ledger {
		hideSecretsInLedgerEntry(&outputs.Ledger[index], secretTexts)
	}
	for index := range outputs.Transcript {
		outputs.Transcript[index].Data = hideSecretsInRawJSON(outputs.Transcript[index].Data, secretTexts)
	}
	return outputs, nil
}

// hideSecretsInLedgerEntry hides .env values in every text of one recorded write. Its names and key are complete, so
// only whole values go; the payload can have been cut, so starts go too.
func hideSecretsInLedgerEntry(entry *verifymodels.LedgerEntry, secretTexts []string) {
	entry.NodeID = build.RedactSecretValues(entry.NodeID, secretTexts)
	entry.Connector = build.RedactSecretValues(entry.Connector, secretTexts)
	entry.Operation = build.RedactSecretValues(entry.Operation, secretTexts)
	entry.IdempotencyKey = build.RedactSecretValues(entry.IdempotencyKey, secretTexts)
	entry.Payload = hideSecretsInRawJSON(entry.Payload, secretTexts)
}

// hideSecretsInRawJSON hides .env values in JSON text. A value that stood there as a number leaves text that is no JSON
// any more; that text is then kept as one JSON string.
func hideSecretsInRawJSON(rawJSON json.RawMessage, secretTexts []string) json.RawMessage {
	hiddenText := build.HideSecrets(string(rawJSON), secretTexts)
	if hiddenText == string(rawJSON) || json.Valid([]byte(hiddenText)) {
		return json.RawMessage(hiddenText)
	}
	quotedText, err := json.Marshal(hiddenText)
	if err != nil {
		return nil // a string always encodes; without JSON there is nothing to show
	}
	return quotedText
}
