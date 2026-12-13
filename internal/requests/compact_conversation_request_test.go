package requests

import (
	"strings"
	"testing"
)

func TestCompactConversationRequestValidate(t *testing.T) {
	testCases := []struct {
		name    string
		focus   string
		wantErr bool
	}{
		{name: "no focus", focus: "", wantErr: false},
		{name: "short focus", focus: "keep the deploy details", wantErr: false},
		{name: "too long", focus: strings.Repeat("x", maxCompactionFocusLength+1), wantErr: true},
		{name: "two lines", focus: "keep\nthis", wantErr: true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			err := CompactConversationRequest{Focus: testCase.focus}.Validate()

			if (err != nil) != testCase.wantErr {
				t.Fatalf("Validate() error = %v, want error %v", err, testCase.wantErr)
			}
		})
	}
}
