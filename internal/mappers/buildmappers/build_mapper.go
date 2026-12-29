package buildmappers

import (
	"fmt"

	"harness_cli/internal/dtos/builddtos"
	"harness_cli/internal/mappers/intakemappers"
	"harness_cli/internal/mappers/sharedmappers"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/sharedmodels"
)

// buildCostFormat prints dollars with two decimals: 0.4213 → "0.42".
const buildCostFormat = "%.2f"

// ToBuildDTO maps a build result to what `forge build` prints. Costs get two decimals, failures become
// "<assertion>: <message>", and every text has its control characters replaced by '?'. The spec hash stays whole;
// the text output shortens it.
func ToBuildDTO(result buildmodels.BuildResult) builddtos.BuildDTO {
	nodeDTOs := []builddtos.BuildNodeDTO{}
	for _, record := range result.Nodes {
		nodeDTOs = append(nodeDTOs, toBuildNodeDTO(record))
	}
	return builddtos.BuildDTO{
		Workflow:          buildPrintableText(result.Workflow),
		SpecHash:          buildPrintableText(result.SpecHash),
		Status:            result.Status,
		Nodes:             nodeDTOs,
		FailedNodeID:      buildPrintableText(result.FailedNodeID),
		TemplatedFiles:    result.TemplatedFiles,
		LLMFiles:          result.LLMFiles,
		TestFiles:         len(result.TestFiles),
		BuilderRuns:       result.BuilderRuns,
		CostUSD:           fmt.Sprintf(buildCostFormat, result.CostUSD),
		UnknownCostTokens: result.UnknownCostTokens,
		CostText:          buildCostText(result.CostUSD, result.UnknownCostTokens, result.CostQuality),
		CostIsEstimate:    result.CostIsEstimate,
		GateApproved:      result.GateApproved,
		Export:            toBuildExportDTO(result.Export),
		Secrets:           toBuildSecretDTO(result.Secrets),
		Warnings:          buildPrintableTexts(result.Warnings),
	}
}

// ToBuildToolDTO maps a build result to what the agent's run_build tool returns. notFinished says what is missing when
// the product was built but never ran, and is "" otherwise.
func ToBuildToolDTO(result buildmodels.BuildResult, notFinished string) builddtos.BuildToolDTO {
	toolDTO := builddtos.BuildToolDTO{
		NotFinished:  notFinished,
		TestStatus:   buildPrintableText(result.TestStatus),
		TestedFolder: buildPrintableText(result.TestedFolder),
		BuildDTO:     ToBuildDTO(result),
	}
	if result.Failure != nil {
		toolDTO.Failure = &builddtos.BuildFailureDTO{
			Cause:    buildPrintableText(result.Failure.Cause),
			NodeID:   buildPrintableText(result.Failure.NodeID),
			Evidence: buildPrintableText(result.Failure.Evidence),
			Fix:      buildPrintableText(result.Failure.Fix),
		}
	}
	return toolDTO
}

// toBuildSecretDTO maps the secret files the build wrote, with name lists that are never nil.
func toBuildSecretDTO(secretFiles buildmodels.SecretEnvFiles) builddtos.BuildSecretDTO {
	return builddtos.BuildSecretDTO{
		SecretNames:  buildPrintableTexts(secretFiles.SecretNames),
		MissingNames: buildPrintableTexts(secretFiles.MissingNames),
		EnvFile:      buildPrintableText(secretFiles.EnvFile),
		ExampleFile:  buildPrintableText(secretFiles.ExampleFile),
	}
}

// buildPrintableTexts cleans every text of a list and never returns nil.
func buildPrintableTexts(texts []string) []string {
	printable := []string{}
	for _, text := range texts {
		printable = append(printable, buildPrintableText(text))
	}
	return printable
}

// toBuildExportDTO maps the framework export, with a ported-nodes list that is never nil.
func toBuildExportDTO(export buildmodels.FrameworkExport) builddtos.BuildExportDTO {
	portedNodes := []string{}
	for _, nodeID := range export.PortedNodes {
		portedNodes = append(portedNodes, buildPrintableText(nodeID))
	}
	return builddtos.BuildExportDTO{
		Framework:    buildPrintableText(export.Framework),
		Exported:     export.Exported,
		Directory:    buildPrintableText(export.Directory),
		Files:        export.Files,
		Checked:      export.Checked,
		BuiltNotRun:  export.BuiltNotRun,
		NotRunReason: buildPrintableText(export.NotRunReason),
		PortedNodes:  portedNodes,
		TestedFolder: buildPrintableText(export.TestedFolder),
		TestStatus:   buildPrintableText(export.TestStatus),
	}
}

// toBuildNodeDTO maps one node's record, with a failures list that is never nil.
func toBuildNodeDTO(record buildmodels.NodeBuildRecord) builddtos.BuildNodeDTO {
	failureLines := []string{}
	for _, failure := range record.Failures {
		failureLines = append(failureLines, buildPrintableText(failure.Assertion+": "+failure.Message))
	}
	return builddtos.BuildNodeDTO{
		NodeID:            buildPrintableText(record.NodeID),
		Kind:              buildPrintableText(record.Kind),
		Action:            record.Action,
		BuilderRuns:       record.BuilderRuns,
		CostUSD:           fmt.Sprintf(buildCostFormat, record.CostUSD),
		UnknownCostTokens: record.UnknownCostTokens,
		CostText:          buildCostText(record.CostUSD, record.UnknownCostTokens, record.CostQuality),
		CostIsEstimate:    record.CostIsEstimate,
		L1Status:          string(record.L1Status),
		Failures:          failureLines,
	}
}

// buildCostText writes a build cost with its unknown part and its estimate mark.
func buildCostText(knownCostUSD float64, unknownCostTokens int, quality sharedmodels.CostQuality) string {
	return sharedmappers.CostText(sharedmappers.CostParts{KnownUSD: knownCostUSD, UnknownTokens: unknownCostTokens,
		HasUnknown: quality.HasUnknownCost, IsEstimate: quality.CostIsEstimate})
}

// buildPrintableText replaces every control character with '?', using the same rule as the intent output.
func buildPrintableText(text string) string {
	return intakemappers.IntentPrintableText(text)
}
