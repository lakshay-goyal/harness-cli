package designcommands_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	designcommands "harness_cli/internal/cli/designcommands"

	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/cli/clitest"
	"harness_cli/internal/dtos/designdtos"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/services/shared"
)

// dataHandlingCommandHash is the spec hash of the §4.7 example.
const dataHandlingCommandHash = "3f1c0d4e9a1b5c6d7e8f90a1b2c3d4e5f60718293a4b5c6d7e8f9012a3b4c5d6"

// dataHandlingCommandSectionB is the §4.7 section of variant b.
const dataHandlingCommandSectionB = "  b balanced: 2 nodes send data out\n" +
	"    draft (llm, model provider) -> api.anthropic.com · fields: research.out.claims\n" +
	"    post (action, target via x-api) -> api.x.com · fields: draft.out.text\n"

// dataHandlingCommandFakeService records the three disclosed calls and returns scripted results.
// The S38 methods come from the embedded S38 command fake.
type dataHandlingCommandFakeService struct {
	designCommandFakeService
	disclosed            designmodels.DisclosedDesignOutcome
	disclosedError       error
	disclosedCounts      []int
	disclosedPrompters   []shared.Prompter
	disclosedPickRecord  designmodels.DataHandlingRecord
	disclosedPickError   error
	disclosedPickLetters []string
	recorded             designmodels.DataHandlingRecord
	recordedError        error
	recordedCalls        int
}

// RunDesignDisclosed records the count and prompter and returns the script.
func (service *dataHandlingCommandFakeService) RunDesignDisclosed(ctx context.Context, count int, prompter shared.Prompter) (designmodels.DisclosedDesignOutcome, error) {
	service.disclosedCounts = append(service.disclosedCounts, count)
	service.disclosedPrompters = append(service.disclosedPrompters, prompter)
	return service.disclosed, service.disclosedError
}

// PickVariantDisclosed records the letter and returns the script.
func (service *dataHandlingCommandFakeService) PickVariantDisclosed(letter string) (designmodels.DataHandlingRecord, error) {
	service.disclosedPickLetters = append(service.disclosedPickLetters, letter)
	return service.disclosedPickRecord, service.disclosedPickError
}

// FindRecordedDataHandling counts the call and returns the script.
func (service *dataHandlingCommandFakeService) FindRecordedDataHandling() (designmodels.DataHandlingRecord, error) {
	service.recordedCalls++
	return service.recorded, service.recordedError
}

// totalCalls counts every service call of any kind.
func (service *dataHandlingCommandFakeService) totalCalls() int {
	return service.callCount() + len(service.disclosedCounts) + len(service.disclosedPickLetters) + service.recordedCalls
}

// dataHandlingCommandSummaryB is the example summary of variant b.
func dataHandlingCommandSummaryB() designmodels.DataHandlingSummary {
	return designmodels.DataHandlingSummary{
		Flows: []designmodels.DataFlow{
			{NodeID: "draft", NodeKind: "llm", Category: designmodels.DataDestinationModelProvider, Reason: "it is an llm node", Model: "claude-sonnet-4-5",
				Fields: []string{"research.out.claims"}, Hosts: []string{"api.anthropic.com"}, Declared: true},
			{NodeID: "post", NodeKind: "action", Category: designmodels.DataDestinationTarget, Reason: "it makes an external write", Uses: "x-api",
				Fields: []string{"draft.out.text"}, Hosts: []string{"api.x.com"}, Declared: true},
		},
		UndeclaredNodeIDs: []string{},
		Hosts:             []string{"api.anthropic.com", "api.x.com"},
	}
}

// dataHandlingCommandDisclosedOutcome is the §4.7 example: a stays local, b sends to two hosts, c has an undeclared node.
func dataHandlingCommandDisclosedOutcome(outcome designmodels.DesignOutcome) designmodels.DisclosedDesignOutcome {
	return designmodels.DisclosedDesignOutcome{
		DesignOutcome: outcome,
		DataHandling: []designmodels.VariantDataHandling{
			{Letter: "a", Style: "conservative", Summary: designmodels.DataHandlingSummary{StaysLocal: true, Flows: []designmodels.DataFlow{}, UndeclaredNodeIDs: []string{}, Hosts: []string{}}},
			{Letter: "b", Style: "balanced", Summary: dataHandlingCommandSummaryB()},
			{Letter: "c", Style: "autonomous", Summary: designmodels.DataHandlingSummary{
				Flows:             []designmodels.DataFlow{{NodeID: "notify", NodeKind: "action", Category: designmodels.DataDestinationConnector, Reason: "it calls a connector", Uses: "mailer", Fields: []string{}, Hosts: []string{}}},
				UndeclaredNodeIDs: []string{"notify"}, Hosts: []string{},
			}},
		},
	}
}

