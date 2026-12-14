package adopt_test

import (
	"errors"
	"strings"
	"testing"

	adopt "harness_cli/internal/services/adopt"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/sharederrors"
)

// adoptTestExpectInvalidField asserts the error is ErrInvalidInput for one field with exit code 2.
func adoptTestExpectInvalidField(t *testing.T, err error, wantField string) {
	t.Helper()

	var invalidError *sharederrors.ErrInvalidInput
	if !errors.As(err, &invalidError) {
		t.Fatalf("expected ErrInvalidInput for %q, got %T: %v", wantField, err, err)
	}
	if invalidError.Field != wantField {
		t.Errorf("expected field %q, got %q", wantField, invalidError.Field)
	}
	if invalidError.ExitCode() != sharederrors.ExitCodeInvalidInput {
		t.Errorf("expected exit code 2, got %d", invalidError.ExitCode())
	}
}

// T01 (R02, E01, E02): bad paths, kinds and names give exit 2 with the field.
func TestValidateAdoptRequestRejectsBadShapes(t *testing.T) {
	tests := []struct {
		name      string
		request   types.AdoptRequest
		wantField string // "" means the request is valid
	}{
		{"blank path", types.AdoptRequest{SourcePath: ""}, "path"},
		{"spaces only", types.AdoptRequest{SourcePath: "   "}, "path"},
		{"absolute path", types.AdoptRequest{SourcePath: "/tmp/x.json"}, "path"},
		{"parent folder", types.AdoptRequest{SourcePath: "../x.json"}, "path"},
		{"parent in the middle", types.AdoptRequest{SourcePath: "flows/../../x.json"}, "path"},
		{"parent at the end", types.AdoptRequest{SourcePath: "flows/.."}, "path"},
		{"NUL byte", types.AdoptRequest{SourcePath: "flows/a\x00b.json"}, "path"},
		{"backslash parent (new row T26)", types.AdoptRequest{SourcePath: `..\x.json`}, "path"},
		{"backslash in the middle (new row T26)", types.AdoptRequest{SourcePath: `flows\..\..\x.json`}, "path"},
		{"unknown kind", types.AdoptRequest{SourcePath: "x.json", Kind: "zip"}, "kind"},
		{"kind in capitals", types.AdoptRequest{SourcePath: "x.json", Kind: "N8N"}, "kind"},
		{"name with capitals and underscore", types.AdoptRequest{SourcePath: "x.json", Name: "Bad_Name"}, "name"},
		{"name starting with a dash", types.AdoptRequest{SourcePath: "x.json", Name: "-bad"}, "name"},
		{"name of 61 characters", types.AdoptRequest{SourcePath: "x.json", Name: strings.Repeat("a", 61)}, "name"},
		{"plain path", types.AdoptRequest{SourcePath: "x.json"}, ""},
		{"path with spaces", types.AdoptRequest{SourcePath: "my flows/my flow.json"}, ""},
		{"dots inside a name", types.AdoptRequest{SourcePath: "flows/a..b.json"}, ""},
		{"kind auto", types.AdoptRequest{SourcePath: "x.json", Kind: adopt.AdoptKindAuto}, ""},
		{"kind n8n", types.AdoptRequest{SourcePath: "x.json", Kind: adopt.AdoptKindN8n}, ""},
		{"kind script", types.AdoptRequest{SourcePath: "x.py", Kind: adopt.AdoptKindScript}, ""},
		{"name of 60 characters", types.AdoptRequest{SourcePath: "x.json", Name: strings.Repeat("a", 60)}, ""},
		{"name starting with a digit", types.AdoptRequest{SourcePath: "x.json", Name: "2nd-flow"}, ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := adopt.ValidateAdoptRequest(test.request)

			if test.wantField == "" {
				if err != nil {
					t.Errorf("expected a valid request, got %v", err)
				}
				return
			}
			adoptTestExpectInvalidField(t, err, test.wantField)
		})
	}
}
