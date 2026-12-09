package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"harness_cli/internal/apperrors"
	"harness_cli/internal/dtos"
	"harness_cli/internal/mappers"
	"harness_cli/internal/models"
	"harness_cli/internal/requests"
	"harness_cli/internal/services"
)

// verifyShortSpecHashLength is how much of the spec hash the verdict line shows.
const verifyShortSpecHashLength = 12

// newVerifyCommand builds `forge verify`.
func newVerifyCommand(verifyService services.VerifyService) *cobra.Command {
	var topLayer, nodeID string
	var samples int
	var full bool
	var printAsJSON bool

	verifyCommand := &cobra.Command{
		Use:   "verify",
		Short: "Run the verification ladder L0 to L4 and save the report",
		Args:  cobra.NoArgs,
		RunE: func(command *cobra.Command, arguments []string) error {
			// 1. Read the flags into a request and check its shape.
			request := requests.VerifyRequest{TopLayer: topLayer, NodeID: nodeID, K: samples, Full: full}
			if err := request.Validate(); err != nil {
				return err
			}

			// 2. Call the service once. A failing verdict comes back together with its report.
			outcome, err := verifyService.RunVerification(command.Context(), request)
			if outcome.Report == nil {
				return err
			}

			// 3. Map to a DTO and print it first, then return the error so its line comes last.
			reportDTO := mappers.ToVerifyReportDTO(outcome.Report, outcome.ReportPath, outcome.HTMLReportPath, outcome.GateRecorded)
			if printError := printVerifyReport(command.OutOrStdout(), reportDTO, printAsJSON); printError != nil {
				return printError
			}
			return err
		},
	}

	verifyCommand.Flags().StringVar(&topLayer, "layer", "", "run the ladder up to this layer: L0, L1, L2, L3 or L4 (default L4)")
	verifyCommand.Flags().StringVar(&nodeID, "node", "", "verify one node (layers L0 and L1 only)")
	verifyCommand.Flags().IntVar(&samples, "k", 0, "samples per llm eval case, 0 to 20 (0 = the node's verify.k)")
	verifyCommand.Flags().BoolVar(&full, "full", false, "never take the L0-only fast path")
	verifyCommand.Flags().BoolVar(&printAsJSON, "json", false, "print the report as JSON")
	verifyCommand.SetFlagErrorFunc(verifyFlagError)
	return verifyCommand
}

// verifyFlagError turns a flag that cannot be parsed (for example --k abc) into ErrInvalidInput (exit 2).
// Cobra's message names the flag.
func verifyFlagError(command *cobra.Command, err error) error {
	return apperrors.NewErrInvalidInput(verifyFlagErrorField(err.Error()), err.Error())
}

// verifyFlagErrorField is the request field a flag error is about (layer, node, k), else "flags".
func verifyFlagErrorField(flagErrorText string) string {
	for _, fieldName := range []string{"layer", "node", "k"} {
		if strings.Contains(flagErrorText, "--"+fieldName+" ") || strings.Contains(flagErrorText, "--"+fieldName+"=") {
			return fieldName
		}
	}
	return "flags"
}

// printVerifyReport prints the DTO as indented JSON or as the §4.7 text.
func printVerifyReport(output io.Writer, reportDTO dtos.VerifyReportDTO, printAsJSON bool) error {
	if printAsJSON {
		data, err := json.MarshalIndent(reportDTO, "", "  ")
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(output, "%s\n", data)
		return err
	}
	printVerifyText(output, reportDTO)
	return nil
}

// printVerifyText prints the verdict line, one line per layer, the problems, the notes, the paths and the gate.
func printVerifyText(output io.Writer, reportDTO dtos.VerifyReportDTO) {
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
	fmt.Fprintf(output, "gate %s: %s\n", models.GateVerifyThresholds, verifyGateText(reportDTO.GateRecorded))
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
		return string(models.GateDecisionApproved)
	}
	return "not recorded"
}
