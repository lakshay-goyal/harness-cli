package bench

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"strings"
	"time"

	"harness_cli/internal/apperrors/bencherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/monitormodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/benchrepositories"
	"harness_cli/internal/repositories/deployrepositories"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/repositories/monitorrepositories"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/design"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/services/simulate"
)

// Fixed texts and sizes of a contribution draft (S76 §4.5).
const (
	contributionMCPUsesPrefix       = "mcp:"
	contributionLedgerAssertPrefix  = "ledger:"
	contributionTaskIDHexCharacters = 12
	contributionGapID               = "MG1"
	contributionPersonaIDSuffix     = "-user"
	contributionPersonaName         = "Production user (anonymized)"
	contributionPersonaBackground   = "Built from a failed production run. A reviewer must check every answer before use."
	contributionPersonaFreeText     = "No preference; use your best judgement."
	contributionConstraintsSlot     = "constraints"
	contributionAssumptionsField    = "assumptions"
	contributionRegressionsFolder   = "regressions/"
	contributionRunIndexArtifact    = "deploy/runs.jsonl"
	contributionIntentArtifact      = "intent.yaml"
)

// BenchContributionService turns one failed production run into a local, anonymized ForgeBench draft.
type BenchContributionService interface {
	// ContributeProductionFailure needs request.Consent; the request must already be validated.
	ContributeProductionFailure(request requests.BenchContributeRequest) (*benchmodels.BenchContributionResult, error)
}

// BenchContributionDependencies are everything the service may touch (R21). No adapter, model or network.
type BenchContributionDependencies struct {
	RunRepository               deployrepositories.RunRepository                // S51
	RegressionFixtureRepository monitorrepositories.RegressionFixtureRepository // S55
	IntentRepository            intakerepositories.IntentRepository             // S04
	SpecService                 design.SpecService                              // S05: GetSpec, SpecHash, CheckSpec
	SpecRepository              designrepositories.SpecRepository               // S05: SaveSpec for reference_spec.yaml
	BenchContributionRepository benchrepositories.BenchContributionRepository   // this spec
	OpenContributionTasks       func() benchrepositories.BenchTaskRepository    // S59 repository over contributions/bench
	SecretScanner               shared.SecretScanner                            // S13
	Logger                      *slog.Logger
	CurrentTime                 func() time.Time
}

// BenchContributionSettings are plain values from wiring.
type BenchContributionSettings struct {
	HomeDirectory string // os.UserHomeDir(); "" when unknown
}

type benchContributionService struct {
	runRepository               deployrepositories.RunRepository
	regressionFixtureRepository monitorrepositories.RegressionFixtureRepository
	intentRepository            intakerepositories.IntentRepository
	specService                 design.SpecService
	specRepository              designrepositories.SpecRepository
	benchContributionRepository benchrepositories.BenchContributionRepository
	openContributionTasks       func() benchrepositories.BenchTaskRepository
	secretScanner               shared.SecretScanner
	logger                      *slog.Logger
	currentTime                 func() time.Time
	homeDirectory               string
}

// NewBenchContributionService is the factory for BenchContributionService. Every dependency is passed in.
func NewBenchContributionService(dependencies BenchContributionDependencies, settings BenchContributionSettings) BenchContributionService {
	return &benchContributionService{
		runRepository:               dependencies.RunRepository,
		regressionFixtureRepository: dependencies.RegressionFixtureRepository,
		intentRepository:            dependencies.IntentRepository,
		specService:                 dependencies.SpecService,
		specRepository:              dependencies.SpecRepository,
		benchContributionRepository: dependencies.BenchContributionRepository,
		openContributionTasks:       dependencies.OpenContributionTasks,
		secretScanner:               dependencies.SecretScanner,
		logger:                      dependencies.Logger,
		currentTime:                 dependencies.CurrentTime,
		homeDirectory:               settings.HomeDirectory,
	}
}

