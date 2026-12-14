package verifycommands

import (
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/cli/sharedcommands"
	"harness_cli/internal/dtos/verifydtos"
	"harness_cli/internal/mappers/verifymappers"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/verify"
	"harness_cli/internal/types"
)

// verifyShortSpecHashLength is how much of the spec hash the verdict line shows.
const verifyShortSpecHashLength = 12

// Fixed texts of the fix loop flag and lines (S62 R25–R27).
const (
	verifyFixBudgetFlag           = "fix-budget"
	verifyFixLoopUnavailableText  = "the fix loop is not available in this build"
	verifyFixLoopLineFormat       = "fix loop: %d of %d tries used, %d of %d tokens\n"
	verifyBlockedReportLineFormat = "blocked report: %s\n"
)

// NewVerifyCommand builds `forge verify` without the fix loop: it behaves as S54 wrote it.
func NewVerifyCommand(verifyService types.VerifyService) *cobra.Command {
	return NewVerifyCommandWithFixLoop(verifyService, nil)
}

// NewVerifyCommandWithFixLoop builds `forge verify`. With a fix loop, a failing run is handed to the builder for
// repair within the fix budget; with a nil fix loop it runs the ladder once, as S54 does.
func NewVerifyCommandWithFixLoop(verifyService types.VerifyService, fixLoopService types.FixLoopService) *cobra.Command {
	var topLayer, nodeID string
	var samples, fixBudget int
	var full bool
	var printAsJSON bool

	verifyCommand := &cobra.Command{
		Use:   "verify",
		Short: "Run the verification ladder L0 to L4 and save the report",
		Args:  cobra.NoArgs,
		RunE: func(command *cobra.Command, arguments []string) error {
			// 1. Read the flags into a request and check its shape, the fix budget included.
			maxTries, err := verifyFixTriesFromFlag(command, fixBudget)
			if err != nil {
				return err
			}
			request := types.FixLoopRequest{
				Verify:   requests.VerifyRequest{TopLayer: topLayer, NodeID: nodeID, K: samples, Full: full},
				MaxTries: maxTries,
			}
			if err := verify.ValidateFixLoopRequest(request); err != nil {
				return err
			}

			// 2. Without a fix loop, run the ladder once (a fix budget above 0 cannot be honoured).
			if fixLoopService == nil {
				return runVerifyOnce(command, verifyService, request, printAsJSON)
			}

			// 3. With a fix loop, call it once, then print the last report and the fix lines.
			return runVerifyWithFixLoop(command, fixLoopService, request, printAsJSON)
		},
	}

	verifyCommand.Flags().StringVar(&topLayer, "layer", "", "run the ladder up to this layer: L0, L1, L2, L3 or L4 (default L4)")
	verifyCommand.Flags().StringVar(&nodeID, "node", "", "verify one node (layers L0 and L1 only)")
	verifyCommand.Flags().IntVar(&samples, "k", 0, "samples per llm eval case, 0 to 20 (0 = the node's verify.k)")
	verifyCommand.Flags().BoolVar(&full, "full", false, "never take the L0-only fast path")
	verifyCommand.Flags().BoolVar(&printAsJSON, "json", false, "print the report as JSON")
	verifyCommand.Flags().IntVar(&fixBudget, verifyFixBudgetFlag, 0, "fix tries the builder gets when verify fails, 0 to 10 (default FORGE_FIX_MAX_TRIES)")
	verifyCommand.SetFlagErrorFunc(verifyFlagError)
	return verifyCommand
}

// verifyFixTriesFromFlag is the --fix-budget value, or UseConfiguredFixTries when the flag was not given.
// A given value is checked here with the service's one range rule, because -1 would otherwise read as
// "use the configured tries".
func verifyFixTriesFromFlag(command *cobra.Command, fixBudget int) (int, error) {
	if !command.Flags().Changed(verifyFixBudgetFlag) {
		return verify.UseConfiguredFixTries, nil
	}
	if err := verify.ValidateFixTries(fixBudget); err != nil {
		return 0, err
	}
	return fixBudget, nil
}

// runVerifyOnce is S54's flow: one RunVerification call, the report printed first, then the error returned.
// A fix budget above 0 is refused first, because this build has no fix loop (R27).
func runVerifyOnce(command *cobra.Command, verifyService types.VerifyService, request types.FixLoopRequest, printAsJSON bool) error {
	if request.MaxTries > 0 {
		return sharederrors.NewErrInvalidInput(verifyFixBudgetFlag, verifyFixLoopUnavailableText)
	}
	outcome, err := verifyService.RunVerification(command.Context(), request.Verify)
	if outcome.Report == nil {
		return err
	}
	if printError := printVerifyOutcome(command.OutOrStdout(), outcome, printAsJSON); printError != nil {
		return printError
	}
	return err
}

