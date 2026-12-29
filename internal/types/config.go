package types

import (
	"time"
)

// SidecarConfig says where the sidecar hosts live and how long a handshake may take.
type SidecarConfig struct {
	// Home is the absolute folder that holds the sidecar hosts (typescript/, python/, protocol/).
	Home string
	// HandshakeTimeout is how long a sidecar may take to answer sidecar.hello.
	HandshakeTimeout time.Duration
}

// AgentConfig is the interactive agent's settings.
type AgentConfig struct {
	// Model is FORGE_AGENT_MODEL, or "" when it is not set: the agent then starts with the model `forge login` saved
	// (sharedmodels.DefaultAgentModel when none is saved). /model changes it for one session.
	Model string
	// APIBaseURL is where the chat calls and the questions for a call's cost go: OpenRouter, or a local test server.
	APIBaseURL string
}

// ModelPriceConfig says where the public model price list is downloaded from.
type ModelPriceConfig struct {
	// APIBaseURL is OpenRouter, or a local test server; "" turns downloads off.
	APIBaseURL string
}

// FixConfig is the fix loop budget read from the environment.
type FixConfig struct {
	// MaxTries is how many times the builder may try to repair a failing node (0–10).
	MaxTries int
	// TokenBudget is how many builder tokens the whole loop may spend (1000–10000000).
	TokenBudget int
}

// NodeConfig says which program runs generated TypeScript.
type NodeConfig struct {
	// Command is the program name or path, used as one word (never split on spaces).
	Command string
	// CheckEnvironment is the environment of the runs that test generated TypeScript before a person uses it (step
	// tests, sample runs, check examples, the compile check and proof runs): a few harmless variables, no secrets.
	CheckEnvironment []string
}

// JudgeConfig is the judge settings.
type JudgeConfig struct {
	// Judge is which judge gives verdicts: codex, core or scripted.
	Judge string
	// CodexCommand is the program that runs codex.
	CodexCommand string
	// FallbackModel is the model of the core judge used when codex is missing.
	FallbackModel string
	// ScriptPath is the script the scripted judge replays (only used when Judge is scripted).
	ScriptPath string
}

// PythonConfig says which program runs exported Python projects.
type PythonConfig struct {
	// Command is the program name or path, used as one word (never split on spaces).
	Command string
	// ForcedCommand is FORGE_PYTHON_COMMAND as the user set it, or "" when it is blank. A forced command is never
	// replaced by another Python.
	ForcedCommand string
	// CheckEnvironment is the environment of `python3 main.py --check`, of the step tests and of the sample runs: a few
	// harmless variables, the system folders of Windows and no secrets.
	CheckEnvironment []string
	// InstallEnvironment is the environment of the programs that look for Python and install packages: CheckEnvironment
	// plus proxy, certificate and package index settings, still no API keys.
	InstallEnvironment []string
	// StartEnvironment is the environment of the short start that loads a product's packages: the harmless check
	// variables plus the system folders of Windows, without PYTHONDONTWRITEBYTECODE and without any network setting.
	StartEnvironment []string
}

// CoreConfig is the agent-core settings.
type CoreConfig struct {
	// Core is which agent core runs agent calls: sidecar-ts, sidecar-py or scripted.
	Core string
	// ScriptPath is the script the scripted core replays (only used when Core is scripted).
	ScriptPath string
	// BuilderModel is the model for the main agent calls.
	BuilderModel string
	// HelperModel is the model for small helper calls.
	HelperModel string
}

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

// Config is every setting the application reads at startup.
type Config struct {
	// ForgeDirectory is the folder where Forge keeps its files (state.json, specs...).
	ForgeDirectory string
	// ProjectDirectory is the folder for compiled output (src/, tests/, package.json, forge.lock).
	ProjectDirectory string
	// LogLevel is one of: debug, info, warn, error.
	LogLevel string
}

// DeployConfig is the deploy settings: which scheduler, the programs it uses, and how long a run may take.
type DeployConfig struct {
	Deployer              string // resolved: crontab | launchd | fake
	CrontabCommand        string
	LaunchctlCommand      string
	LaunchAgentsDirectory string
	RunTimeout            time.Duration
	ForgeExecutable       string // os.Executable, symlinks resolved
	UserID                int    // os.Getuid
}