// ContributeProductionFailure is `forge bench contribute <run-id> --consent`: it turns one failed production run
// into a draft ForgeBench task folder under contributions/bench/<task-id>/ for the user to review.
func (service *benchContributionService) ContributeProductionFailure(request requests.BenchContributeRequest) (*benchmodels.BenchContributionResult, error) {
	// 1. Stop before reading a single file when the user did not consent.
	if err := service.guardConsentGiven(request); err != nil {
		return nil, err
	}
	// 2. The run must be a failed production run.
	if err := service.loadFailedRun(request.RunID); err != nil {
		return nil, err
	}
	// 3. Load what the failure left behind: the fixture, the intent and the spec that failed.
	fixture, err := service.loadFixture(request.RunID)
	if err != nil {
		return nil, err
	}
	intent, spec, err := service.loadIntentAndSpec(fixture)
	if err != nil {
		return nil, err
	}
	// 4. Refuse a run that already has a complete draft.
	taskID := ContributionTaskID(request.RunID)
	if err := service.guardContributionIsNew(taskID); err != nil {
		return nil, err
	}
	// 5. Build the anonymized draft and check it before anything is written.
	draft, anonymizationCounts, err := service.buildDraft(taskID, request, intent, fixture, spec)
	if err != nil {
		return nil, err
	}
	if err := CheckContributionDraft(draft.Task, service.specService); err != nil {
		return nil, err
	}
	// 6. Write the three YAML files, then make sure S59's own loader reads them back.
	if err := service.saveDraftAndConfirmReload(draft.Task, taskID); err != nil {
		return nil, err
	}
	// 7. Write contribution.json last: its presence marks a complete draft.
	record, err := service.saveContributionRecord(taskID, anonymizationCounts)
	if err != nil {
		return nil, err
	}
	// 8. Log ids and counts only, and tell the user where the draft is.
	service.logDraftWritten(request.RunID, taskID, anonymizationCounts)
	folder := service.benchContributionRepository.ContributionFolder(taskID)
	return &benchmodels.BenchContributionResult{Record: *record, Folder: folder}, nil
}

// loadIntentAndSpec loads intent.yaml, then the spec the failed run used.
func (service *benchContributionService) loadIntentAndSpec(fixture *monitormodels.RegressionFixture) (*intakemodels.IntentContract, *designmodels.WorkflowSpec, error) {
	intent, err := service.loadIntent()
	if err != nil {
		return nil, nil, err
	}
	spec, err := service.loadMatchingSpec(fixture)
	if err != nil {
		return nil, nil, err
	}
	return intent, spec, nil
}

// saveDraftAndConfirmReload writes the three YAML files, then reads them back with S59's own loader.
func (service *benchContributionService) saveDraftAndConfirmReload(task *benchmodels.BenchTask, taskID string) error {
	if err := service.saveDraftFiles(task); err != nil {
		return err
	}
	return service.confirmDraftReloads(taskID)
}

// loadFailedRun reads the run index once and checks the last line of the run (R03).
func (service *benchContributionService) loadFailedRun(runID string) error {
	entries, err := service.runRepository.ListRunIndexEntries()
	if err != nil {
		return service.inputLoadError(contributionRunIndexArtifact, err)
	}
	var lastEntry *deploymodels.RunIndexEntry
	for entryIndex := range entries {
		if entries[entryIndex].RunID == runID {
			lastEntry = &entries[entryIndex]
		}
	}
	return guardRunIsFailed(runID, lastEntry)
}

// loadFixture loads regressions/<run-id>.json (R04).
func (service *benchContributionService) loadFixture(runID string) (*monitormodels.RegressionFixture, error) {
	fixture, err := service.regressionFixtureRepository.FindRegressionFixture(runID)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, bencherrors.NewErrBenchContributionFixtureMissing(runID)
	}
	if err != nil {
		return nil, service.inputLoadError(contributionRegressionsFolder+runID+".json", err)
	}
	return fixture, nil
}

// loadIntent loads intent.yaml (R05).
func (service *benchContributionService) loadIntent() (*intakemodels.IntentContract, error) {
	intent, err := service.intentRepository.FindIntent()
	if errors.Is(err, fs.ErrNotExist) {
		return nil, bencherrors.NewErrBenchContributionInputMissing(contributionIntentArtifact)
	}
	if err != nil {
		return nil, service.inputLoadError(contributionIntentArtifact, err)
	}
	return intent, nil
}

