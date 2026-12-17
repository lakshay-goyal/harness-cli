package simulate_test

import (
	"encoding/json"
	"errors"
	"io/fs"
	"strings"
	"testing"

	simulate "harness_cli/internal/services/simulate"
	"harness_cli/internal/types"

	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/verifymodels"
)

// secretHidingFakeReader returns fixed outputs or an error.
type secretHidingFakeReader struct {
	types.SimulationOutputReader
	outputs *verifymodels.SimulationOutputs
	err     error
}

// FindOutputs returns the fixed outputs or error.
func (reader *secretHidingFakeReader) FindOutputs(string) (*verifymodels.SimulationOutputs, error) {
	return reader.outputs, reader.err
}

// secretHidingOutputs is a run whose summary, ledger and transcript hold .env values in every text.
func secretHidingOutputs() *verifymodels.SimulationOutputs {
	return &verifymodels.SimulationOutputs{
		Summary: verifymodels.SimulationSummary{
			RunID: "run-1", Error: "bad " + honestSecretText,
			Ledger: verifymodels.SimulationLedgerStats{DuplicateKeys: []string{"key:" + honestSecretText}},
			Failures: []verifymodels.SimulationFailure{{
				NodeID: honestSecretText, Message: "no answer for " + honestSecretText,
				Fault: &verifymodels.SimulationFailureFault{Connector: honestSecretText, Operation: honestSecretText, Message: honestSecretText, IdempotencyKey: honestSecretText},
			}},
		},
		Ledger: []verifymodels.LedgerEntry{{
			RunID: "run-1-f001", NodeID: honestSecretText, Connector: honestSecretText, Operation: honestSecretText, IdempotencyKey: honestSecretText,
			Payload: json.RawMessage(`{"key":"` + honestSecretText + `","pin":482913,"note":"quote\"and\\slash"}`),
		}},
		Transcript: []verifymodels.TranscriptEvent{{Type: "fire_finished", Data: json.RawMessage(`{"error":"` + honestSecretText + `"}`)}},
	}
}

// Feature 012 slice 3: the harness files keep .env values as the workflow wrote them, so the steps that copy their text
// into a model prompt or a label read them through this reader.
func TestSecretHidingReaderHidesEnvValuesInEveryText(t *testing.T) {
	secretService := &simulationFakeSecretService{environment: buildmodels.SecretEnvironment{SecretValues: []string{honestSecretText, `quote"and\slash`, "482913"}}}
	reader := simulate.NewSecretHidingReader(&secretHidingFakeReader{outputs: secretHidingOutputs()}, secretService)

	outputs, err := reader.FindOutputs("run-1")

	if err != nil {
		t.Fatalf("expected the outputs, got %v", err)
	}
	outputsJSON, err := json.Marshal([]any{outputs.Summary, outputs.Ledger, outputs.Transcript}) // also fails when a raw JSON field is broken
	if err != nil {
		t.Fatalf("expected valid JSON after hiding, got %v", err)
	}
	for _, secretPart := range []string{"sk-live", "482913", "and\\\\slash"} {
		if strings.Contains(string(outputsJSON), secretPart) {
			t.Errorf("expected %q hidden, got %s", secretPart, outputsJSON)
		}
	}
	if outputs.Ledger[0].RunID != "run-1-f001" || !strings.Contains(outputs.Summary.Failures[0].Message, "no answer for [REDACTED]") {
		t.Errorf("expected the other text unchanged, got %s", outputsJSON)
	}
}

func TestSecretHidingReaderLeavesOutputsWithoutSecretsAlone(t *testing.T) {
	payload := `{"text": "hello",  "count": 2}`
	outputs := &verifymodels.SimulationOutputs{Ledger: []verifymodels.LedgerEntry{{Payload: json.RawMessage(payload)}}}
	reader := simulate.NewSecretHidingReader(&secretHidingFakeReader{outputs: outputs}, &simulationFakeSecretService{environment: buildmodels.SecretEnvironment{SecretValues: []string{honestSecretText}}})

	found, err := reader.FindOutputs("run-1")

	if err != nil || string(found.Ledger[0].Payload) != payload {
		t.Errorf("expected the payload unchanged, got %+v (%v)", found, err)
	}
}

// A run that cannot be read keeps its error; a .env that cannot be read gives no outputs, so nothing leaks.
func TestSecretHidingReaderReturnsErrorsWithoutOutputs(t *testing.T) {
	envError := errors.New("cannot read .env")
	testCases := []struct {
		name          string
		reader        *secretHidingFakeReader
		secretService *simulationFakeSecretService
		expectedError error
	}{
		{name: "no run", reader: &secretHidingFakeReader{err: fs.ErrNotExist}, secretService: &simulationFakeSecretService{}, expectedError: fs.ErrNotExist},
		{name: "no .env", reader: &secretHidingFakeReader{outputs: secretHidingOutputs()}, secretService: &simulationFakeSecretService{err: envError}, expectedError: envError},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			outputs, err := simulate.NewSecretHidingReader(testCase.reader, testCase.secretService).FindOutputs("run-1")

			if !errors.Is(err, testCase.expectedError) || outputs != nil {
				t.Errorf("expected %v and no outputs, got %v and %v", testCase.expectedError, err, outputs)
			}
		})
	}
}