// dataHandlingCommandRecordB is the §4.7 recorded variant b.
func dataHandlingCommandRecordB() designmodels.DataHandlingRecord {
	return designmodels.DataHandlingRecord{
		SchemaVersion: designmodels.CurrentDataHandlingSchemaVersion, Variant: "b", Style: "balanced", SpecHash: dataHandlingCommandHash,
		RecordedAt: time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC), Summary: dataHandlingCommandSummaryB(),
	}
}

// dataHandlingCommandExpectedBlock is the whole §4.7 data handling block of forge design.
const dataHandlingCommandExpectedBlock = "data handling\n" +
	"  a conservative: no data leaves this machine\n" +
	dataHandlingCommandSectionB +
	"  c autonomous: 1 node sends data out · UNDECLARED: notify\n" +
	"    notify (action, connector mailer) -> UNDECLARED · fields: none bound\n"

// T32 (R21): the S38 text comes first, then the exact data handling block; one RunDesignDisclosed call.
func TestDisclosedDesignCommandPrintsTheDataHandlingBlockAfterTheS38Text(t *testing.T) {
	service := &dataHandlingCommandFakeService{disclosed: dataHandlingCommandDisclosedOutcome(designCommandPickedOutcome())}

	result := clitest.RunCommand(t, designcommands.NewDisclosedDesignCommand(service), "")

	if result.ExitCode != sharederrors.ExitCodeSuccess {
		t.Fatalf("expected success, got exit %d and stderr %q", result.ExitCode, result.Stderr)
	}
	expected := designCommandExpectedTable + "recommended: b\npicked: b → .forge/spec.yaml\n" + dataHandlingCommandExpectedBlock
	if result.Stdout != expected {
		t.Errorf("unexpected output:\n%s\nwant:\n%s", result.Stdout, expected)
	}
	if len(service.disclosedCounts) != 1 || service.disclosedCounts[0] != 3 || service.totalCalls() != 1 {
		t.Errorf("expected exactly one RunDesignDisclosed call with count 3, got %v and %d calls", service.disclosedCounts, service.totalCalls())
	}
}

// T33 (R21, E42): --json adds data_handling; a partial result is printed before an error and the error is unchanged.
func TestDisclosedDesignCommandJsonAddsDataHandlingAndPrintsPartialResultOnError(t *testing.T) {
	t.Run("json with no pick", func(t *testing.T) {
		service := &dataHandlingCommandFakeService{disclosed: dataHandlingCommandDisclosedOutcome(designCommandTestOutcome())}

		result := clitest.RunCommand(t, designcommands.NewDisclosedDesignCommand(service), "", "--json", "--no-pick")

		decoder := json.NewDecoder(strings.NewReader(result.Stdout))
		decoder.DisallowUnknownFields()
		var decoded designdtos.DisclosedDesignResultDTO
		if err := decoder.Decode(&decoded); err != nil {
			t.Fatalf("expected a DisclosedDesignResultDTO, got %q: %v", result.Stdout, err)
		}
		if result.ExitCode != sharederrors.ExitCodeSuccess || len(decoded.DataHandling) != 3 || decoded.RecordedPath != "" || len(decoded.Variants) != 3 {
			t.Errorf("unexpected result exit=%d %+v", result.ExitCode, decoded)
		}
		if len(service.disclosedPrompters) != 1 || service.disclosedPrompters[0] != nil {
			t.Errorf("expected a nil prompter for --no-pick, got %v", service.disclosedPrompters)
		}
	})
	t.Run("no variants prints nothing but the error", func(t *testing.T) {
		proposeError := sharederrors.NewErrInvalidInput("count", "must be 2 or 3")
		service := &dataHandlingCommandFakeService{disclosedError: proposeError}

		textResult := clitest.RunCommand(t, designcommands.NewDisclosedDesignCommand(service), "", "--no-pick")
		jsonResult := clitest.RunCommand(t, designcommands.NewDisclosedDesignCommand(service), "", "--json", "--no-pick")

		for _, result := range []clitest.CommandResult{textResult, jsonResult} {
			if result.Stdout != "" || result.ExitCode != sharederrors.ExitCodeInvalidInput || !strings.Contains(result.Stderr, "must be 2 or 3") {
				t.Errorf("expected empty stdout and the unchanged error, got %d %q %q", result.ExitCode, result.Stdout, result.Stderr)
			}
		}
	})
	t.Run("error after a partial result", func(t *testing.T) {
		undeclaredError := designerrors.NewErrDataHandlingUndeclared("c", []string{"notify"})
		service := &dataHandlingCommandFakeService{disclosed: dataHandlingCommandDisclosedOutcome(designCommandTestOutcome()), disclosedError: undeclaredError}

		textResult := clitest.RunCommand(t, designcommands.NewDisclosedDesignCommand(service), "", "--no-pick")
		jsonResult := clitest.RunCommand(t, designcommands.NewDisclosedDesignCommand(service), "", "--json", "--no-pick")

		for _, result := range []clitest.CommandResult{textResult, jsonResult} {
			if result.ExitCode != sharederrors.ExitCodeCheckFailed || !strings.HasPrefix(result.Stderr, "Error: variant \"c\" cannot be picked") {
				t.Errorf("expected exit 6 and the unchanged error, got %d %q", result.ExitCode, result.Stderr)
			}
		}
		if !strings.HasSuffix(textResult.Stdout, dataHandlingCommandExpectedBlock) || !strings.Contains(jsonResult.Stdout, `"data_handling"`) {
			t.Errorf("expected the partial result before the error, got %q and %q", textResult.Stdout, jsonResult.Stdout)
		}
	})
}

