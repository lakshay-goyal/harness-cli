package adoptcommands_test

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	adoptcommands "harness_cli/internal/cli/adoptcommands"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/adopterrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/apperrors/verifyerrors"
	"harness_cli/internal/cli/clitest"
	"harness_cli/internal/models/adoptmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/services/adopt"
)

// adoptCommandExpectedText is the exact §4.6 text for adoptCommandTestOutcome.
const adoptCommandExpectedText = `Adopted n8n workflow "Lead reply" as lead-reply: 4 nodes, 3 edges.
assumed (3): spec.nodes.send_reply.effects = external_write; intent.autonomy = L0; intent.success_criteria = SC1
not imported (1): node "Format" (n8n-nodes-base.code): the code body is not imported
wrote: prompts/draft_reply.md, intent.yaml, spec.yaml
L0: fail — report: reports/verify-2026-11-28T09-00.json
next: review the assumed values in intent.yaml, then continue with forge build and forge verify
`

// adoptCommandFakeService records every request and returns the scripted outcome and error.
type adoptCommandFakeService struct {
	outcome  adoptmodels.AdoptOutcome
	err      error
	requests []types.AdoptRequest
}

// Adopt records the request and returns the script.
func (service *adoptCommandFakeService) Adopt(ctx context.Context, request types.AdoptRequest) (adoptmodels.AdoptOutcome, error) {
	service.requests = append(service.requests, request)
	return service.outcome, service.err
}

// adoptCommandTestOutcome is the §4.6 example outcome.
func adoptCommandTestOutcome() adoptmodels.AdoptOutcome {
	return adoptmodels.AdoptOutcome{
		SourcePath: "flows/lead_reply.n8n.json",
		Kind:       adopt.AdoptKindN8n,
		SourceName: "Lead reply",
		SpecID:     "lead-reply",
		NodeCount:  4,
		EdgeCount:  3,
		Assumptions: []intakemodels.Assumption{
			{Slot: "spec.nodes.send_reply.effects", Value: "external_write", Assumed: true},
			{Slot: "intent.autonomy", Value: "L0", Assumed: true},
			{Slot: "intent.success_criteria", Value: "SC1", Assumed: true},
		},
		NotImported:   []adoptmodels.AdoptFinding{{Part: `node "Format" (n8n-nodes-base.code)`, Reason: "the code body is not imported"}},
		WrittenFiles:  []string{"prompts/draft_reply.md", "intent.yaml", "spec.yaml"},
		VerifyVerdict: verifymodels.VerdictFail,
		ReportPath:    "reports/verify-2026-11-28T09-00.json",
	}
}

// T22 (R02): zero or two arguments give exit 2 with the field name, and the service is not called.
func TestAdoptCommandRejectsBadArguments(t *testing.T) {
	tests := []struct {
		name      string
		arguments []string
	}{
		{"no arguments", []string{}},
		{"two arguments", []string{"a.json", "b.json"}},
		{"unknown flag", []string{"a.json", "--bogus"}},
		{"bad json flag", []string{"a.json", "--json=maybe"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fakeService := &adoptCommandFakeService{}

			result := clitest.RunCommand(t, adoptcommands.NewAdoptCommand(fakeService), "", test.arguments...)

			if result.ExitCode != sharederrors.ExitCodeInvalidInput {
				t.Errorf("expected exit 2, got %d with stderr %q", result.ExitCode, result.Stderr)
			}
			if !strings.Contains(result.Stderr, "arguments") && !strings.Contains(result.Stderr, "flags") {
				t.Errorf("expected the error to name the field arguments or flags, got %q", result.Stderr)
			}
			if len(fakeService.requests) != 0 || result.Stdout != "" {
				t.Errorf("expected no service call and no output, got %d calls and %q", len(fakeService.requests), result.Stdout)
			}
		})
	}
}