// loadMatchingSpec loads spec.yaml and checks it is the spec the failed run used (R06).
func (service *benchContributionService) loadMatchingSpec(fixture *monitormodels.RegressionFixture) (*designmodels.WorkflowSpec, error) {
	spec, err := service.specService.GetSpec(designmodels.DefaultSpecPath)
	if err != nil {
		return nil, service.inputLoadError(designmodels.DefaultSpecPath, err)
	}
	currentSpecHash, err := service.specService.SpecHash(spec)
	if err != nil {
		return nil, service.inputLoadError(designmodels.DefaultSpecPath, err)
	}
	if err := guardSpecUnchanged(fixture.SpecHash, currentSpecHash); err != nil {
		return nil, err
	}
	return spec, nil
}

// inputLoadError returns a load error that already knows its exit code unchanged. Any other error is logged once
// (artifact and error code only, never its text) and wrapped as ErrLoadingBenchContributionInput (R07).
func (service *benchContributionService) inputLoadError(artifact string, err error) error {
	var exitCoder sharederrors.ExitCoder
	if errors.As(err, &exitCoder) {
		return err
	}
	loadingError := &bencherrors.ErrLoadingBenchContributionInput{Artifact: artifact, Err: err}
	service.logger.Error("bench contribution input could not be read", "artifact", artifact, "error_code", loadingError.ErrorCode())
	return loadingError
}

// buildDraft anonymizes the spec, then builds the oracle, the task and the persona from it (§4.5). It returns the
// draft and the anonymizer counts.
func (service *benchContributionService) buildDraft(taskID string, request requests.BenchContributeRequest, intent *intakemodels.IntentContract,
	fixture *monitormodels.RegressionFixture, spec *designmodels.WorkflowSpec) (benchmodels.BenchContributionDraft, []benchmodels.AnonymizationCount, error) {
	knownTerms := CollectKnownTerms(intent, service.homeDirectory, request.RedactTerms)
	anonymizer, err := NewAnonymizer(service.secretScanner, knownTerms)
	if err != nil {
		anonymizerError := &bencherrors.ErrBenchContributionAnonymizerFailed{Err: err}
		service.logger.Error("bench contribution anonymizer could not be built", "error_code", anonymizerError.ErrorCode())
		return benchmodels.BenchContributionDraft{}, nil, anonymizerError
	}
	referenceSpec := AnonymizeReferenceSpec(spec, taskID, anonymizer)
	oracle := BuildContributionOracle(referenceSpec, intent, fixture.FailedNode, anonymizer)
	task := BuildContributionTask(taskID, request, intent, fixture, oracle, anonymizer)
	task.Persona = BuildContributionPersona(taskID, intent, anonymizer)
	task.ReferenceSpec = referenceSpec
	return benchmodels.BenchContributionDraft{Task: task}, anonymizer.Counts(), nil
}

// saveDraftFiles writes task.yaml, persona.yaml and reference_spec.yaml, each with one atomic write. When a write
// fails, the files of this draft are removed (R17, R18).
func (service *benchContributionService) saveDraftFiles(task *benchmodels.BenchTask) error {
	if err := service.benchContributionRepository.SaveTaskFile(task); err != nil {
		return service.removeDraftFiles(task.ID, service.savingError(task.ID, err))
	}
	if err := service.benchContributionRepository.SavePersonaFile(task.ID, task.Persona); err != nil {
		return service.removeDraftFiles(task.ID, service.savingError(task.ID, err))
	}
	referenceSpecPath := benchrepositories.BenchContributionFilePath(task.ID, benchmodels.DefaultReferenceSpecFileName)
	if err := service.specRepository.SaveSpec(referenceSpecPath, task.ReferenceSpec); err != nil {
		return service.removeDraftFiles(task.ID, service.savingError(task.ID, err))
	}
	return nil
}

// confirmDraftReloads loads the written task through S59's FindTask and checks it again. A draft that does not
// load or does not pass is removed (R17, R18).
func (service *benchContributionService) confirmDraftReloads(taskID string) error {
	loadedTask, err := service.openContributionTasks().FindTask(taskID)
	if err != nil {
		return service.removeDraftFiles(taskID, bencherrors.NewErrBenchContributionDraftInvalid(taskID, err.Error()))
	}
	if err := CheckContributionDraft(loadedTask, service.specService); err != nil {
		return service.removeDraftFiles(taskID, err)
	}
	return nil
}

