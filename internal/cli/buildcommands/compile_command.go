package buildcommands

import (
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/cli/sharedcommands"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/types"
)

// compileCheckedMainFile is the file the compile check loads, named in the summary.
const compileCheckedMainFile = "src/main.ts"

// compilePythonCheckedMainFile is the file the load check of a python, crewai or langgraph project runs.
const compilePythonCheckedMainFile = "main.py"

// NewCompileCommand builds `forge compile [--target <name>] [--out <dir>]`.
func NewCompileCommand(compileService types.CompileService) *cobra.Command {
	var targetName string
	var outDirectory string

	compileCommand := &cobra.Command{
		Use:   "compile",
		Short: "Compile spec.yaml into a runnable project and check that it loads",
		Args:  requireNoCompileArguments,
		RunE: func(command *cobra.Command, arguments []string) error {
			// 1. Call the service with the flags as given (it checks them).
			result, err := compileService.Compile(command.Context(), targetName, outDirectory)
			if err != nil {
				return err
			}

			// 2. Print the summary.
			printCompileSummary(command.OutOrStdout(), result)
			return nil
		},
	}

	compileCommand.Flags().StringVar(&targetName, "target", buildmodels.CompileTargetTypeScript, "the compile target")
	compileCommand.Flags().StringVar(&outDirectory, "out", "", "the folder to write into (default: the project folder; exports/<target> for python, crewai and langgraph)")
	return compileCommand
}

// requireNoCompileArguments refuses positional arguments: the target and folder are flags.
func requireNoCompileArguments(command *cobra.Command, arguments []string) error {
	if len(arguments) == 0 {
		return nil
	}
	return sharederrors.NewErrInvalidInput("arguments", "forge compile takes no arguments (use --target and --out)")
}

// printCompileSummary prints the three-line summary of a compile (S34 §4.10). The spec has no compile DTO
// (Q02): the result holds only names, counts and paths, so it is printed as it is.
func printCompileSummary(output io.Writer, result buildmodels.CompileResult) {
	fmt.Fprintf(output, "Compiled spec %s to %s in %s\n", result.SpecID, result.Target, result.OutDirectory)
	fmt.Fprintf(output, "  files:  %d (templated %d, LLM-owned %d, kept %d)\n", len(result.Files), result.TemplatedFiles, result.LLMFiles, len(result.KeptFiles))
	if result.BuiltNotRun {
		fmt.Fprintf(output, "  check:  built, not run: %s (%d nodes), but it cannot run yet: %s\n",
			compileLoaderText(result), result.NodeCount, sharedcommands.StatusPrintableText(result.NotRunReason))
		return
	}
	if result.Checked && intake.IsPythonFamilyFramework(result.Target) {
		fmt.Fprintf(output, "  check:  python loaded %s (%d nodes)\n", compilePythonCheckedMainFile, result.NodeCount)
		return
	}
	if result.Checked {
		fmt.Fprintf(output, "  check:  %s (%d nodes)\n", compileLoaderText(result), result.NodeCount)
		return
	}
	if result.Target == "agent-sdk" {
		fmt.Fprintln(output, "  check:  not run (the agent-sdk target does not check this project's shape)")
		return
	}
	fmt.Fprintf(output, "  check:  not run (the %s target has no node check)\n", result.Target)
}

// compileLoaderText names what the load check loaded: python main.py for a Python product, else node src/main.ts.
func compileLoaderText(result buildmodels.CompileResult) string {
	if intake.IsPythonFamilyFramework(result.Target) {
		return "python loaded " + compilePythonCheckedMainFile
	}
	if result.NodeVersion != "" {
		return "node " + result.NodeVersion + " loaded " + compileCheckedMainFile
	}
	return "node loaded " + compileCheckedMainFile
}
