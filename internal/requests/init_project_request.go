// Package requests holds the input structs of every command.
//
// A request is the "inbound boundary": the command fills it from flags and
// arguments, calls Validate, and only then passes it to a service.
// Validate checks shape only (required, length, format). Business rules
// such as "a project must not exist yet" live in the service guards.
package requests

import "harness_cli/internal/validators"

// Limits for InitProjectRequest fields.
const (
	maxProjectNameLength = 60
	maxProjectGoalLength = 500
)

// InitProjectRequest is the input of `forge init`.
type InitProjectRequest struct {
	Name string
	Goal string
}

// Validate checks that the name and goal are acceptable.
func (request InitProjectRequest) Validate() error {
	if err := validators.RequireNotBlank("name", request.Name); err != nil {
		return err
	}
	if err := validators.RequireMaxLength("name", request.Name, maxProjectNameLength); err != nil {
		return err
	}
	if err := validators.RequireSimpleName("name", request.Name); err != nil {
		return err
	}
	if err := validators.RequireMaxLength("goal", request.Goal, maxProjectGoalLength); err != nil {
		return err
	}
	return nil
}
