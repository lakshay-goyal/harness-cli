package config_test

import (
	"path/filepath"
	"testing"

	config "harness_cli/internal/config"
)

func TestLoadMemoryConfigUsesForgeHomeAndTheContextWindow(t *testing.T) {
	t.Setenv(config.ForgeHomeEnvName, "/tmp/forge-home")
	t.Setenv(config.AgentContextTokensEnvName, "200000")

	memoryConfig := config.LoadMemoryConfig()

	if memoryConfig.GlobalForgeDirectory != "/tmp/forge-home" {
		t.Errorf("GlobalForgeDirectory = %q, want /tmp/forge-home", memoryConfig.GlobalForgeDirectory)
	}
	if memoryConfig.ContextWindowTokens != 200000 {
		t.Errorf("ContextWindowTokens = %d, want 200000", memoryConfig.ContextWindowTokens)
	}
}

func TestLoadMemoryConfigDefaultsToDotForgeInTheHomeFolder(t *testing.T) {
	homeDirectory := t.TempDir()
	t.Setenv("HOME", homeDirectory)
	t.Setenv(config.ForgeHomeEnvName, "")
	t.Setenv(config.AgentContextTokensEnvName, "")

	memoryConfig := config.LoadMemoryConfig()

	if memoryConfig.GlobalForgeDirectory != filepath.Join(homeDirectory, ".forge") {
		t.Errorf("GlobalForgeDirectory = %q, want %s/.forge", memoryConfig.GlobalForgeDirectory, homeDirectory)
	}
	if memoryConfig.ContextWindowTokens != config.DefaultAgentContextTokens {
		t.Errorf("ContextWindowTokens = %d, want the default", memoryConfig.ContextWindowTokens)
	}
}

func TestLoadMemoryConfigIgnoresABadContextWindow(t *testing.T) {
	for _, value := range []string{"lots", "100"} {
		t.Setenv(config.AgentContextTokensEnvName, value)

		if tokens := config.LoadMemoryConfig().ContextWindowTokens; tokens != config.DefaultAgentContextTokens {
			t.Errorf("FORGE_AGENT_CONTEXT_TOKENS=%q gave %d, want the default", value, tokens)
		}
	}
}

func TestLoadMemoryConfigReadsTheReflectionSetting(t *testing.T) {
	testCases := []struct {
		value     string
		wantOn    bool
		wantNoAsk bool
	}{
		{value: "", wantOn: true, wantNoAsk: false},
		{value: "ask", wantOn: true, wantNoAsk: false},
		{value: "on", wantOn: true, wantNoAsk: false},
		{value: "auto", wantOn: true, wantNoAsk: true},
		{value: " AUTO ", wantOn: true, wantNoAsk: true},
		{value: "off", wantOn: false, wantNoAsk: false},
		{value: " OFF ", wantOn: false, wantNoAsk: false},
	}
	for _, testCase := range testCases {
		t.Run("value "+testCase.value, func(t *testing.T) {
			t.Setenv(config.AgentReflectionEnvName, testCase.value)

			memoryConfig := config.LoadMemoryConfig()

			if memoryConfig.ReflectOnSessionEnd != testCase.wantOn || memoryConfig.SaveReflectionWithoutAsking != testCase.wantNoAsk {
				t.Errorf("ReflectOnSessionEnd = %v, SaveReflectionWithoutAsking = %v; want %v, %v",
					memoryConfig.ReflectOnSessionEnd, memoryConfig.SaveReflectionWithoutAsking, testCase.wantOn, testCase.wantNoAsk)
			}
		})
	}
}
