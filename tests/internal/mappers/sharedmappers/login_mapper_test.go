package sharedmappers_test

import (
	"strings"
	"testing"

	sharedmappers "harness_cli/internal/mappers/sharedmappers"

	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/testutil"
)

func TestToLoginDTOShowsOnlyTheStartAndEndOfTheKey(t *testing.T) {
	loginDTO := sharedmappers.ToLoginDTO(testutil.LoggedInCredentials())

	if loginDTO.Provider != "OpenRouter" {
		t.Errorf("expected provider OpenRouter, got %q", loginDTO.Provider)
	}
	if loginDTO.MaskedKey != "sk-or-v1-…cdef" {
		t.Errorf("expected sk-or-v1-…cdef, got %q", loginDTO.MaskedKey)
	}
	if strings.Contains(loginDTO.MaskedKey, "0123456789") {
		t.Errorf("the masked key shows the middle of the key: %q", loginDTO.MaskedKey)
	}
}

func TestToLoginDTOHidesAShortKeyWhole(t *testing.T) {
	loginDTO := sharedmappers.ToLoginDTO(sharedmodels.Credentials{OpenRouterAPIKey: "sk-or-v1-short"})

	if loginDTO.MaskedKey != "…" {
		t.Errorf("expected a short key to be hidden whole, got %q", loginDTO.MaskedKey)
	}
}

func TestToLoginDTOShowsTheModelAndTheFramework(t *testing.T) {
	credentials := sharedmodels.Credentials{OpenRouterAPIKey: testutil.TestOpenRouterAPIKey, Model: "deepseek/deepseek-r1", Framework: "crewai"}

	loginDTO := sharedmappers.ToLoginDTO(credentials)

	if loginDTO.Model != "deepseek/deepseek-r1" || loginDTO.Framework != "crewai" {
		t.Errorf("expected model deepseek/deepseek-r1 and framework crewai, got %q and %q", loginDTO.Model, loginDTO.Framework)
	}
}