// A text that the harness cut leaves only the start of a value: the reader hides that start too, in plain and JSON text.
func TestSecretHidingReaderHidesTheStartOfAValueAtTheEndOfACutText(t *testing.T) {
	outputs := &verifymodels.SimulationOutputs{
		Summary:    verifymodels.SimulationSummary{Failures: []verifymodels.SimulationFailure{{Message: "bad key " + honestSecretText[:10]}}},
		Ledger:     []verifymodels.LedgerEntry{{Payload: json.RawMessage(`{"text":"note ` + honestSecretText[:10] + `","other":"sk-liv is fine in the middle"}`)}},
		Transcript: []verifymodels.TranscriptEvent{{Type: "fire_finished", Data: json.RawMessage(`{"error":"bad ` + honestSecretText[:8] + `"}`)}},
	}
	reader := simulate.NewSecretHidingReader(&secretHidingFakeReader{outputs: outputs}, &simulationFakeSecretService{environment: buildmodels.SecretEnvironment{SecretValues: []string{honestSecretText}}})

	found, err := reader.FindOutputs("run-1")

	if err != nil {
		t.Fatalf("expected the outputs, got %v", err)
	}
	if found.Summary.Failures[0].Message != "bad key [REDACTED]" {
		t.Errorf("expected the start hidden in the message, got %q", found.Summary.Failures[0].Message)
	}
	if string(found.Ledger[0].Payload) != `{"text":"note [REDACTED]","other":"sk-liv is fine in the middle"}` {
		t.Errorf("expected the start hidden in the payload only at the end of its text, got %s", found.Ledger[0].Payload)
	}
	if string(found.Transcript[0].Data) != `{"error":"bad [REDACTED]"}` {
		t.Errorf("expected the start hidden in the transcript, got %s", found.Transcript[0].Data)
	}
}

// Review R01: with two values, one inside the other, a cut text must not keep most of the long key.
func TestSecretHidingReaderHidesStartsBeforeWholeValues(t *testing.T) {
	outputs := &verifymodels.SimulationOutputs{
		Summary: verifymodels.SimulationSummary{Failures: []verifymodels.SimulationFailure{{Message: "bad key sk-live-51Habcdef"}}},
		Ledger:  []verifymodels.LedgerEntry{{Payload: json.RawMessage(`{"text":"sk-live-51Habcdef"}`)}},
	}
	secretService := &simulationFakeSecretService{environment: buildmodels.SecretEnvironment{SecretValues: []string{"live", "sk-live-51Habcdefghijkl"}}}

	found, err := simulate.NewSecretHidingReader(&secretHidingFakeReader{outputs: outputs}, secretService).FindOutputs("run-1")

	if err != nil || found.Summary.Failures[0].Message != "bad key [REDACTED]" || string(found.Ledger[0].Payload) != `{"text":"[REDACTED]"}` {
		t.Errorf("expected both texts hidden whole, got %+v (%v)", found, err)
	}
}

// Review R05: the start of a value is also hidden at the end of the summary's error and of a fault's message.
func TestSecretHidingReaderHidesTheStartOfAValueInTheSummaryErrorAndTheFaultMessage(t *testing.T) {
	outputs := &verifymodels.SimulationOutputs{Summary: verifymodels.SimulationSummary{
		Error:    "0 of 24 runs worked: bad key " + honestSecretText[:10],
		Failures: []verifymodels.SimulationFailure{{Fault: &verifymodels.SimulationFailureFault{Message: "timed out for " + honestSecretText[:10]}}},
	}}
	secretService := &simulationFakeSecretService{environment: buildmodels.SecretEnvironment{SecretValues: []string{honestSecretText}}}

	found, err := simulate.NewSecretHidingReader(&secretHidingFakeReader{outputs: outputs}, secretService).FindOutputs("run-1")

	if err != nil || found.Summary.Error != "0 of 24 runs worked: bad key [REDACTED]" || found.Summary.Failures[0].Fault.Message != "timed out for [REDACTED]" {
		t.Errorf("expected both starts hidden, got %+v (%v)", found.Summary, err)
	}
}

