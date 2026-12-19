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
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"harness_cli/internal/app"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/cli/agentcommands"
	"harness_cli/internal/cli/sharedcommands"
	"harness_cli/internal/config"
	"harness_cli/internal/types"
)

// Execute runs the forge CLI with the given arguments and returns the exit code.
func Execute(arguments []string) int {
	appConfig, err := config.Load()
	if err != nil {
		return sharedcommands.PrintErrorAndGetExitCode(os.Stderr, err)
	}

	application, err := newApplicationFor(appConfig, arguments)
	if err != nil {
		return sharedcommands.PrintErrorAndGetExitCode(os.Stderr, err)
	}

	// Ctrl-C (SIGINT), SIGTERM and SIGHUP (the terminal closed) cancel the command's context, so phases end with
	// their cancelled error (exit 10) and clean up instead of the process dying mid-write (D1351). After the first
	// signal the default handling is back, so a second Ctrl-C still stops a command that does not answer.
	signalContext, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stopSignals()
	context.AfterFunc(signalContext, stopSignals)
	return RunAndClose(signalContext, application, arguments, os.Stdout, os.Stderr)
}

// RunWithApp runs the CLI against an already-built App and prints any error. It does not close the core,
// because tests call it many times on one App.
func RunWithApp(application *app.App, arguments []string, standardOutput io.Writer, errorOutput io.Writer) int {
	err := executeRootCommand(context.Background(), application, arguments, standardOutput, errorOutput)
	if err != nil {
		return sharedcommands.PrintErrorAndGetExitCode(errorOutput, err)
	}
	return sharederrors.ExitCodeSuccess
}

// RunAndClose runs one command, then closes the core once so no sidecar process is left behind. The core is closed
// with a fresh context, because the command's context may already be cancelled by Ctrl-C.
func RunAndClose(ctx context.Context, application *app.App, arguments []string, standardOutput io.Writer, errorOutput io.Writer) int {
	commandError := executeRootCommand(ctx, application, arguments, standardOutput, errorOutput)
	closeError := application.CoreAdapter.Close(context.WithoutCancel(ctx))
	err := errors.Join(commandError, closeError)
	if err != nil {
		return sharedcommands.PrintErrorAndGetExitCode(errorOutput, err)
	}
	return sharederrors.ExitCodeSuccess
}

// executeRootCommand builds the root command, wires the streams and runs it with the given context. A phase that the
// command leaves open, for example after Ctrl-C, gets its end in the event log here, for every command.
func executeRootCommand(ctx context.Context, application *app.App, arguments []string, standardOutput io.Writer, errorOutput io.Writer) error {
	heartbeatContext, stopHeartbeat := startInternalCommandHeartbeat(ctx, application, arguments, errorOutput)
	rootCommand := NewRootCommand(application) //nolint:contextcheck // Cobra passes ExecuteContext's context to RunE.
	rootCommand.SetArgs(arguments)
	rootCommand.SetOut(standardOutput)
	rootCommand.SetErr(errorOutput)
	err := rootCommand.ExecuteContext(heartbeatContext)
	stopHeartbeat()
	application.PhaseRuns.EndRun(ctx, err)
	cleanupMessage := application.FinalizeRun(err)
	if cleanupMessage != "" && !agentcommands.IsInteractiveLaunch(arguments) {
		_, _ = errorOutput.Write([]byte(cleanupMessage + "\n"))
	}
	return err
}

// startInternalCommandHeartbeat shows a heartbeat on stderr for a long internal command. The agent session, login
// and help show their own or wait for the user; a command that prints only JSON or files never gets a heartbeat
// line on stdout.
func startInternalCommandHeartbeat(ctx context.Context, application *app.App, arguments []string, errorOutput io.Writer) (context.Context, func()) {
	if len(arguments) == 0 || strings.HasPrefix(arguments[0], "-") || arguments[0] == "login" {
		return ctx, func() {}
	}
	return sharedcommands.StartCommandHeartbeat(ctx, application.CurrentTime, application.EventObserver, errorOutput)
}

// newApplicationFor builds the App. The interactive agent screen sends logs to a file instead of stderr, because a
// log line would draw over the screen (ADR 0009).
func newApplicationFor(appConfig types.Config, arguments []string) (*app.App, error) {
	if !agentcommands.IsInteractiveLaunch(arguments) {
		return app.NewApp(appConfig)
	}
	return app.NewAppWithLogWriter(appConfig, openSessionLogFile())
}

// openSessionLogFile opens the session log in the user's cache folder. When it cannot be opened, logs are dropped:
// stderr would corrupt the screen.
func openSessionLogFile() io.Writer {
	cacheFolder, err := os.UserCacheDir()
	if err != nil {
		return io.Discard
	}
	logFolder := filepath.Join(cacheFolder, "forge", "logs")
	if err := os.MkdirAll(logFolder, 0o700); err != nil {
		return io.Discard
	}
	logFile, err := os.OpenFile(filepath.Join(logFolder, "session.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return io.Discard
	}
	return logFile
}
