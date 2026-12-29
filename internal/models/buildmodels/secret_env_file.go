package buildmodels

// The two files the build writes for the secrets a workflow needs (feature 006). Forge never asks for a secret
// while it builds: it lists the names here and the user fills in the values before `forge resume`.
const (
	// SecretEnvFileName is the file the user fills in. It is ignored by git and readable by its owner only.
	SecretEnvFileName = ".env"
	// SecretEnvExampleFileName lists every secret name with an empty value. It is safe to commit.
	SecretEnvExampleFileName = ".env.example"
)

// SecretEnvEntry is one NAME=value line of a .env file. Value is "" for a name the user has not filled in yet.
type SecretEnvEntry struct {
	Name  string
	Value string
}

// SecretEnvFiles is what the build wrote for the workflow's secrets. It is printed, not stored.
type SecretEnvFiles struct {
	SecretNames   []string          `json:"secret_names"`           // every secret the spec needs, sorted, once each
	AddedNames    []string          `json:"added_names"`            // names this build added to .env (new file or new secret)
	MissingNames  []string          `json:"missing_names"`          // names still without a value in .env or the shell
	EnvFile       string            `json:"env_file,omitempty"`     // "" when the workflow needs no secret
	ExampleFile   string            `json:"example_file,omitempty"` // "" when the workflow needs no secret
	Purpose       map[string]string `json:"purpose,omitempty"`      // plain words per secret name, such as "sends your email"
	OpenRouterKey string            `json:"openrouter_key,omitempty"`
}

// SecretEnvironment is the environment a run gets: Forge's own plus the filled .env values. SecretValues are
// the values the names listed in .env have in that run, from the file or from the shell, so the caller can hide them in
// any output the run prints.
type SecretEnvironment struct {
	Variables    []string
	SecretValues []string
}
