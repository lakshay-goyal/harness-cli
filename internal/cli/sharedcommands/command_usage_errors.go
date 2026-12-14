package sharedcommands

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/types"
)

// A usage mistake (a wrong number of arguments, an unknown flag or an unknown command) is bad input: exit 2, the
// same as the commands' own argument checks (D674, D1361, D1512, D1583). Cobra's built-in checks return plain errors,
// which would exit 1 ("internal"), so the root command turns them into ErrInvalidInput once, for every command.
const (
	usageArgumentsField  = "arguments"
	usageFlagsField      = "flags"
	unknownCommandFormat = "unknown command %q for %q"
)

// ReportUsageErrorsAsInvalidInput gives the root command and every command below it the exit-2 usage checks.
// Commands inherit the root's flag error function unless they set their own.
func ReportUsageErrorsAsInvalidInput(rootCommand *cobra.Command) {
	rootCommand.SetFlagErrorFunc(flagUsageError)
	rootCommand.Args = refuseUnknownCommand
	rootCommand.RunE = showRootHelp
	wrapArgumentChecks(rootCommand.Commands())
}

// wrapArgumentChecks wraps the Args check of each command, and of the commands below it.
func wrapArgumentChecks(commands []*cobra.Command) {
	for _, command := range commands {
		if command.Args != nil {
			command.Args = argumentsCheck{inner: command.Args}.validate
		}
		wrapArgumentChecks(command.Commands())
	}
}

// argumentsCheck is one command's own Args check.
type argumentsCheck struct {
	inner cobra.PositionalArgs
}

// validate runs the command's own check. A typed error comes back unchanged; a plain Cobra error becomes
// ErrInvalidInput (exit 2).
func (check argumentsCheck) validate(command *cobra.Command, arguments []string) error {
	err := check.inner(command, arguments)
	if err == nil {
		return nil
	}
	var exitCoder types.ExitCoder
	if errors.As(err, &exitCoder) {
		return err
	}
	return sharederrors.NewErrInvalidInput(usageArgumentsField, err.Error())
}

// flagUsageError turns a flag that cannot be parsed into ErrInvalidInput (exit 2).
func flagUsageError(command *cobra.Command, err error) error {
	return sharederrors.NewErrInvalidInput(usageFlagsField, err.Error())
}

// refuseUnknownCommand refuses `forge <word>` when <word> is no command.
func refuseUnknownCommand(command *cobra.Command, arguments []string) error {
	if len(arguments) == 0 {
		return nil
	}
	return sharederrors.NewErrInvalidInput(usageArgumentsField, fmt.Sprintf(unknownCommandFormat, arguments[0], command.CommandPath()))
}

// showRootHelp prints the help when `forge` runs without a command, as before.
func showRootHelp(command *cobra.Command, arguments []string) error {
	return command.Help()
}

// RequireNoCommandArguments refuses positional arguments with exit 2. Commands that take no argument share it.
func RequireNoCommandArguments(command *cobra.Command, arguments []string) error {
	if len(arguments) == 0 {
		return nil
	}
	return sharederrors.NewErrInvalidInput(usageArgumentsField, "forge "+command.Name()+" takes no arguments")
}

// RequireOneRunID needs exactly one run id, with exit 2 otherwise (logs, approve, reject).
func RequireOneRunID(command *cobra.Command, arguments []string) error {
	if len(arguments) == 1 {
		return nil
	}
	return sharederrors.NewErrInvalidInput("run_id", "forge "+command.Name()+" takes exactly one run id")
}

// CommandFlagError turns a flag Cobra cannot parse (an unknown flag, --limit abc) into ErrInvalidInput (exit 2).
// The root sets flagUsageError for every command; commands built alone (in their own tests) set this one.
func CommandFlagError(command *cobra.Command, err error) error {
	return sharederrors.NewErrInvalidInput(usageFlagsField, err.Error())
}
