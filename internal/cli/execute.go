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
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"harness_cli/internal/app"
	"harness_cli/internal/apperrors"
	"harness_cli/internal/config"
	"harness_cli/internal/services"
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
	return runAndClose(application, arguments, os.Stdout, os.Stderr)
}

// RunWithApp runs the CLI against an already-built App and prints any error. It does not close the core,
// because tests call it many times on one App.
func RunWithApp(application *app.App, arguments []string, standardOutput io.Writer, errorOutput io.Writer) int {
	err := executeRootCommand(application, arguments, standardOutput, errorOutput)
	if err != nil {
		return printErrorAndGetExitCode(errorOutput, err)
	}
	return apperrors.ExitCodeSuccess
}

// runAndClose runs one command, then closes the core once so no sidecar process is left behind.
func runAndClose(application *app.App, arguments []string, standardOutput io.Writer, errorOutput io.Writer) int {
	commandError := executeRootCommand(application, arguments, standardOutput, errorOutput)
	closeError := application.CoreAdapter.Close(context.Background())
	err := errors.Join(commandError, closeError)
	if err != nil {
		return printErrorAndGetExitCode(errorOutput, err)
	}
	return apperrors.ExitCodeSuccess
}

// executeRootCommand builds the root command, wires the streams and runs it.
func executeRootCommand(application *app.App, arguments []string, standardOutput io.Writer, errorOutput io.Writer) error {
	rootCommand := NewRootCommand(application)
	rootCommand.SetArgs(arguments)
	rootCommand.SetOut(standardOutput)
	rootCommand.SetErr(errorOutput)
	return rootCommand.Execute()
}

// printErrorAndGetExitCode is the single place where errors reach the user. Secrets are redacted.
func printErrorAndGetExitCode(errorOutput io.Writer, err error) int {
	fmt.Fprintf(errorOutput, "Error: %s\n", services.RedactText(err.Error(), nil))
	return apperrors.ExitCodeFor(err)
}
