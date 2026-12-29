package sharedmodels

// SecretReferenceKind says how a secret reference is resolved at run time.
type SecretReferenceKind string

// The two ways a secret can be referenced.
const (
	SecretReferenceKindEnvironment SecretReferenceKind = "environment" // "$NAME"
	SecretReferenceKindCommand     SecretReferenceKind = "command"     // "!command"
)

// SecretReference is a pointer to a secret, never the secret itself.
type SecretReference struct {
	Kind    SecretReferenceKind `json:"kind" yaml:"kind"`
	Name    string              `json:"name,omitempty" yaml:"name,omitempty"`       // set when Kind is environment
	Command string              `json:"command,omitempty" yaml:"command,omitempty"` // set when Kind is command
	Raw     string              `json:"raw" yaml:"raw"`                             // the reference as written
}

// SecretRedactionMarker replaces every literal secret in redacted text.
const SecretRedactionMarker = "[REDACTED]"

// SecretMatch is one literal secret found in a text. It never holds the secret text.
type SecretMatch struct {
	Rule  string `json:"rule" yaml:"rule"`   // one of the SecretRule... ids
	Start int    `json:"start" yaml:"start"` // byte offset, inclusive
	End   int    `json:"end" yaml:"end"`     // byte offset, exclusive
}

// Rule ids, in the order the scanner applies them (this order breaks ties).
const (
	SecretRuleAnthropicAPIKey      = "anthropic_api_key"
	SecretRuleOpenAIAPIKey         = "openai_api_key"
	SecretRuleGitHubToken          = "github_token"
	SecretRuleAWSAccessKeyID       = "aws_access_key_id"
	SecretRuleSlackToken           = "slack_token"
	SecretRuleSlackWebhook         = "slack_webhook"
	SecretRuleGoogleAPIKey         = "google_api_key"
	SecretRuleStripeSecretKey      = "stripe_secret_key"
	SecretRulePrivateKeyBlock      = "private_key_block"
	SecretRuleJSONWebToken         = "json_web_token"
	SecretRuleBearerToken          = "bearer_token"
	SecretRuleURLCredentials       = "url_credentials"
	SecretRuleCredentialAssignment = "credential_assignment"
	SecretRuleHighEntropyString    = "high_entropy_string"
)
