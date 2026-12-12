package design

import (
	"errors"
	"io/fs"
	"log/slog"
	"sort"
	"strings"
	"time"

	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/services/lintrules"
)

// The reasons a node sends data off the machine. The first four are the words of lint rule L0-09.
const (
	dataReasonLlmNode          = "it is an llm node"
	dataReasonAgentNode        = "it is an agent node"
	dataReasonExternalWrite    = "it makes an external write"
	dataReasonConnector        = "it calls a connector"
	dataReasonDeclaredEgress   = "it declares data_egress"
	dataHandlingProjectSpecRef = designmodels.DefaultSpecPath
)

// DataHandlingSummaryService builds and records data-handling summaries.
type DataHandlingSummaryService interface {
	// SummarizeSpec says which nodes send data off the machine. It is pure (R07).
	SummarizeSpec(spec *designmodels.WorkflowSpec) designmodels.DataHandlingSummary
	// DescribeVariant builds the record of one saved variant. It writes nothing (R08, R09).
	DescribeVariant(letter string) (designmodels.DataHandlingRecord, error)
	// SaveRecord writes data_handling.json.
	SaveRecord(record designmodels.DataHandlingRecord) error
	// FindRecorded returns the record when it matches the current spec.yaml (R17).
	FindRecorded() (designmodels.DataHandlingRecord, error)
	// FindPreviousRecord returns the record on disk before a new pick. A missing or corrupt file is "no previous record".
	FindPreviousRecord() (previous designmodels.DataHandlingRecord, existed bool, err error)
	// RestorePreviousRecord puts the previous record back, or deletes data_handling.json when there was none.
	RestorePreviousRecord(previous designmodels.DataHandlingRecord, existed bool) error
}

// DataHandlingSummaryServiceDependencies lists everything the summary service needs.
type DataHandlingSummaryServiceDependencies struct {
	SpecRepository         designrepositories.SpecRepository
	SpecService            SpecService
	VariantRepository      designrepositories.VariantRepository
	DataHandlingRepository designrepositories.DataHandlingRepository
	Logger                 *slog.Logger
	Clock                  func() time.Time
}

type dataHandlingSummaryService struct {
	specRepository         designrepositories.SpecRepository
	specService            SpecService
	variantRepository      designrepositories.VariantRepository
	dataHandlingRepository designrepositories.DataHandlingRepository
	logger                 *slog.Logger
	clock                  func() time.Time
}

// NewDataHandlingSummaryService is the factory for DataHandlingSummaryService.
func NewDataHandlingSummaryService(dependencies DataHandlingSummaryServiceDependencies) DataHandlingSummaryService {
	return &dataHandlingSummaryService{
		specRepository:         dependencies.SpecRepository,
		specService:            dependencies.SpecService,
		variantRepository:      dependencies.VariantRepository,
		dataHandlingRepository: dependencies.DataHandlingRepository,
		logger:                 dependencies.Logger,
		clock:                  dependencies.Clock,
	}
}

// SummarizeSpec lists every node that sends data off the machine, in spec node order.
func (service *dataHandlingSummaryService) SummarizeSpec(spec *designmodels.WorkflowSpec) designmodels.DataHandlingSummary {
	summary := designmodels.DataHandlingSummary{
		Flows:             []designmodels.DataFlow{},
		UndeclaredNodeIDs: []string{},
		Hosts:             []string{},
	}
	if spec == nil {
		summary.StaysLocal = true
		return summary
	}
	for _, node := range spec.Nodes {
		flow, sendsData := buildDataFlow(node)
		if !sendsData {
			continue
		}
		summary.Flows = append(summary.Flows, flow)
		if !flow.Declared {
			summary.UndeclaredNodeIDs = append(summary.UndeclaredNodeIDs, flow.NodeID)
		}
	}
	summary.Hosts = allDataHosts(summary.Flows)
	summary.StaysLocal = len(summary.Flows) == 0
	return summary
}