// T22 (R02): the flags and the argument reach the service as one request.
func TestAdoptCommandPassesFlagsToTheService(t *testing.T) {
	fakeService := &adoptCommandFakeService{outcome: adoptCommandTestOutcome()}

	result := clitest.RunCommand(t, adoptcommands.NewAdoptCommand(fakeService), "", "scripts/a.sh", "--kind", "script", "--name", "my-bot")

	if result.ExitCode != sharederrors.ExitCodeSuccess {
		t.Fatalf("expected success, got exit %d and stderr %q", result.ExitCode, result.Stderr)
	}
	want := types.AdoptRequest{SourcePath: "scripts/a.sh", Kind: "script", Name: "my-bot"}
	if len(fakeService.requests) != 1 || fakeService.requests[0] != want {
		t.Errorf("expected request %+v, got %+v", want, fakeService.requests)
	}
}

// T22 (R05): without --kind the request asks for auto detection (blank or auto).
func TestAdoptCommandDefaultsToAutoKind(t *testing.T) {
	fakeService := &adoptCommandFakeService{outcome: adoptCommandTestOutcome()}

	clitest.RunCommand(t, adoptcommands.NewAdoptCommand(fakeService), "", "flow.json")

	if len(fakeService.requests) != 1 || (fakeService.requests[0].Kind != "" && fakeService.requests[0].Kind != adopt.AdoptKindAuto) {
		t.Errorf("expected kind auto or blank, got %+v", fakeService.requests)
	}
}

// T23 (R01, R22): the summary has the exact lines, and --json prints one object and nothing else.
func TestAdoptCommandPrintsSummaryAndJSON(t *testing.T) {
	t.Run("text", func(t *testing.T) {
		fakeService := &adoptCommandFakeService{outcome: adoptCommandTestOutcome()}

		result := clitest.RunCommand(t, adoptcommands.NewAdoptCommand(fakeService), "", "flows/lead_reply.n8n.json")

		if result.ExitCode != sharederrors.ExitCodeSuccess {
			t.Fatalf("expected success, got exit %d and stderr %q", result.ExitCode, result.Stderr)
		}
		if result.Stdout != adoptCommandExpectedText {
			t.Errorf("unexpected output:\n%s\nwant:\n%s", result.Stdout, adoptCommandExpectedText)
		}
	})
	t.Run("json", func(t *testing.T) {
		fakeService := &adoptCommandFakeService{outcome: adoptCommandTestOutcome()}

		result := clitest.RunCommand(t, adoptcommands.NewAdoptCommand(fakeService), "", "flows/lead_reply.n8n.json", "--json")

		if result.ExitCode != sharederrors.ExitCodeSuccess {
			t.Fatalf("expected success, got exit %d and stderr %q", result.ExitCode, result.Stderr)
		}
		decoded := adoptCommandDecodeSingleObject(t, result.Stdout)
		wantKeys := []string{"source_path", "kind", "source_name", "spec_id", "node_count", "edge_count", "assumptions", "not_imported", "written_files", "verify_verdict", "report_path"}
		for _, key := range wantKeys {
			if _, found := decoded[key]; !found {
				t.Errorf("expected the JSON key %q, got %v", key, decoded)
			}
		}
		if decoded["spec_id"] != "lead-reply" || decoded["node_count"] != float64(4) || decoded["verify_verdict"] != "fail" {
			t.Errorf("unexpected JSON values %v", decoded)
		}
		if !strings.Contains(result.Stdout, "\n  \"") {
			t.Errorf("expected indented JSON, got %q", result.Stdout)
		}
	})
}

// adoptCommandDecodeSingleObject decodes stdout as exactly one JSON object.
func adoptCommandDecodeSingleObject(t *testing.T, stdout string) map[string]any {
	t.Helper()

	decoder := json.NewDecoder(bytes.NewBufferString(stdout))
	decoded := map[string]any{}
	if err := decoder.Decode(&decoded); err != nil {
		t.Fatalf("stdout must be one JSON object, got %q: %v", stdout, err)
	}
	if decoder.More() {
		t.Errorf("stdout must hold nothing after the object, got %q", stdout)
	}
	return decoded
}

