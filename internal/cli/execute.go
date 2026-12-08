// Package cli holds the commands of the forge binary, built with Cobra.
//
// Commands are thin. Each one only:
//  1. reads arguments and flags into a request struct,
//  2. calls request.Validate(),
//  3. calls one service method,
//  4. maps the result to a DTO and prints it.
//
// Business rules never live here. Errors are printed in one place: Execute.
package cli

import (
	"fmt"
	"io"
	"os"

	"harness_cli/internal/app"
	"harness_cli/internal/apperrors"
	"harness_cli/internal/config"
)

// Execute runs the forge CLI with the given arguments and returns the exit code.
func Execute(arguments []string) int {
	appConfig, err := config.Load()
	if err != nil {
		return printErrorAndGetExitCode(os.Stderr, err)
	}

	application, err := app.NewApp(appConfig)
	if err != nil {
		return printErrorAndGetExitCode(os.Stderr, err)
	}
	return RunWithApp(application, arguments, os.Stdout, os.Stderr)
}

// RunWithApp runs the CLI against an already-built App. Tests call this
// directly with an in-memory App and capture what is printed.
func RunWithApp(application *app.App, arguments []string, standardOutput io.Writer, errorOutput io.Writer) int {
	rootCommand := NewRootCommand(application)
	rootCommand.SetArgs(arguments)
	rootCommand.SetOut(standardOutput)
	rootCommand.SetErr(errorOutput)

	if err := rootCommand.Execute(); err != nil {
		return printErrorAndGetExitCode(errorOutput, err)
	}
	return apperrors.ExitCodeSuccess
}

// printErrorAndGetExitCode is the single place where errors reach the user.
func printErrorAndGetExitCode(errorOutput io.Writer, err error) int {
	fmt.Fprintf(errorOutput, "Error: %v\n", err)
	return apperrors.ExitCodeFor(err)
}