// saveContributionRecord writes contribution.json with the consent time read once from the clock (R19).
func (service *benchContributionService) saveContributionRecord(taskID string, anonymizationCounts []benchmodels.AnonymizationCount) (*benchmodels.BenchContribution, error) {
	now := service.currentTime()
	record := &benchmodels.BenchContribution{
		SchemaVersion:  benchmodels.CurrentBenchContributionSchemaVersion,
		TaskID:         taskID,
		Status:         benchmodels.BenchContributionStatusDraft,
		Source:         benchmodels.BenchContributionSourceProductionFailure,
		Consent:        benchmodels.BenchContributionConsent{Given: true, Method: benchmodels.BenchContributionConsentMethodFlag, GivenAt: now},
		CreatedAt:      now,
		Files:          []string{benchmodels.BenchTaskFileName, benchmodels.DefaultPersonaFileName, benchmodels.DefaultReferenceSpecFileName},
		Anonymization:  anonymizationCounts,
		ReviewRequired: true,
		ReviewNotes:    benchmodels.BenchContributionReviewNotes(),
	}
	if err := service.benchContributionRepository.SaveContributionRecord(record); err != nil {
		return nil, service.removeDraftFiles(taskID, service.savingError(taskID, err))
	}
	return record, nil
}

// savingError logs a failed write (task id and error code only) and wraps it as ErrSavingBenchContribution.
func (service *benchContributionService) savingError(taskID string, err error) error {
	savingFailure := &bencherrors.ErrSavingBenchContribution{TaskID: taskID, Err: err}
	service.logger.Error("bench contribution draft could not be saved", "task_id", taskID, "error_code", savingFailure.ErrorCode())
	return savingFailure
}

// removeDraftFiles deletes the draft files and returns cause. A failed delete is logged with Warn; the first
// error is still the one returned (R18).
func (service *benchContributionService) removeDraftFiles(taskID string, cause error) error {
	if err := service.benchContributionRepository.DeleteDraftFiles(taskID); err != nil {
		service.logger.Warn("bench contribution draft could not be removed", "task_id", taskID, "error", err.Error())
	}
	return cause
}

// logDraftWritten logs one Info line with the run id, the task id and one attribute per rule count (R22).
func (service *benchContributionService) logDraftWritten(runID string, taskID string, anonymizationCounts []benchmodels.AnonymizationCount) {
	attributes := []any{shared.LogKeyRunID, runID, "task_id", taskID}
	for _, count := range anonymizationCounts {
		attributes = append(attributes, count.Rule, count.Count)
	}
	service.logger.Info("bench contribution drafted", attributes...)
}

// ContributionTaskID is "prod-" + the first 12 hex characters of sha256(runID).
func ContributionTaskID(runID string) string {
	runIDHash := sha256.Sum256([]byte(runID))
	return benchmodels.BenchContributionTaskIDPrefix + hex.EncodeToString(runIDHash[:])[:contributionTaskIDHexCharacters]
}

// AnonymizeReferenceSpec returns a deep copy with id = taskID and the listed text fields anonymized (R15).
func AnonymizeReferenceSpec(spec *designmodels.WorkflowSpec, taskID string, anonymizer *Anonymizer) *designmodels.WorkflowSpec {
	copiedSpec := &designmodels.WorkflowSpec{
		Version: spec.Version,
		ID:      taskID,
		Intent:  anonymizer.AnonymizeText(spec.Intent),
		Trigger: spec.Trigger,
		Secrets: copyContributionTexts(spec.Secrets),
	}
	if spec.Schemas != nil {
		copiedSpec.Schemas = map[string]designmodels.JSONSchemaSubset{}
		for schemaName, schema := range spec.Schemas {
			copiedSpec.Schemas[schemaName] = anonymizeSchemaTexts(schema, anonymizer)
		}
	}
	if spec.Nodes != nil {
		copiedSpec.Nodes = []designmodels.SpecNode{}
		for _, node := range spec.Nodes {
			copiedNode := copySpecNode(node)
			anonymizeNodeTexts(&copiedNode, anonymizer)
			copiedSpec.Nodes = append(copiedSpec.Nodes, copiedNode)
		}
	}
	if spec.Edges != nil {
		copiedSpec.Edges = append([][2]string{}, spec.Edges...)
	}
	if spec.OnError != nil {
		copiedSpec.OnError = &designmodels.SpecErrorPolicy{Notify: anonymizer.AnonymizeText(spec.OnError.Notify)}
	}
	return copiedSpec
}

