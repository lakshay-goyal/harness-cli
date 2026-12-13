package requests

import (
	"harness_cli/internal/models/agentmodels"
	"harness_cli/internal/validators"
)

// Limits of one memory entry: a short name and one short line of description, so memory stays small enough to
// load into every session.
const (
	maxMemoryNameLength        = 80
	maxMemoryDescriptionLength = 300
	// memoryNameForbiddenText would end the bold name of a "- **name**: description" line early.
	memoryNameForbiddenText = "**"
)

// memoryScopes and memoryKinds are the values the remember and forget_memory tools accept.
var (
	memoryScopes = []string{string(agentmodels.MemoryScopeGlobal), string(agentmodels.MemoryScopeProject)}
	memoryKinds  = []string{string(agentmodels.MemoryKindFact), string(agentmodels.MemoryKindProcedure)}
)

// RememberMemoryRequest is the input of the agent's remember tool: save or update one memory entry.
type RememberMemoryRequest struct {
	Scope       string
	Kind        string
	Name        string
	Description string
}

// Validate checks the scope, the kind and that name and description are short single lines.
func (request RememberMemoryRequest) Validate() error {
	if err := validateMemoryAddress(request.Scope, request.Kind, request.Name); err != nil {
		return err
	}
	if err := validators.RequireNotBlank("description", request.Description); err != nil {
		return err
	}
	if err := validators.RequireMaxLength("description", request.Description, maxMemoryDescriptionLength); err != nil {
		return err
	}
	return validators.RequireSingleLine("description", request.Description)
}

// ForgetMemoryRequest is the input of the agent's forget_memory tool: delete one memory entry.
type ForgetMemoryRequest struct {
	Scope string
	Kind  string
	Name  string
}

// Validate checks the scope, the kind and the name.
func (request ForgetMemoryRequest) Validate() error {
	return validateMemoryAddress(request.Scope, request.Kind, request.Name)
}

// validateMemoryAddress checks the three fields that pick one memory entry.
func validateMemoryAddress(scope string, kind string, name string) error {
	if err := validators.RequireOneOf("scope", scope, memoryScopes); err != nil {
		return err
	}
	if err := validators.RequireOneOf("kind", kind, memoryKinds); err != nil {
		return err
	}
	if err := validators.RequireNotBlank("name", name); err != nil {
		return err
	}
	if err := validators.RequireMaxLength("name", name, maxMemoryNameLength); err != nil {
		return err
	}
	if err := validators.RequireSingleLine("name", name); err != nil {
		return err
	}
	return validators.RequireNotContaining("name", name, memoryNameForbiddenText)
}
