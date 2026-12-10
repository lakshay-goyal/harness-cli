// Package sharedcommands holds the commands and helpers every phase shares: init, status, version, output printing, usage errors
// and the terminal prompter.
//
// Commands are thin. Each one only:
//  1. reads arguments and flags into a request struct,
//  2. calls request.Validate(),
//  3. calls one service method,
//  4. maps the result to a DTO and prints it.
//
// Business rules never live here. internal/cli registers every command in root_command.go.
package sharedcommands