// T34 (R22, E44): the pick prints the S38 line, the record line and the section; undeclared gives exit 6.
func TestDisclosedDesignPickPrintsTheRecordLineAndTheSection(t *testing.T) {
	t.Run("picked", func(t *testing.T) {
		service := &dataHandlingCommandFakeService{disclosedPickRecord: dataHandlingCommandRecordB()}

		result := clitest.RunCommand(t, designcommands.NewDisclosedDesignCommand(service), "", "pick", "b")

		expected := "picked variant b → .forge/spec.yaml (gate variant_picked approved)\n" +
			"data handling recorded → .forge/data_handling.json\n" +
			"data handling\n" + dataHandlingCommandSectionB
		if result.ExitCode != sharederrors.ExitCodeSuccess || result.Stdout != expected {
			t.Errorf("unexpected output exit=%d:\n%s\nwant:\n%s", result.ExitCode, result.Stdout, expected)
		}
		if len(service.disclosedPickLetters) != 1 || service.disclosedPickLetters[0] != "b" || service.totalCalls() != 1 {
			t.Errorf("expected one PickVariantDisclosed call with b, got %v", service.disclosedPickLetters)
		}
	})
	t.Run("json", func(t *testing.T) {
		service := &dataHandlingCommandFakeService{disclosedPickRecord: dataHandlingCommandRecordB()}

		result := clitest.RunCommand(t, designcommands.NewDisclosedDesignCommand(service), "", "pick", "b", "--json")

		decoder := json.NewDecoder(strings.NewReader(result.Stdout))
		decoder.DisallowUnknownFields()
		var decoded designdtos.DisclosedPickResultDTO
		if err := decoder.Decode(&decoded); err != nil {
			t.Fatalf("expected a DisclosedPickResultDTO, got %q: %v", result.Stdout, err)
		}
		if decoded.Picked != "b" || decoded.RecordedPath != ".forge/data_handling.json" || decoded.DataHandling.Variant != "b" {
			t.Errorf("unexpected result %+v", decoded)
		}
	})
	t.Run("undeclared", func(t *testing.T) {
		service := &dataHandlingCommandFakeService{disclosedPickError: designerrors.NewErrDataHandlingUndeclared("c", []string{"notify"})}

		result := clitest.RunCommand(t, designcommands.NewDisclosedDesignCommand(service), "", "pick", "c")

		if result.ExitCode != sharederrors.ExitCodeCheckFailed || result.Stdout != "" || !strings.HasPrefix(result.Stderr, "Error: ") {
			t.Errorf("expected exit 6, no stdout and one error line, got %d %q %q", result.ExitCode, result.Stdout, result.Stderr)
		}
	})
}

