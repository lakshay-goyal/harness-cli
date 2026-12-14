package config_test

import (
	"testing"

	config "harness_cli/internal/config"
)

func TestInternalCommandsEnabledOnlyForTheHarnessSwitch(t *testing.T) {
	testCases := []struct {
		value string
		want  bool
	}{
		{value: "", want: false},
		{value: "0", want: false},
		{value: "true", want: false},
		{value: config.InternalCommandsEnvValue, want: true},
	}
	for _, testCase := range testCases {
		t.Run("value "+testCase.value, func(t *testing.T) {
			t.Setenv(config.InternalCommandsEnvName, testCase.value)

			if got := config.InternalCommandsEnabled(); got != testCase.want {
				t.Errorf("InternalCommandsEnabled() = %v, want %v", got, testCase.want)
			}
		})
	}
}
