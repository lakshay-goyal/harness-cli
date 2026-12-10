package designmappers

import (
	"fmt"
	"strings"
	"time"

	"harness_cli/internal/dtos/designdtos"
	"harness_cli/internal/models/designmodels"
)

// Fixed texts of the data-handling section.
const (
	dataHandlingRecordedPath       = ".forge/data_handling.json"
	dataHandlingStaysLocalHeadline = "no data leaves this machine"
	dataHandlingUndeclaredSuffix   = " · UNDECLARED: "
	dataCategoryModelProviderText  = "model provider"
	dataCategoryTargetText         = "target"
	dataCategoryConnectorText      = "connector"
	dataCategoryDeclaredText       = "declared"
)

// ToDataHandlingDTO turns one variant's summary into the DTO. Text that comes from the spec has control characters replaced.
func ToDataHandlingDTO(letter string, style string, summary designmodels.DataHandlingSummary) designdtos.DataHandlingDTO {
	dto := designdtos.DataHandlingDTO{
		Variant:           letter,
		Style:             style,
		StaysLocal:        summary.StaysLocal,
		Headline:          dataHandlingHeadline(summary),
		Flows:             []designdtos.DataFlowDTO{},
		UndeclaredNodeIDs: printableTexts(summary.UndeclaredNodeIDs),
	}
	for _, flow := range summary.Flows {
		dto.Flows = append(dto.Flows, toDataFlowDTO(flow))
	}
	return dto
}

// ToDataHandlingRecordDTO turns a saved record into the DTO, adding the full spec hash and the UTC record time.
func ToDataHandlingRecordDTO(record designmodels.DataHandlingRecord) designdtos.DataHandlingDTO {
	dto := ToDataHandlingDTO(record.Variant, record.Style, record.Summary)
	dto.SpecHash = record.SpecHash
	dto.RecordedAt = record.RecordedAt.UTC().Format(time.RFC3339)
	return dto
}

// ToDisclosedDesignResultDTO adds the data handling of every variant to the S38 result.
func ToDisclosedDesignResultDTO(outcome designmodels.DisclosedDesignOutcome) designdtos.DisclosedDesignResultDTO {
	resultDTO := designdtos.DisclosedDesignResultDTO{
		DesignResultDTO: ToDesignResultDTO(outcome.DesignOutcome),
		DataHandling:    []designdtos.DataHandlingDTO{},
	}
	for _, variantDataHandling := range outcome.DataHandling {
		resultDTO.DataHandling = append(resultDTO.DataHandling,
			ToDataHandlingDTO(variantDataHandling.Letter, variantDataHandling.Style, variantDataHandling.Summary))
	}
	if outcome.DesignOutcome.Picked != "" {
		resultDTO.RecordedPath = dataHandlingRecordedPath
	}
	return resultDTO
}

// ToDisclosedPickResultDTO is what `forge design pick` prints: the S38 pick line plus the recorded data handling.
func ToDisclosedPickResultDTO(record designmodels.DataHandlingRecord) designdtos.DisclosedPickResultDTO {
	return designdtos.DisclosedPickResultDTO{
		PickResultDTO: ToPickResultDTO(record.Variant),
		DataHandling:  ToDataHandlingRecordDTO(record),
		RecordedPath:  dataHandlingRecordedPath,
	}
}

// toDataFlowDTO turns one flow into the DTO.
func toDataFlowDTO(flow designmodels.DataFlow) designdtos.DataFlowDTO {
	return designdtos.DataFlowDTO{
		NodeID:       specPrintableText(flow.NodeID),
		NodeKind:     specPrintableText(flow.NodeKind),
		Category:     flow.Category,
		CategoryText: dataCategoryText(flow),
		Hosts:        printableTexts(flow.Hosts),
		Fields:       printableTexts(flow.Fields),
		Declared:     flow.Declared,
	}
}

// dataCategoryText names where the data goes: "model provider", "target via x-api", "connector x-api", "declared".
func dataCategoryText(flow designmodels.DataFlow) string {
	connector := specPrintableText(flow.Uses)
	switch flow.Category {
	case designmodels.DataDestinationModelProvider:
		return dataCategoryModelProviderText
	case designmodels.DataDestinationTarget:
		if connector == "" {
			return dataCategoryTargetText
		}
		return dataCategoryTargetText + " via " + connector
	case designmodels.DataDestinationConnector:
		return strings.TrimSpace(dataCategoryConnectorText + " " + connector)
	}
	return dataCategoryDeclaredText
}

// dataHandlingHeadline is the one-line answer: nothing leaves, or how many nodes send data out and which are undeclared.
func dataHandlingHeadline(summary designmodels.DataHandlingSummary) string {
	if len(summary.Flows) == 0 {
		return dataHandlingStaysLocalHeadline
	}
	headline := fmt.Sprintf("%d nodes send data out", len(summary.Flows))
	if len(summary.Flows) == 1 {
		headline = "1 node sends data out"
	}
	if len(summary.UndeclaredNodeIDs) > 0 {
		headline += dataHandlingUndeclaredSuffix + strings.Join(printableTexts(summary.UndeclaredNodeIDs), ", ")
	}
	return headline
}

// printableTexts replaces control characters in every text and never returns nil.
func printableTexts(texts []string) []string {
	printable := make([]string, 0, len(texts))
	for _, text := range texts {
		printable = append(printable, specPrintableText(text))
	}
	return printable
}