// T35 (R23): data-handling prints the recorded section, or JSON; not recorded is exit 3 and stale is exit 4.
func TestDesignDataHandlingCommandPrintsTheRecordedSection(t *testing.T) {
	t.Run("text", func(t *testing.T) {
		service := &dataHandlingCommandFakeService{recorded: dataHandlingCommandRecordB()}

		result := clitest.RunCommand(t, designcommands.NewDisclosedDesignCommand(service), "", "data-handling")

		expected := "data handling · variant b (balanced) · spec 3f1c0d4e9a1b · recorded 2026-12-09T09:00:00Z\n" + dataHandlingCommandSectionB
		if result.ExitCode != sharederrors.ExitCodeSuccess || result.Stdout != expected {
			t.Errorf("unexpected output exit=%d:\n%s\nwant:\n%s", result.ExitCode, result.Stdout, expected)
		}
		if service.recordedCalls != 1 || service.totalCalls() != 1 {
			t.Errorf("expected exactly one FindRecordedDataHandling call, got %d", service.totalCalls())
		}
	})
	t.Run("json", func(t *testing.T) {
		service := &dataHandlingCommandFakeService{recorded: dataHandlingCommandRecordB()}

		result := clitest.RunCommand(t, designcommands.NewDisclosedDesignCommand(service), "", "data-handling", "--json")

		decoder := json.NewDecoder(strings.NewReader(result.Stdout))
		decoder.DisallowUnknownFields()
		var decoded designdtos.DataHandlingDTO
		if err := decoder.Decode(&decoded); err != nil {
			t.Fatalf("expected a DataHandlingDTO, got %q: %v", result.Stdout, err)
		}
		if decoded.SpecHash != dataHandlingCommandHash || decoded.RecordedAt != "2026-12-09T09:00:00Z" || len(decoded.Flows) != 2 {
			t.Errorf("unexpected DTO %+v", decoded)
		}
	})
	errorCases := []struct {
		name     string
		err      error
		exitCode int
	}{
		{"not recorded", designerrors.NewErrDataHandlingNotRecorded(), sharederrors.ExitCodeNotFound},
		{"stale", designerrors.NewErrDataHandlingStale("aaa", "bbb"), sharederrors.ExitCodeConflict},
	}
	for _, errorCase := range errorCases {
		t.Run(errorCase.name, func(t *testing.T) {
			service := &dataHandlingCommandFakeService{recordedError: errorCase.err}

			result := clitest.RunCommand(t, designcommands.NewDisclosedDesignCommand(service), "", "data-handling")

			if result.ExitCode != errorCase.exitCode || result.Stdout != "" {
				t.Errorf("expected exit %d and no stdout, got %d %q", errorCase.exitCode, result.ExitCode, result.Stdout)
			}
		})
	}
}

// T36 (R24): the S38 constructors keep printing exactly what they printed, with no data handling block.
func TestS38DesignConstructorsStillBehaveAsBefore(t *testing.T) {
	designService := &designCommandFakeService{outcome: designCommandPickedOutcome()}

	designResult := clitest.RunCommand(t, designcommands.NewDesignCommand(designService), "")
	pickResult := clitest.RunCommand(t, designcommands.NewDesignPickCommand(designService), "", "b")
	dataHandlingResult := clitest.RunCommand(t, designcommands.NewDesignCommand(designService), "", "data-handling")

	if designResult.Stdout != designCommandExpectedTable+"recommended: b\npicked: b → .forge/spec.yaml\n" {
		t.Errorf("unexpected S38 design output %q", designResult.Stdout)
	}
	if pickResult.Stdout != "picked variant b → .forge/spec.yaml (gate variant_picked approved)\n" {
		t.Errorf("unexpected S38 pick output %q", pickResult.Stdout)
	}
	if strings.Contains(designResult.Stdout+pickResult.Stdout, "data handling") {
		t.Errorf("expected no data handling text from the S38 commands")
	}
	if dataHandlingResult.ExitCode == sharederrors.ExitCodeSuccess {
		t.Errorf("expected the S38 design command to have no data-handling sub-command")
	}
}

// T60 (E43): wrong argument counts give exit 2, an unknown flag fails, and no service is called.
func TestDisclosedDesignCommandsRejectBadArgumentsBeforeTheService(t *testing.T) {
	testCases := []struct {
		name      string
		arguments []string
		exitCode  int
	}{
		{"design with an argument", []string{"extra"}, sharederrors.ExitCodeInvalidInput},
		{"pick without a letter", []string{"pick"}, sharederrors.ExitCodeInvalidInput},
		{"pick with two letters", []string{"pick", "a", "b"}, sharederrors.ExitCodeInvalidInput},
		{"data-handling with an argument", []string{"data-handling", "x"}, sharederrors.ExitCodeInvalidInput},
		{"unknown flag", []string{"--no-such-flag"}, -1},
		{"unknown flag on data-handling", []string{"data-handling", "--no-such-flag"}, -1},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			service := &dataHandlingCommandFakeService{}

			result := clitest.RunCommand(t, designcommands.NewDisclosedDesignCommand(service), "", testCase.arguments...)

			if result.ExitCode == sharederrors.ExitCodeSuccess || result.Stdout != "" {
				t.Errorf("expected a failure with no stdout, got exit %d and %q", result.ExitCode, result.Stdout)
			}
			if testCase.exitCode >= 0 && result.ExitCode != testCase.exitCode {
				t.Errorf("expected exit %d, got %d", testCase.exitCode, result.ExitCode)
			}
			if service.totalCalls() != 0 {
				t.Errorf("expected no service call, got %d", service.totalCalls())
			}
		})
	}
}
