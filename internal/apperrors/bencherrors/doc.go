// Package bencherrors holds the errors of ForgeBench: runs, A/B runs, ablations, scorecards, contributions and recipe promotion.
//
// Rules (see docs/architecture/errors-and-validation.md):
//   - one file per domain: project_errors.go, validation_errors.go, ...
//   - one struct per failure, each with a NewErr... constructor
//   - each error knows its own exit code (from sharederrors), so there is no giant switch anywhere
package bencherrors