// DescribeVariant is the feature "describe what one saved variant does with the user's data".
func (service *dataHandlingSummaryService) DescribeVariant(letter string) (designmodels.DataHandlingRecord, error) {
	// 1. Load the variant record (variant.json).
	variantRecord, err := service.variantRepository.FindVariantRecord(letter)
	if err != nil {
		return designmodels.DataHandlingRecord{}, service.variantLoadError(letter, variantRecordFileNameForErrors, err)
	}
	// 2. Load the variant spec (spec.yaml of the variant).
	spec, err := service.loadVariantSpec(letter)
	if err != nil {
		return designmodels.DataHandlingRecord{}, err
	}
	// 3. Check that the spec still has the hash that was recorded for it.
	specHash, err := service.guardVariantSpecUnchanged(letter, variantRecord, spec)
	if err != nil {
		return designmodels.DataHandlingRecord{}, err
	}
	// 4. Build the summary and the record. Nothing is written.
	record := designmodels.DataHandlingRecord{
		SchemaVersion: designmodels.CurrentDataHandlingSchemaVersion,
		Variant:       variantRecord.Letter,
		Style:         variantRecord.Style,
		SpecHash:      specHash,
		RecordedAt:    service.clock(),
		Summary:       service.SummarizeSpec(spec),
	}
	service.logger.Debug("variant described for data handling", "letter", letter, "spec_hash", specHash,
		"flows", len(record.Summary.Flows), "undeclared", len(record.Summary.UndeclaredNodeIDs))
	return record, nil
}

// SaveRecord writes data_handling.json. A failed write is ErrSavingDataHandling.
func (service *dataHandlingSummaryService) SaveRecord(record designmodels.DataHandlingRecord) error {
	if err := service.dataHandlingRepository.SaveDataHandling(&record); err != nil {
		service.logger.Error("saving the data handling record failed", "letter", record.Variant)
		return designerrors.NewErrSavingDataHandling(err)
	}
	return nil
}

// FindRecorded is the feature "show the data handling recorded for the picked spec".
func (service *dataHandlingSummaryService) FindRecorded() (designmodels.DataHandlingRecord, error) {
	// 1. Load the record. Missing is "not recorded", a corrupt file keeps its own error.
	record, err := service.loadRecordedRecord()
	if err != nil {
		return designmodels.DataHandlingRecord{}, err
	}
	// 2. Load spec.yaml and hash it. A missing spec also means "not recorded".
	currentHash, err := service.hashProjectSpec()
	if err != nil {
		return designmodels.DataHandlingRecord{}, err
	}
	// 3. The record counts only for the spec it was made for.
	if err := guardRecordMatchesSpec(record, currentHash); err != nil {
		return designmodels.DataHandlingRecord{}, err
	}
	return *record, nil
}

// FindPreviousRecord loads the record that a new pick may replace.
func (service *dataHandlingSummaryService) FindPreviousRecord() (designmodels.DataHandlingRecord, bool, error) {
	record, err := service.dataHandlingRepository.FindDataHandling()
	if err == nil {
		return *record, true, nil
	}
	var corruptError *designerrors.ErrDataHandlingFileCorrupt
	if errors.Is(err, fs.ErrNotExist) || errors.As(err, &corruptError) {
		return designmodels.DataHandlingRecord{}, false, nil
	}
	return designmodels.DataHandlingRecord{}, false, designerrors.NewErrLoadingDataHandling(err)
}

// RestorePreviousRecord puts the old record back, or removes the new one when there was no old one.
func (service *dataHandlingSummaryService) RestorePreviousRecord(previous designmodels.DataHandlingRecord, existed bool) error {
	if existed {
		return service.SaveRecord(previous)
	}
	return service.dataHandlingRepository.DeleteDataHandling()
}

// ---------------------------------------------------------------------------
// Plumbing of DescribeVariant, in the order it is called.

// variantRecordFileNameForErrors is the variant file name shown in variant load errors.
const variantRecordFileNameForErrors = "variant.json"

// variantLoadError copies the S38 mapping of variant file errors (keep it in step with S38). It maps a repository error: missing is not found, corrupt stays, anything else is a load failure.
func (service *dataHandlingSummaryService) variantLoadError(letter string, fileName string, err error) error {
	path := service.variantRepository.VariantFilePath(letter, fileName)
	if errors.Is(err, fs.ErrNotExist) {
		return designerrors.NewErrVariantNotFound(letter, path)
	}
	var corruptError *designerrors.ErrVariantFileCorrupt
	if errors.As(err, &corruptError) {
		return err
	}
	service.logger.Error("reading a variant file failed", "letter", letter)
	return designerrors.NewErrLoadingVariant(letter, path, err)
}

// loadVariantSpec copies the S38 loader (keep it in step with S38). It loads variants/<x>/spec.yaml: missing is not found, a bad file keeps the S05 error.
func (service *dataHandlingSummaryService) loadVariantSpec(letter string) (*designmodels.WorkflowSpec, error) {
	specPath := service.variantRepository.VariantSpecPath(letter)
	exists, err := service.specRepository.SpecExists(specPath)
	if err != nil {
		return nil, designerrors.NewErrLoadingVariant(letter, specPath, err)
	}
	if !exists {
		return nil, designerrors.NewErrVariantNotFound(letter, specPath)
	}
	return service.specService.GetSpec(specPath)
}

// ---------------------------------------------------------------------------
// Plumbing of FindRecorded, in the order it is called.

