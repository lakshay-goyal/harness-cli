package requests

import (
	"strings"
	"testing"
)

func TestRememberMemoryRequestValidate(t *testing.T) {
	valid := RememberMemoryRequest{Scope: "global", Kind: "fact", Name: "prefers-typescript", Description: "TypeScript only"}
	testCases := []struct {
		name      string
		change    func(request *RememberMemoryRequest)
		wantError bool
	}{
		{name: "valid", change: func(*RememberMemoryRequest) {}},
		{name: "project procedure", change: func(request *RememberMemoryRequest) { request.Scope, request.Kind = "project", "procedure" }},
		{name: "unknown scope", change: func(request *RememberMemoryRequest) { request.Scope = "team" }, wantError: true},
		{name: "unknown kind", change: func(request *RememberMemoryRequest) { request.Kind = "episode" }, wantError: true},
		{name: "blank name", change: func(request *RememberMemoryRequest) { request.Name = " " }, wantError: true},
		{name: "long name", change: func(request *RememberMemoryRequest) { request.Name = strings.Repeat("n", 81) }, wantError: true},
		{name: "two-line name", change: func(request *RememberMemoryRequest) { request.Name = "a\nb" }, wantError: true},
		{name: "name that ends the bold early", change: func(request *RememberMemoryRequest) { request.Name = "a**: b" }, wantError: true},
		{name: "blank description", change: func(request *RememberMemoryRequest) { request.Description = "" }, wantError: true},
		{name: "long description", change: func(request *RememberMemoryRequest) { request.Description = strings.Repeat("d", 301) }, wantError: true},
		{name: "two-line description", change: func(request *RememberMemoryRequest) { request.Description = "a\r\nb" }, wantError: true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			request := valid
			testCase.change(&request)

			err := request.Validate()

			if (err != nil) != testCase.wantError {
				t.Errorf("Validate() error = %v, want error %v", err, testCase.wantError)
			}
		})
	}
}

func TestForgetMemoryRequestValidate(t *testing.T) {
	if err := (ForgetMemoryRequest{Scope: "project", Kind: "fact", Name: "tone"}).Validate(); err != nil {
		t.Errorf("Validate() error = %v, want nil", err)
	}
	if err := (ForgetMemoryRequest{Scope: "project", Kind: "fact"}).Validate(); err == nil {
		t.Error("Validate() of a blank name = nil, want an error")
	}
}
