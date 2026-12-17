package config_test

import (
	"testing"

	config "harness_cli/internal/config"
)

// T5: the price list comes from OpenRouter unless the setting names another server or turns downloads off.
func TestLoadModelPriceConfigReadsTheDownloadAddress(t *testing.T) {
	testCases := []struct {
		name     string
		value    string
		expected string
	}{
		{name: "not set", value: "", expected: config.DefaultAgentAPIBaseURL},
		{name: "another server", value: "http://127.0.0.1:9000/", expected: "http://127.0.0.1:9000"},
		{name: "off", value: "off", expected: ""},
		{name: "off in capitals", value: "OFF", expected: ""},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Setenv(config.ModelPricesAPIBaseURLEnvName, testCase.value)

			if apiBaseURL := config.LoadModelPriceConfig().APIBaseURL; apiBaseURL != testCase.expected {
				t.Errorf("expected %q, got %q", testCase.expected, apiBaseURL)
			}
		})
	}
}
