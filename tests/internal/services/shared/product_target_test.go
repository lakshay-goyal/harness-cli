package shared_test

import (
	"testing"

	"harness_cli/internal/models/sharedmodels"
	shared "harness_cli/internal/services/shared"
)

// A saved result counts for the signed contract only when both name the same framework.
func TestIsMadeForTargetComparesTheFramework(t *testing.T) {
	crewAI := &sharedmodels.ProductTarget{Framework: "crewai", Hosting: sharedmodels.HostingThisComputer}
	testCases := []struct {
		name     string
		saved    *sharedmodels.ProductTarget
		signed   *sharedmodels.ProductTarget
		expected bool
	}{
		{"an old contract names no framework", nil, nil, true},
		{"an old contract accepts a result with a target", crewAI, nil, true},
		{"a result without a target is not for crewai", nil, crewAI, false},
		{"the same framework", &sharedmodels.ProductTarget{Framework: "crewai"}, crewAI, true},
		{"another framework", &sharedmodels.ProductTarget{Framework: "n8n"}, crewAI, false},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			if result := shared.IsMadeForTarget(testCase.saved, testCase.signed); result != testCase.expected {
				t.Errorf("IsMadeForTarget = %v, want %v", result, testCase.expected)
			}
		})
	}
}
