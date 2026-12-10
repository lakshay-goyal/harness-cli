// Package sharederrors holds the errors every phase can return: exit codes, the error interfaces, validation, project, phase,
// profile, policy, cost, cron, prompter and sidecar errors.
//
// Rules (see docs/architecture/errors-and-validation.md):
//   - one file per domain: project_errors.go, validation_errors.go, ...
//   - one struct per failure, each with a NewErr... constructor
//   - each error knows its own exit code (from sharederrors), so there is no giant switch anywhere
package sharederrors