// N02: a wrapped injected error has the fault's text first and the cut message last; the key start at the cut is hidden.
func TestSecretHidingReaderHidesAKeyStartAtTheEndOfAWrappedFaultMessage(t *testing.T) {
	outputs := &verifymodels.SimulationOutputs{Summary: verifymodels.SimulationSummary{Failures: []verifymodels.SimulationFailure{{
		Message: honestFaultText + "; wrapped by: bad key " + honestSecretText[:10],
	}}}}
	secretService := &simulationFakeSecretService{environment: buildmodels.SecretEnvironment{SecretValues: []string{honestSecretText}}}

	found, err := simulate.NewSecretHidingReader(&secretHidingFakeReader{outputs: outputs}, secretService).FindOutputs("run-1")

	if err != nil || found.Summary.Failures[0].Message != honestFaultText+"; wrapped by: bad key [REDACTED]" {
		t.Errorf("expected the key start hidden, got %+v (%v)", found.Summary.Failures, err)
	}
}

// Review P01: names, codes and keys are complete texts, so only whole values go. Each line has its own case: the name
// "google-sheets" looks like the start of the value and must stay where it is.
func TestSecretHidingReaderKeepsEveryCompleteNameThatLooksLikeTheStartOfAValue(t *testing.T) {
	const name = "google-sheets"
	testCases := []struct {
		field string
		set   func(outputs *verifymodels.SimulationOutputs)
		read  func(outputs *verifymodels.SimulationOutputs) string
	}{
		{"ledger node", func(o *verifymodels.SimulationOutputs) { o.Ledger[0].NodeID = name }, func(o *verifymodels.SimulationOutputs) string { return o.Ledger[0].NodeID }},
		{"ledger connector", func(o *verifymodels.SimulationOutputs) { o.Ledger[0].Connector = name }, func(o *verifymodels.SimulationOutputs) string { return o.Ledger[0].Connector }},
		{"ledger operation", func(o *verifymodels.SimulationOutputs) { o.Ledger[0].Operation = name }, func(o *verifymodels.SimulationOutputs) string { return o.Ledger[0].Operation }},
		{"ledger key", func(o *verifymodels.SimulationOutputs) { o.Ledger[0].IdempotencyKey = name }, func(o *verifymodels.SimulationOutputs) string { return o.Ledger[0].IdempotencyKey }},
		{"duplicate key", func(o *verifymodels.SimulationOutputs) { o.Summary.Ledger.DuplicateKeys = []string{name} }, func(o *verifymodels.SimulationOutputs) string { return o.Summary.Ledger.DuplicateKeys[0] }},
		{"failure run id", func(o *verifymodels.SimulationOutputs) { o.Summary.Failures[0].FireRunID = name }, func(o *verifymodels.SimulationOutputs) string { return o.Summary.Failures[0].FireRunID }},
		{"failure reason", func(o *verifymodels.SimulationOutputs) { o.Summary.Failures[0].Reason = name }, func(o *verifymodels.SimulationOutputs) string { return o.Summary.Failures[0].Reason }},
		{"failure node", func(o *verifymodels.SimulationOutputs) { o.Summary.Failures[0].NodeID = name }, func(o *verifymodels.SimulationOutputs) string { return o.Summary.Failures[0].NodeID }},
		{"failure error code", func(o *verifymodels.SimulationOutputs) { o.Summary.Failures[0].ErrorCode = name }, func(o *verifymodels.SimulationOutputs) string { return o.Summary.Failures[0].ErrorCode }},
		{"fault node", func(o *verifymodels.SimulationOutputs) { o.Summary.Failures[0].Fault.NodeID = name }, func(o *verifymodels.SimulationOutputs) string { return o.Summary.Failures[0].Fault.NodeID }},
		{"fault connector", func(o *verifymodels.SimulationOutputs) { o.Summary.Failures[0].Fault.Connector = name }, func(o *verifymodels.SimulationOutputs) string { return o.Summary.Failures[0].Fault.Connector }},
		{"fault operation", func(o *verifymodels.SimulationOutputs) { o.Summary.Failures[0].Fault.Operation = name }, func(o *verifymodels.SimulationOutputs) string { return o.Summary.Failures[0].Fault.Operation }},
		{"fault key", func(o *verifymodels.SimulationOutputs) { o.Summary.Failures[0].Fault.IdempotencyKey = name }, func(o *verifymodels.SimulationOutputs) string { return o.Summary.Failures[0].Fault.IdempotencyKey }},
	}
	for _, testCase := range testCases {
		t.Run(testCase.field, func(t *testing.T) {
			outputs := &verifymodels.SimulationOutputs{
				Summary: verifymodels.SimulationSummary{Failures: []verifymodels.SimulationFailure{{Fault: &verifymodels.SimulationFailureFault{}}}},
				Ledger:  []verifymodels.LedgerEntry{{}},
			}
			testCase.set(outputs)
			secretService := &simulationFakeSecretService{environment: buildmodels.SecretEnvironment{SecretValues: []string{"google-sheets-key-Ab12"}}}

			found, err := simulate.NewSecretHidingReader(&secretHidingFakeReader{outputs: outputs}, secretService).FindOutputs("run-1")

			if err != nil || testCase.read(found) != name {
				t.Errorf("expected %q to stay, got %q (%v)", name, testCase.read(found), err)
			}
		})
	}
}
