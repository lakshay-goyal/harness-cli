// Package designerrors holds the errors of the design phase: design, spec, spec review, diagrams, lint, traceability and data handling.
//
// Rules (see docs/architecture/errors-and-validation.md):
//   - one file per domain: project_errors.go, validation_errors.go, ...
//   - one struct per failure, each with a NewErr... constructor
//   - each error knows its own exit code (from sharederrors), so there is no giant switch anywhere
package designerrors
