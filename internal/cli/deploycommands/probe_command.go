package deploycommands

import (
	"errors"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"harness_cli/internal/apperrors/deployerrors"
	"harness_cli/internal/cli/sharedcommands"
	"harness_cli/internal/dtos/deploydtos"
	"harness_cli/internal/mappers/deploymappers"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/deploy"
)

// probeRecordFolder is the folder under FORGE_DIR where the probe service saves probes/<run-id>.json (S77 §4.7).
// The source of truth is repositories.LiveProbePath; a command test keeps the two equal.
const probeRecordFolder = "probes"

// NewProbeCommand returns "forge probe". It makes one call: ProbeLive.
func NewProbeCommand(liveProbeService deploy.LiveProbeService) *cobra.Command {
	var nodeIDs []string
	var printAsJSON bool

	probeCommand := &cobra.Command{
		Use:   "probe",
		Short: "Make the workflow's read calls with your credentials to confirm auth and scopes; never writes",
		Args:  sharedcommands.RequireNoCommandArguments,
		RunE: func(command *cobra.Command, arguments []string) error {
			// 1. Read the flags into a request and check its shape.
			request := requests.ProbeRequest{NodeIDs: nodeIDs, Trigger: deploymodels.LiveProbeTriggerManual}
			if err := request.Validate(); err != nil {
				return err
			}

			// 2. Call the service once.
			record, err := liveProbeService.ProbeLive(command.Context(), request)

			// 3. Only a probe that ran but did not pass has a result to print before its error (exit 6).
			if err != nil && !probeRanButDidNotPass(record, err) {
				return err
			}

			// 4. Map to a DTO and print it as JSON or as text.
			probeDTO := deploymappers.ToLiveProbeDTO(record, ProbeRecordPath(record.RunID))
			if printAsJSON {
				if printError := sharedcommands.PrintIndentedJSON(command.OutOrStdout(), probeDTO); printError != nil {
					return printError
				}
				return err
			}
			printLiveProbeText(command.OutOrStdout(), probeDTO)
			return err
		},
	}

	probeCommand.Flags().StringSliceVar(&nodeIDs, "node", nil, "probe only this read node (repeatable)")
	probeCommand.Flags().BoolVar(&printAsJSON, "json", false, "print the probe result as JSON")
	probeCommand.SetFlagErrorFunc(sharedcommands.CommandFlagError)
	return probeCommand
}

// ProbeRecordPath is where the probe of one run is saved, relative to FORGE_DIR.
func ProbeRecordPath(runID string) string {
	return probeRecordFolder + "/" + runID + ".json"
}

// probeRanButDidNotPass reports whether the error is ErrLiveProbeFailed and a record came back with it.
func probeRanButDidNotPass(record *deploymodels.LiveProbeRecord, err error) bool {
	var probeFailedError *deployerrors.ErrLiveProbeFailed
	return record != nil && errors.As(err, &probeFailedError)
}

// printLiveProbeText prints the §4.10 block: a header, one line per node, and where the record is.
func printLiveProbeText(output io.Writer, probeDTO deploydtos.LiveProbeDTO) {
	fmt.Fprintf(output, "Live read probe %s: %s (%s)\n", sharedcommands.StatusPrintableText(probeDTO.RunID), sharedcommands.StatusPrintableText(probeDTO.Status), liveProbeSummaryText(probeDTO))
	for _, node := range probeDTO.Nodes {
		fmt.Fprintf(output, "  %s  %s.%s  %s", sharedcommands.StatusPrintableText(node.NodeID), sharedcommands.StatusPrintableText(node.Connector), sharedcommands.StatusPrintableText(node.Operation), sharedcommands.StatusPrintableText(node.Status))
		if node.ErrorCode != "" {
			fmt.Fprintf(output, "  %s", sharedcommands.StatusPrintableText(node.ErrorCode))
		}
		if node.HTTPStatus != 0 {
			fmt.Fprintf(output, " %d", node.HTTPStatus)
		}
		fmt.Fprintf(output, "  %dms\n", node.LatencyMS)
	}
	fmt.Fprintf(output, "Nothing was written. Record: %s\n", sharedcommands.StatusPrintableText(probeDTO.RecordPath))
}

// liveProbeSummaryText is the header's parenthesis: "<n ok> of <n> read nodes ok", or "no read node to probe".
func liveProbeSummaryText(probeDTO deploydtos.LiveProbeDTO) string {
	if probeDTO.Status == deploymodels.LiveProbeStatusNoReadNodes {
		return "no read node to probe"
	}
	okCount := 0
	for _, node := range probeDTO.Nodes {
		if node.Status == deploymodels.LiveProbeNodeOK {
			okCount++
		}
	}
	return fmt.Sprintf("%d of %d read nodes ok", okCount, len(probeDTO.Nodes))
}
