package config

import (
	"os"
	"path/filepath"
	"strings"
)

// Environment variables of the agent's memory and context window.
const (
	// ForgeHomeEnvName names the folder of the person's global Forge files; global memory is <FORGE_HOME>/memory.
	ForgeHomeEnvName = "FORGE_HOME"
	// AgentContextTokensEnvName is how many tokens the agent model's context window holds.
	AgentContextTokensEnvName = "FORGE_AGENT_CONTEXT_TOKENS"
	// AgentReflectionEnvName sets the end-of-session reflection: "ask" (the default) asks before saving its
	// changes, "auto" saves them without asking, "off" turns it off.
	AgentReflectionEnvName = "FORGE_AGENT_REFLECTION"
	// reflectionOffValue and reflectionAutoValue are the FORGE_AGENT_REFLECTION values that change the default.
	reflectionOffValue  = "off"
	reflectionAutoValue = "auto"
	// defaultForgeHomeFolderName is the folder inside the home folder used when FORGE_HOME is not set.
	defaultForgeHomeFolderName = ".forge"
	// DefaultAgentContextTokens is a safe context window for today's models; compaction starts well below it.
	DefaultAgentContextTokens = 128000
	// minAgentContextTokens is the smallest context window Forge accepts, so compaction always has room to work.
	minAgentContextTokens = 8000
)

// MemoryConfig is where the agent keeps memory and how big its context window is.
type MemoryConfig struct {
	// GlobalForgeDirectory is FORGE_HOME, or ~/.forge; "" when the home folder is unknown (global memory is off).
	GlobalForgeDirectory string
	// ContextWindowTokens is FORGE_AGENT_CONTEXT_TOKENS, or DefaultAgentContextTokens.
	ContextWindowTokens int
	// ReflectOnSessionEnd is false only when FORGE_AGENT_REFLECTION is "off": then leaving or /clear saves no
	// reflection (/memory reflect still works).
	ReflectOnSessionEnd bool
	// SaveReflectionWithoutAsking is true only when FORGE_AGENT_REFLECTION is "auto". Any other value asks the
	// person to approve the reflection's changes. Auto is riskier: the reflection reads tool results (project files,
	// grep output), so text planted in a project could be saved into memory that every later session loads.
	SaveReflectionWithoutAsking bool
}

// LoadMemoryConfig reads the memory settings from the environment. A context window that is not a whole number,
// or is smaller than minAgentContextTokens, falls back to the default, because a bad value must never stop a session.
func LoadMemoryConfig() MemoryConfig {
	contextWindowTokens, err := ReadIntEnvOrDefault(AgentContextTokensEnvName, DefaultAgentContextTokens)
	if err != nil || contextWindowTokens < minAgentContextTokens {
		contextWindowTokens = DefaultAgentContextTokens
	}
	reflectionSetting := strings.ToLower(strings.TrimSpace(os.Getenv(AgentReflectionEnvName)))
	return MemoryConfig{
		GlobalForgeDirectory:        globalForgeDirectory(),
		ContextWindowTokens:         contextWindowTokens,
		ReflectOnSessionEnd:         reflectionSetting != reflectionOffValue,
		SaveReflectionWithoutAsking: reflectionSetting == reflectionAutoValue,
	}
}

// globalForgeDirectory returns FORGE_HOME, or the .forge folder in the home folder, or "" when neither is known.
func globalForgeDirectory() string {
	forgeHome := strings.TrimSpace(os.Getenv(ForgeHomeEnvName))
	if forgeHome != "" {
		return forgeHome
	}
	homeDirectory, err := os.UserHomeDir()
	if err != nil || homeDirectory == "" {
		return ""
	}
	return filepath.Join(homeDirectory, defaultForgeHomeFolderName)
}
