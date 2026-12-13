package config

import (
	"path/filepath"
	"testing"
)

func TestLoadMemoryConfigUsesForgeHomeAndTheContextWindow(t *testing.T) {
	t.Setenv(ForgeHomeEnvName, "/tmp/forge-home")
	t.Setenv(AgentContextTokensEnvName, "200000")

	memoryConfig := LoadMemoryConfig()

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
	t.Setenv(ForgeHomeEnvName, "")
	t.Setenv(AgentContextTokensEnvName, "")

	memoryConfig := LoadMemoryConfig()

	if memoryConfig.GlobalForgeDirectory != filepath.Join(homeDirectory, ".forge") {
		t.Errorf("GlobalForgeDirectory = %q, want %s/.forge", memoryConfig.GlobalForgeDirectory, homeDirectory)
	}
	if memoryConfig.ContextWindowTokens != DefaultAgentContextTokens {
		t.Errorf("ContextWindowTokens = %d, want the default", memoryConfig.ContextWindowTokens)
	}
}

func TestLoadMemoryConfigIgnoresABadContextWindow(t *testing.T) {
	for _, value := range []string{"lots", "100"} {
		t.Setenv(AgentContextTokensEnvName, value)

		if tokens := LoadMemoryConfig().ContextWindowTokens; tokens != DefaultAgentContextTokens {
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
			t.Setenv(AgentReflectionEnvName, testCase.value)

			memoryConfig := LoadMemoryConfig()

			if memoryConfig.ReflectOnSessionEnd != testCase.wantOn || memoryConfig.SaveReflectionWithoutAsking != testCase.wantNoAsk {
				t.Errorf("ReflectOnSessionEnd = %v, SaveReflectionWithoutAsking = %v; want %v, %v",
					memoryConfig.ReflectOnSessionEnd, memoryConfig.SaveReflectionWithoutAsking, testCase.wantOn, testCase.wantNoAsk)
			}
		})
	}
}