// copySpecNode returns a deep copy of one node: no slice, map or pointer is shared with the input.
func copySpecNode(node designmodels.SpecNode) designmodels.SpecNode {
	copiedNode := node
	copiedNode.In = copyContributionTextMap(node.In)
	copiedNode.Rules = copyContributionTexts(node.Rules)
	copiedNode.Tools = copyContributionTexts(node.Tools)
	copiedNode.DataEgress = copyContributionTexts(node.DataEgress)
	copiedNode.Covers = copyContributionTexts(node.Covers)
	if node.Human != nil {
		copiedHuman := *node.Human
		copiedNode.Human = &copiedHuman
	}
	if node.Retry != nil {
		copiedRetry := *node.Retry
		copiedRetry.On = copyContributionTexts(node.Retry.On)
		copiedNode.Retry = &copiedRetry
	}
	copiedNode.Verify.Fixtures = copyContributionTexts(node.Verify.Fixtures)
	copiedNode.Verify.Assert = copyContributionTexts(node.Verify.Assert)
	copiedNode.Verify.ContractTests = copyContributionTexts(node.Verify.ContractTests)
	copiedNode.Verify.Mutants = copyContributionTexts(node.Verify.Mutants)
	if node.Verify.Thresholds != nil {
		copiedNode.Verify.Thresholds = map[string]float64{}
		for metric, threshold := range node.Verify.Thresholds {
			copiedNode.Verify.Thresholds[metric] = threshold
		}
	}
	return copiedNode
}

// anonymizeNodeTexts anonymizes the free-text fields of one copied node (§4.5 list). Every other field stays.
func anonymizeNodeTexts(node *designmodels.SpecNode, anonymizer *Anonymizer) {
	node.Prompt = anonymizer.AnonymizeText(node.Prompt)
	node.Rules = anonymizeContributionTexts(node.Rules, anonymizer)
	if node.Human != nil {
		node.Human.When = anonymizer.AnonymizeText(node.Human.When)
		node.Human.Channel = anonymizer.AnonymizeText(node.Human.Channel)
	}
	node.Verify.Fixtures = anonymizeContributionTexts(node.Verify.Fixtures, anonymizer)
	node.Verify.Assert = anonymizeContributionTexts(node.Verify.Assert, anonymizer)
	node.Verify.Evals = anonymizer.AnonymizeText(node.Verify.Evals)
	node.Verify.Rubric = anonymizer.AnonymizeText(node.Verify.Rubric)
	node.Verify.ContractTests = anonymizeContributionTexts(node.Verify.ContractTests, anonymizer)
	node.Verify.Mutants = anonymizeContributionTexts(node.Verify.Mutants, anonymizer)
}

// anonymizeSchemaTexts returns a new schema with every description and enum value anonymized, at every depth.
func anonymizeSchemaTexts(schema designmodels.JSONSchemaSubset, anonymizer *Anonymizer) designmodels.JSONSchemaSubset {
	copiedSchema := schema
	copiedSchema.Description = anonymizer.AnonymizeText(schema.Description)
	copiedSchema.Enum = anonymizeContributionTexts(schema.Enum, anonymizer)
	copiedSchema.Required = copyContributionTexts(schema.Required)
	if schema.Properties != nil {
		copiedSchema.Properties = map[string]designmodels.JSONSchemaSubset{}
		for propertyName, property := range schema.Properties {
			copiedSchema.Properties[propertyName] = anonymizeSchemaTexts(property, anonymizer)
		}
	}
	if schema.Items != nil {
		copiedItems := anonymizeSchemaTexts(*schema.Items, anonymizer)
		copiedSchema.Items = &copiedItems
	}
	if schema.MinLength != nil {
		minimumLength := *schema.MinLength
		copiedSchema.MinLength = &minimumLength
	}
	if schema.MaxLength != nil {
		maximumLength := *schema.MaxLength
		copiedSchema.MaxLength = &maximumLength
	}
	return copiedSchema
}

// copyContributionTexts returns a new slice with the same texts; nil stays nil.
func copyContributionTexts(texts []string) []string {
	if texts == nil {
		return nil
	}
	return append([]string{}, texts...)
}