// T24 (R21, R22): with an L0 error the summary is printed first, then the error is returned with its exit code.
func TestAdoptCommandPrintsOutcomeBeforeL0Error(t *testing.T) {
	failure := verifyerrors.NewErrVerificationFailed("reports/verify-2026-11-28T09-00.json", []string{"L0"})

	t.Run("text", func(t *testing.T) {
		fakeService := &adoptCommandFakeService{outcome: adoptCommandTestOutcome(), err: failure}

		result := clitest.RunCommand(t, adoptcommands.NewAdoptCommand(fakeService), "", "flows/lead_reply.n8n.json")

		if result.ExitCode != sharederrors.ExitCodeCheckFailed {
			t.Errorf("expected exit 6, got %d", result.ExitCode)
		}
		if result.Stdout != adoptCommandExpectedText {
			t.Errorf("expected the summary on stdout, got %q", result.Stdout)
		}
		if !strings.HasPrefix(result.Stderr, "Error: ") {
			t.Errorf("expected the error on stderr, got %q", result.Stderr)
		}
	})
	t.Run("json", func(t *testing.T) {
		fakeService := &adoptCommandFakeService{outcome: adoptCommandTestOutcome(), err: failure}

		result := clitest.RunCommand(t, adoptcommands.NewAdoptCommand(fakeService), "", "flows/lead_reply.n8n.json", "--json")

		if result.ExitCode != sharederrors.ExitCodeCheckFailed {
			t.Errorf("expected exit 6, got %d", result.ExitCode)
		}
		decoded := adoptCommandDecodeSingleObject(t, result.Stdout)
		if decoded["report_path"] != "reports/verify-2026-11-28T09-00.json" {
			t.Errorf("expected the report path in the JSON, got %v", decoded)
		}
		if strings.Contains(result.Stdout, "Error:") {
			t.Errorf("stdout must hold the object only, got %q", result.Stdout)
		}
	})
}

// T24 (R21): an error without an outcome prints nothing on stdout and passes its exit code through.
func TestAdoptCommandPrintsNothingWhenThereIsNoOutcome(t *testing.T) {
	refusal := adopterrors.NewErrAdoptWouldOverwrite("spec.yaml")
	fakeService := &adoptCommandFakeService{err: refusal}

	result := clitest.RunCommand(t, adoptcommands.NewAdoptCommand(fakeService), "", "flow.json")

	if result.ExitCode != sharederrors.ExitCodeConflict || result.Stdout != "" {
		t.Errorf("expected exit 4 and no stdout, got %d and %q", result.ExitCode, result.Stdout)
	}
	if !strings.Contains(result.Stderr, "spec.yaml") {
		t.Errorf("expected the error to name spec.yaml, got %q", result.Stderr)
	}
}

// T54 (R22, E42, new row): empty lists print as [] and never as null in the JSON output.
func TestAdoptCommandJSONPrintsEmptyListsAsArrays(t *testing.T) {
	fakeService := &adoptCommandFakeService{outcome: adoptmodels.AdoptOutcome{
		SourcePath: "flow.json", Kind: adopt.AdoptKindN8n, SourceName: "Flow", SpecID: "flow", NodeCount: 1,
	}}

	result := clitest.RunCommand(t, adoptcommands.NewAdoptCommand(fakeService), "", "flow.json", "--json")

	if result.ExitCode != sharederrors.ExitCodeSuccess {
		t.Fatalf("expected success, got exit %d and stderr %q", result.ExitCode, result.Stderr)
	}
	if strings.Contains(result.Stdout, "null") {
		t.Errorf("empty lists must print as [], got %q", result.Stdout)
	}
	decoded := adoptCommandDecodeSingleObject(t, result.Stdout)
	for _, key := range []string{"assumptions", "not_imported", "written_files"} {
		list, isList := decoded[key].([]any)
		if !isList || len(list) != 0 {
			t.Errorf("expected %s to be an empty list, got %v", key, decoded[key])
		}
	}
}
