package requests_test

import (
	"strings"
	"testing"

	requests "harness_cli/internal/requests"
)

func TestCompactConversationRequestValidate(t *testing.T) {
	testCases := []struct {
		name    string
		focus   string
		wantErr bool
	}{
		{name: "no focus", focus: "", wantErr: false},
		{name: "short focus", focus: "keep the deploy details", wantErr: false},
		{name: "too long", focus: strings.Repeat("x", requests.MaxCompactionFocusLength+1), wantErr: true},
		{name: "two lines", focus: "keep\nthis", wantErr: true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			err := requests.CompactConversationRequest{Focus: testCase.focus}.Validate()

			if (err != nil) != testCase.wantErr {
				t.Fatalf("Validate() error = %v, want error %v", err, testCase.wantErr)
			}
		})
	}
}