// anonymizeContributionTexts returns a new slice with every text anonymized; nil stays nil.
func anonymizeContributionTexts(texts []string, anonymizer *Anonymizer) []string {
	if texts == nil {
		return nil
	}
	anonymizedTexts := []string{}
	for _, text := range texts {
		anonymizedTexts = append(anonymizedTexts, anonymizer.AnonymizeText(text))
	}
	return anonymizedTexts
}

// copyContributionTextMap returns a new map with the same entries; nil stays nil.
func copyContributionTextMap(entries map[string]string) map[string]string {
	if entries == nil {
		return nil
	}
	copiedEntries := map[string]string{}
	for key, value := range entries {
		copiedEntries[key] = value
	}
	return copiedEntries
}

// contributionOracleRule is one rule text an oracle candidate node offers, with where it came from.
type contributionOracleRule struct {
	rule        string
	description string
}

// BuildContributionOracle maps the reference spec and intent criteria to oracle checks (R13). The reference spec
// is the anonymized copy, so its ledger: texts are already anonymized; criteria are anonymized here.
func BuildContributionOracle(referenceSpec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract, failedNodeID string,
	anonymizer *Anonymizer) benchmodels.BenchStateOracle {
	oracle := benchmodels.BenchStateOracle{Window: benchmodels.BenchContributionOracleWindow, Checks: []benchmodels.BenchOracleCheck{}}
	keptTriples := map[string]bool{}
	for _, node := range contributionOracleCandidates(referenceSpec, failedNodeID) {
		connector, operation, _ := splitContributionMCPUses(node.Uses)
		for _, candidateRule := range contributionNodeRules(node, intent, anonymizer) {
			triple := connector + "\x00" + operation + "\x00" + candidateRule.rule
			if keptTriples[triple] {
				continue
			}
			if _, recognised := simulate.ParseLedgerRules(candidateRule.rule); !recognised {
				continue
			}
			keptTriples[triple] = true
			oracle.Checks = append(oracle.Checks, benchmodels.BenchOracleCheck{
				ID: fmt.Sprintf("O%d", len(oracle.Checks)+1), Description: candidateRule.description,
				Connector: connector, Operation: operation, Rule: candidateRule.rule,
			})
		}
	}
	return oracle
}

// contributionOracleCandidates lists the mcp: write nodes, the failed node first, then the rest in spec order.
func contributionOracleCandidates(referenceSpec *designmodels.WorkflowSpec, failedNodeID string) []designmodels.SpecNode {
	failedNodes := []designmodels.SpecNode{}
	otherNodes := []designmodels.SpecNode{}
	for _, node := range referenceSpec.Nodes {
		if _, _, isWriteNode := contributionWriteNodeOperation(node); !isWriteNode {
			continue
		}
		if failedNodeID != "" && node.ID == failedNodeID {
			failedNodes = append(failedNodes, node)
			continue
		}
		otherNodes = append(otherNodes, node)
	}
	return append(failedNodes, otherNodes...)
}

// contributionNodeRules lists a node's rule texts: each "ledger:" assert (trimmed), then each simulated-clock
// criterion the node covers (anonymized).
func contributionNodeRules(node designmodels.SpecNode, intent *intakemodels.IntentContract, anonymizer *Anonymizer) []contributionOracleRule {
	nodeRules := []contributionOracleRule{}
	for _, assertion := range node.Verify.Assert {
		if !strings.HasPrefix(assertion, contributionLedgerAssertPrefix) {
			continue
		}
		ruleText := strings.TrimSpace(strings.TrimPrefix(assertion, contributionLedgerAssertPrefix))
		nodeRules = append(nodeRules, contributionOracleRule{rule: ruleText, description: "from node " + node.ID + " verify.assert"})
	}
	if intent == nil {
		return nodeRules
	}
	for _, criterion := range intent.SuccessCriteria {
		if criterion.Check != intakemodels.CriterionCheckSimulatedClock || !benchRunnerListHolds(node.Covers, criterion.ID) {
			continue
		}
		nodeRules = append(nodeRules, contributionOracleRule{
			rule: anonymizer.AnonymizeText(criterion.Text), description: "from success criterion " + criterion.ID,
		})
	}
	return nodeRules
}