// loadRecordedRecord reads data_handling.json and maps its errors (R17).
func (service *dataHandlingSummaryService) loadRecordedRecord() (*designmodels.DataHandlingRecord, error) {
	record, err := service.dataHandlingRepository.FindDataHandling()
	if err == nil {
		return record, nil
	}
	if errors.Is(err, fs.ErrNotExist) {
		return nil, designerrors.NewErrDataHandlingNotRecorded()
	}
	var corruptError *designerrors.ErrDataHandlingFileCorrupt
	if errors.As(err, &corruptError) {
		return nil, err
	}
	service.logger.Error("reading the data handling record failed")
	return nil, designerrors.NewErrLoadingDataHandling(err)
}

// hashProjectSpec loads spec.yaml and returns its hash. A missing spec means nothing is recorded.
func (service *dataHandlingSummaryService) hashProjectSpec() (string, error) {
	exists, err := service.specRepository.SpecExists(dataHandlingProjectSpecRef)
	if err != nil {
		return "", designerrors.NewErrLoadingSpec(err)
	}
	if !exists {
		return "", designerrors.NewErrDataHandlingNotRecorded()
	}
	spec, err := service.specService.GetSpec(dataHandlingProjectSpecRef)
	if err != nil {
		return "", err
	}
	return service.specService.SpecHash(spec)
}

// ---------------------------------------------------------------------------
// The pure summary builder (R01 to R07). It never reads prompt or rules text.

// buildDataFlow describes one node, or says false when the node keeps its data on the machine.
func buildDataFlow(node designmodels.SpecNode) (designmodels.DataFlow, bool) {
	hosts := cleanDataHosts(node.DataEgress)
	reason, category, sendsData := leaveReason(node)
	if !sendsData {
		if len(hosts) == 0 {
			return designmodels.DataFlow{}, false
		}
		reason = dataReasonDeclaredEgress
		category = designmodels.DataDestinationDeclared
	}
	return designmodels.DataFlow{
		NodeID:   node.ID,
		NodeKind: node.Kind,
		Category: category,
		Reason:   reason,
		Model:    node.Model,
		Uses:     node.Uses,
		Fields:   bindingFields(node.In),
		Hosts:    hosts,
		Declared: len(hosts) > 0,
	}, true
}

// leaveReason says why a node sends data out and to what kind of place, in the order of lint rule L0-09.
func leaveReason(node designmodels.SpecNode) (reason string, category string, sendsData bool) {
	if node.Kind == designmodels.NodeKindLLM {
		return dataReasonLlmNode, designmodels.DataDestinationModelProvider, true
	}
	if node.Kind == designmodels.NodeKindAgent {
		return dataReasonAgentNode, designmodels.DataDestinationModelProvider, true
	}
	if node.Effects == designmodels.NodeEffectExternalWrite {
		return dataReasonExternalWrite, designmodels.DataDestinationTarget, true
	}
	if !intake.IsBlank(node.Uses) && !lintrules.IsLocalFilesystemRead(node) {
		return dataReasonConnector, designmodels.DataDestinationConnector, true
	}
	return "", "", false
}

// bindingFields lists the non-blank input bindings ordered by input name, trimmed, once each. Never nil.
func bindingFields(bindings map[string]string) []string {
	inputNames := make([]string, 0, len(bindings))
	for inputName := range bindings {
		inputNames = append(inputNames, inputName)
	}
	sort.Strings(inputNames)
	fields := []string{}
	alreadySeen := map[string]bool{}
	for _, inputName := range inputNames {
		binding := strings.TrimSpace(bindings[inputName])
		if binding == "" || alreadySeen[binding] {
			continue
		}
		alreadySeen[binding] = true
		fields = append(fields, binding)
	}
	return fields
}

// cleanDataHosts trims the data_egress entries, drops blanks and repeats, and keeps spec order. Never nil.
func cleanDataHosts(entries []string) []string {
	hosts := []string{}
	alreadySeen := map[string]bool{}
	for _, entry := range entries {
		host := strings.TrimSpace(entry)
		if host == "" || alreadySeen[host] {
			continue
		}
		alreadySeen[host] = true
		hosts = append(hosts, host)
	}
	return hosts
}

// allDataHosts lists every declared host once, sorted. Never nil.
func allDataHosts(flows []designmodels.DataFlow) []string {
	hosts := []string{}
	alreadySeen := map[string]bool{}
	for _, flow := range flows {
		for _, host := range flow.Hosts {
			if alreadySeen[host] {
				continue
			}
			alreadySeen[host] = true
			hosts = append(hosts, host)
		}
	}
	sort.Strings(hosts)
	return hosts
}