// runVerifyWithFixLoop calls the fix loop once, prints S54's report of the last run and then, in text mode, the fix
// lines (R26). The loop's error is returned last, so cli.Execute prints it once.
func runVerifyWithFixLoop(command *cobra.Command, fixLoopService types.FixLoopService, request types.FixLoopRequest, printAsJSON bool) error {
	outcome, err := fixLoopService.RunFixLoop(command.Context(), request)
	if outcome.Verify.Report == nil {
		return err
	}
	if printError := printVerifyOutcome(command.OutOrStdout(), outcome.Verify, printAsJSON); printError != nil {
		return printError
	}
	if !printAsJSON {
		printVerifyFixLines(command.OutOrStdout(), outcome)
	}
	return err
}

// printVerifyOutcome maps one verify run to its DTO and prints it as text or JSON.
func printVerifyOutcome(output io.Writer, outcome types.VerifyOutcome, printAsJSON bool) error {
	reportDTO := verifymappers.ToVerifyReportDTO(outcome.Report, outcome.ReportPath, outcome.HTMLReportPath, outcome.GateRecorded)
	return printVerifyReport(output, reportDTO, printAsJSON)
}

// printVerifyFixLines prints the fix loop line when at least one try ran, and the blocked report path when one was saved.
func printVerifyFixLines(output io.Writer, outcome types.FixLoopOutcome) {
	if outcome.TriesUsed > 0 {
		fmt.Fprintf(output, verifyFixLoopLineFormat, outcome.TriesUsed, outcome.MaxTries, outcome.TokensUsed, outcome.TokenBudget)
	}
	if outcome.BlockedReportPath != "" {
		fmt.Fprintf(output, verifyBlockedReportLineFormat, outcome.BlockedReportPath)
	}
}

// verifyFlagError turns a flag that cannot be parsed (for example --k abc) into ErrInvalidInput (exit 2).
// Cobra's message names the flag.
func verifyFlagError(command *cobra.Command, err error) error {
	return sharederrors.NewErrInvalidInput(verifyFlagErrorField(err.Error()), err.Error())
}

// verifyFlagErrorField is the request field a flag error is about (layer, node, k, fix-budget), else "flags".
func verifyFlagErrorField(flagErrorText string) string {
	for _, fieldName := range []string{"layer", "node", "k", verifyFixBudgetFlag} {
		flagName := "--" + fieldName
		// pflag quotes the flag name in its message: invalid argument "abc" for "--k" flag.
		if strings.Contains(flagErrorText, flagName+" ") || strings.Contains(flagErrorText, flagName+"=") || strings.Contains(flagErrorText, `"`+flagName+`"`) {
			return fieldName
		}
	}
	return "flags"
}

// printVerifyReport prints the DTO as indented JSON or as the §4.7 text.
func printVerifyReport(output io.Writer, reportDTO verifydtos.VerifyReportDTO, printAsJSON bool) error {
	if printAsJSON {
		return sharedcommands.PrintIndentedJSON(output, reportDTO)
	}
	printVerifyText(output, reportDTO)
	return nil
}

// printVerifyText prints the verdict line, one line per layer, the problems, the notes, the paths and the gate.
func printVerifyText(output io.Writer, reportDTO verifydtos.VerifyReportDTO) {
	fmt.Fprintf(output, "verdict: %s (%s, spec %s)\n", reportDTO.Verdict, reportDTO.Workflow, verifyShortSpecHash(reportDTO.SpecHash))
	for _, layer := range reportDTO.Layers {
		fmt.Fprintf(output, "  %s  %s  %s  %s\n", layer.Layer, layer.Status, verifyMandatoryText(layer.Mandatory), layer.Summary)
	}
	if len(reportDTO.Problems) > 0 {
		fmt.Fprintln(output, "problems:")
		for _, problem := range reportDTO.Problems {
			fmt.Fprintf(output, "  %s %s %s: %s\n", problem.Layer, problem.Subject, problem.Assertion, problem.Message)
		}
	}
	if len(reportDTO.Notes) > 0 {
		fmt.Fprintln(output, "notes:")
		for _, note := range reportDTO.Notes {
			fmt.Fprintf(output, "  %s\n", note)
		}
	}
	fmt.Fprintf(output, "report: %s\n", reportDTO.ReportPath)
	if reportDTO.HTMLReportPath != "" {
		fmt.Fprintf(output, "html:   %s\n", reportDTO.HTMLReportPath)
	}
	fmt.Fprintf(output, "gate %s: %s\n", sharedmodels.GateVerifyThresholds, verifyGateText(reportDTO.GateRecorded))
}

// verifyShortSpecHash is the first 12 characters of the spec hash.
func verifyShortSpecHash(specHash string) string {
	if len(specHash) > verifyShortSpecHashLength {
		return specHash[:verifyShortSpecHashLength]
	}
	return specHash
}

// verifyMandatoryText is "mandatory" or "optional".
func verifyMandatoryText(mandatory bool) string {
	if mandatory {
		return "mandatory"
	}
	return "optional"
}

// verifyGateText is "approved" or "not recorded".
func verifyGateText(gateRecorded bool) string {
	if gateRecorded {
		return string(sharedmodels.GateDecisionApproved)
	}
	return "not recorded"
}
