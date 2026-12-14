package adopt_test

import (
	"errors"
	"strings"
	"testing"

	adopt "harness_cli/internal/services/adopt"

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
		request   adopt.AdoptRequest
		wantField string // "" means the request is valid
	}{
		{"blank path", adopt.AdoptRequest{SourcePath: ""}, "path"},
		{"spaces only", adopt.AdoptRequest{SourcePath: "   "}, "path"},
		{"absolute path", adopt.AdoptRequest{SourcePath: "/tmp/x.json"}, "path"},
		{"parent folder", adopt.AdoptRequest{SourcePath: "../x.json"}, "path"},
		{"parent in the middle", adopt.AdoptRequest{SourcePath: "flows/../../x.json"}, "path"},
		{"parent at the end", adopt.AdoptRequest{SourcePath: "flows/.."}, "path"},
		{"NUL byte", adopt.AdoptRequest{SourcePath: "flows/a\x00b.json"}, "path"},
		{"backslash parent (new row T26)", adopt.AdoptRequest{SourcePath: `..\x.json`}, "path"},
		{"backslash in the middle (new row T26)", adopt.AdoptRequest{SourcePath: `flows\..\..\x.json`}, "path"},
		{"unknown kind", adopt.AdoptRequest{SourcePath: "x.json", Kind: "zip"}, "kind"},
		{"kind in capitals", adopt.AdoptRequest{SourcePath: "x.json", Kind: "N8N"}, "kind"},
		{"name with capitals and underscore", adopt.AdoptRequest{SourcePath: "x.json", Name: "Bad_Name"}, "name"},
		{"name starting with a dash", adopt.AdoptRequest{SourcePath: "x.json", Name: "-bad"}, "name"},
		{"name of 61 characters", adopt.AdoptRequest{SourcePath: "x.json", Name: strings.Repeat("a", 61)}, "name"},
		{"plain path", adopt.AdoptRequest{SourcePath: "x.json"}, ""},
		{"path with spaces", adopt.AdoptRequest{SourcePath: "my flows/my flow.json"}, ""},
		{"dots inside a name", adopt.AdoptRequest{SourcePath: "flows/a..b.json"}, ""},
		{"kind auto", adopt.AdoptRequest{SourcePath: "x.json", Kind: adopt.AdoptKindAuto}, ""},
		{"kind n8n", adopt.AdoptRequest{SourcePath: "x.json", Kind: adopt.AdoptKindN8n}, ""},
		{"kind script", adopt.AdoptRequest{SourcePath: "x.py", Kind: adopt.AdoptKindScript}, ""},
		{"name of 60 characters", adopt.AdoptRequest{SourcePath: "x.json", Name: strings.Repeat("a", 60)}, ""},
		{"name starting with a digit", adopt.AdoptRequest{SourcePath: "x.json", Name: "2nd-flow"}, ""},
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
