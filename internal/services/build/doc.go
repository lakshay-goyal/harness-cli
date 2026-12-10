// Package build holds the build phase: compiling the spec for each target (TypeScript, n8n, Agent SDK), writing node
// bodies and generating and running node tests.
//
// A service makes decisions: it runs the business guards, calls the
// repositories, logs what happened and returns typed errors from apperrors.
// It never parses flags and never prints to the terminal.
//
// Each domain is split into small files so the happy path stays easy to read:
//   - <domain>_service.go        the interface, constructor and main methods
//   - <domain>_service_guards.go the business rules ("guards")
package build