// BuildContributionTask fills the task (without Persona and ReferenceSpec).
func BuildContributionTask(taskID string, request requests.BenchContributeRequest, intent *intakemodels.IntentContract,
	fixture *monitormodels.RegressionFixture, oracle benchmodels.BenchStateOracle, anonymizer *Anonymizer) *benchmodels.BenchTask {
	return &benchmodels.BenchTask{
		SchemaVersion: benchmodels.CurrentBenchTaskSchemaVersion,
		ID:            taskID,
		Request:       anonymizer.AnonymizeText(intent.Goal),
		Category:      request.Category,
		Difficulty:    request.Difficulty,
		Feasibility:   request.Feasibility,
		MustCatchGaps: []benchmodels.BenchGap{buildContributionFailureGap(fixture, anonymizer)},
		StateOracle:   oracle,
	}
}

// buildContributionFailureGap is gap MG1: the production failure, with the error code and failed node as keywords.
func buildContributionFailureGap(fixture *monitormodels.RegressionFixture, anonymizer *Anonymizer) benchmodels.BenchGap {
	gapText := "The workflow failed in production"
	if fixture.FailedNode != "" {
		gapText += " at node " + fixture.FailedNode
	}
	if fixture.ErrorCode != "" {
		gapText += " with error " + fixture.ErrorCode
	}
	if fixture.Reason != "" {
		gapText += ": " + fixture.Reason
	}
	var keywords []string
	for _, keywordSource := range []string{fixture.ErrorCode, fixture.FailedNode} {
		keyword := strings.ToLower(anonymizer.AnonymizeText(keywordSource))
		if strings.TrimSpace(keyword) == "" || benchRunnerListHolds(keywords, keyword) {
			continue
		}
		keywords = append(keywords, keyword)
	}
	return benchmodels.BenchGap{ID: contributionGapID, Text: anonymizer.AnonymizeText(gapText + "."), Keywords: keywords}
}

// BuildContributionPersona maps intent constraints and stated assumptions to a persona (R14).
func BuildContributionPersona(taskID string, intent *intakemodels.IntentContract, anonymizer *Anonymizer) *sharedmodels.Persona {
	requirements := []sharedmodels.HiddenRequirement{}
	for _, constraint := range intent.Constraints {
		anonymizedConstraint := anonymizer.AnonymizeText(constraint)
		if strings.TrimSpace(anonymizedConstraint) == "" {
			continue
		}
		requirements = append(requirements, newContributionRequirement(len(requirements)+1, anonymizedConstraint,
			contributionConstraintsSlot, anonymizedConstraint, contributionConstraintsSlot))
	}
	for _, assumption := range intent.Assumptions {
		if assumption.Assumed || strings.TrimSpace(assumption.Slot) == "" || strings.TrimSpace(assumption.Value) == "" {
			continue
		}
		anonymizedValue := anonymizer.AnonymizeText(assumption.Value)
		requirements = append(requirements, newContributionRequirement(len(requirements)+1, assumption.Slot+": "+anonymizedValue,
			assumption.Slot, anonymizedValue, contributionAssumptionsField))
	}
	return &sharedmodels.Persona{
		SchemaVersion:         sharedmodels.CurrentPersonaSchemaVersion,
		ID:                    taskID + contributionPersonaIDSuffix,
		Name:                  contributionPersonaName,
		Background:            contributionPersonaBackground,
		DefaultFreeTextAnswer: contributionPersonaFreeText,
		HiddenRequirements:    requirements,
		Gates: map[string]string{
			sharedmodels.PersonaGateSignIntent: sharedmodels.PersonaGateApprove,
			sharedmodels.PersonaGateDesignPick: sharedmodels.PersonaGatePickRecommended,
		},
	}
}

// newContributionRequirement builds hidden requirement H<number>, recalled when the field holds the lower-cased answer.
func newContributionRequirement(number int, text string, slot string, answer string, recallField string) sharedmodels.HiddenRequirement {
	return sharedmodels.HiddenRequirement{
		ID:     fmt.Sprintf("H%d", number),
		Text:   text,
		Slots:  []string{slot},
		Answer: answer,
		Recall: sharedmodels.PersonaRecall{Fields: []string{recallField}, ContainsAny: []string{strings.ToLower(answer)}},
	}
}
