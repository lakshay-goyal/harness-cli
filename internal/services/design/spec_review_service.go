package design

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"harness_cli/compile-target/definitions"
	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

type specReviewService struct {
	specService    types.SpecService
	profileService types.ProfileService
	judgeAdapter   types.JudgeAdapter
	promptContext  types.JudgePromptContext
	logger         *slog.Logger
	currentTime    func() time.Time
}

// NewSpecReviewService builds the service. It takes no session, event or core dependency on purpose,
// so the reviewer can never be given the architect's conversation.
func NewSpecReviewService(
	specService types.SpecService,
	profileService types.ProfileService,
	judgeAdapter types.JudgeAdapter,
	logger *slog.Logger,
	currentTime func() time.Time,
	contexts ...types.JudgePromptContext,
) types.SpecReviewService {
	var promptContext types.JudgePromptContext
	if len(contexts) > 0 {
		promptContext = contexts[0]
	}
	return &specReviewService{
		specService:    specService,
		profileService: profileService,
		judgeAdapter:   judgeAdapter,
		promptContext:  promptContext,
		logger:         logger,
		currentTime:    currentTime,
	}
}

// ReviewSpec reviews one spec with the isolated spec reviewer and returns the tagged record.
func (service *specReviewService) ReviewSpec(ctx context.Context, specPath string) (designmodels.SpecReview, error) {
	// 1. Check the input.
	if err := guardSpecReviewPath(specPath); err != nil {
		return designmodels.SpecReview{}, err
	}
	// 2. Load the spec and its hash. Their errors go back unchanged.
	spec, err := service.specService.GetSpec(specPath)
	if err != nil {
		return designmodels.SpecReview{}, err
	}
	if err := guardSpecIsLoaded(spec, specPath); err != nil {
		return designmodels.SpecReview{}, err
	}
	specHash, err := service.specService.SpecHash(spec)
	if err != nil {
		return designmodels.SpecReview{}, err
	}
	// 3. Load the reviewer profile; its model is the judge's model.
	profile, err := service.profileService.GetProfile(sharedmodels.ProfileSpecReviewer)
	if err != nil {
		return designmodels.SpecReview{}, err
	}
	// 4. Build the judge request from the spec only.
	request, err := service.buildJudgeRequest(specPath, specHash, spec, profile.Model)
	if err != nil {
		return designmodels.SpecReview{}, err
	}
	// 5. Ask the judge, once more if the verdict breaks the strict shape.
	judgeResult, findings, err := service.askJudgeForFindings(ctx, request, nodeIdentifiersOf(spec))
	if err != nil {
		return designmodels.SpecReview{}, err
	}
	findings = dropFindingsWithInventedEvidence(findings, spec)
	// 6. Order the findings, decide the verdict by code and build the record.
	orderedFindings := orderSpecReviewFindings(findings)
	review := service.buildReviewRecord(specPath, specHash, request, judgeResult, orderedFindings)
	service.logReview(review)
	return review, nil
}

// buildJudgeRequest builds the one request sent to the judge (once per review, so a retry sends the same one).
func (service *specReviewService) buildJudgeRequest(specPath string, specHash string, spec *designmodels.WorkflowSpec, model string) (types.JudgeRequest, error) {
	materials, err := buildSpecReviewMaterials(specPath, specHash, spec)
	if err != nil {
		// The cause is the spec (a value JSON cannot hold), not the judge, so the user is told to fix the spec (exit 2).
		service.logger.Error("spec review failed", "cause", err.Error())
		return types.JudgeRequest{}, designerrors.NewErrSpecMalformed(specPath, err)
	}
	runIdentifier, err := service.newRunIdentifier()
	if err != nil {
		return types.JudgeRequest{}, service.failUpstreamWithMessage("could not make a run id: " + err.Error())
	}
	card, level := shared.JudgeCallPrompt(service.promptContext, shared.ThinkingTaskReviewDesign,
		"review_design: check the workflow spec and return review findings", "Review the workflow spec in the materials.",
		"rewriting the spec, changing requirements or adding features", "a part of the spec that breaks a requirement",
		"JSON with the review findings")
	return types.JudgeRequest{
		RunID:            runIdentifier,
		RubricText:       reviewRubricFor(spec),
		MaterialsJSON:    materials,
		OutputSchemaJSON: assets.SpecReviewSchemaJSON,
		Model:            model,
		Role:             types.ModelRoleSpecReview,
		TaskCard:         card,
		ThinkingLevel:    level,
	}, nil
}

// askJudgeForFindings calls the judge up to specReviewAttempts times until a verdict is accepted.
func (service *specReviewService) askJudgeForFindings(ctx context.Context, request types.JudgeRequest, nodeIdentifiers []string) (types.JudgeResult, []designmodels.SpecReviewFinding, error) {
	var lastVerdictError error
	for attempt := 1; attempt <= specReviewAttempts; attempt++ {
		judgeResult, err := service.judgeAdapter.Judge(ctx, request)
		if err != nil {
			return types.JudgeResult{}, nil, service.mapJudgeError(err)
		}
		findings, verdictError := ParseSpecReviewVerdict(judgeResult.VerdictJSON, nodeIdentifiers)
		if verdictError == nil {
			return judgeResult, findings, nil
		}
		lastVerdictError = verdictError
		service.logger.Warn("spec review verdict rejected", "reason", reasonOf(verdictError), "attempt", attempt)
		if ctx.Err() != nil {
			return types.JudgeResult{}, nil, ctx.Err()
		}
	}
	service.logger.Error("spec review verdict invalid", "reason", reasonOf(lastVerdictError))
	return types.JudgeResult{}, nil, lastVerdictError
}

// mapJudgeError keeps context errors and typed Forge errors as they are and wraps any other error.
func (service *specReviewService) mapJudgeError(err error) error {
	if isSpecReviewContextError(err) {
		return err
	}
	if isSpecReviewTypedError(err) {
		service.logger.Error("spec review failed", "cause", err.Error())
		return err
	}
	return service.failUpstream(err)
}

// failUpstream logs the cause and returns it as ErrCoreUpstream.
func (service *specReviewService) failUpstream(cause error) error {
	return service.failUpstreamWithMessage(cause.Error())
}

// failUpstreamWithMessage logs the cause text and returns it as ErrCoreUpstream.
func (service *specReviewService) failUpstreamWithMessage(causeText string) error {
	service.logger.Error("spec review failed", "cause", causeText)
	return sharederrors.NewErrCoreUpstream("spec review failed: " + causeText)
}

// buildReviewRecord turns an accepted verdict into the tagged record.
func (service *specReviewService) buildReviewRecord(specPath string, specHash string, request types.JudgeRequest, judgeResult types.JudgeResult, findings []designmodels.SpecReviewFinding) designmodels.SpecReview {
	rubricDigest := sha256.Sum256([]byte(request.RubricText))
	return designmodels.SpecReview{
		SchemaVersion:     designmodels.SpecReviewSchemaVersion,
		Tag:               designmodels.SpecReviewTag,
		Reviewer:          sharedmodels.ProfileSpecReviewer,
		SpecPath:          specPath,
		SpecHash:          specHash,
		Verdict:           decideSpecReviewVerdict(findings),
		Findings:          findings,
		RunID:             request.RunID,
		ModelFamily:       judgeResult.ModelFamily,
		FellBack:          judgeResult.FellBack,
		RubricHash:        hex.EncodeToString(rubricDigest[:]),
		InputTokens:       judgeResult.Usage.InputTokens,
		OutputTokens:      judgeResult.Usage.OutputTokens,
		CostUSD:           judgeResult.Usage.CostUSD,
		UnknownCostTokens: shared.UnknownCostTokensOf(judgeResult.Usage),
		CostQuality:       shared.CostQualityOf(judgeResult.Usage),
		ReviewedAt:        service.currentTime().UTC(),
	}
}

// logReview writes the one info line of a review: counts only, never text.
func (service *specReviewService) logReview(review designmodels.SpecReview) {
	service.logger.Info("spec reviewed",
		"spec_path", review.SpecPath,
		"verdict", review.Verdict,
		"block", countSpecReviewFindings(review.Findings, designmodels.SpecReviewSeverityBlock),
		"major", countSpecReviewFindings(review.Findings, designmodels.SpecReviewSeverityMajor),
		"minor", countSpecReviewFindings(review.Findings, designmodels.SpecReviewSeverityMinor),
		"model_family", review.ModelFamily,
		"fell_back", review.FellBack,
	)
}

// reviewRubricFor puts the product line above the fixed spec review rubric, for the spec's framework.
func reviewRubricFor(spec *designmodels.WorkflowSpec) string {
	framework := "typescript"
	if spec != nil && spec.Target != nil && strings.TrimSpace(spec.Target.Framework) != "" {
		framework = strings.TrimSpace(spec.Target.Framework)
	}
	return shared.ProductLine(framework) + "\n" + assets.SpecReviewRubric
}

// newRunIdentifier makes "run-<UTC yyyymmddThhmmss>-<6 hex>".
func (service *specReviewService) newRunIdentifier() (string, error) {
	randomBytes := make([]byte, 3)
	if _, err := rand.Read(randomBytes); err != nil {
		return "", err
	}
	return "run-" + service.currentTime().UTC().Format("20060102T150405") + "-" + hex.EncodeToString(randomBytes), nil
}

// specReviewMaterials is everything the reviewer sees. Field order is the key order of the JSON.
type specReviewMaterials struct {
	SpecPath      string                        `json:"spec_path"`
	SpecHash      string                        `json:"spec_hash"`
	NodeIDs       []string                      `json:"node_ids"`
	Framework     string                        `json:"framework"`
	FrameworkLine string                        `json:"framework_line"`
	FrameworkPage string                        `json:"framework_page"`
	Models        []string                      `json:"models"`
	Blocks        []definitions.BlockDefinition `json:"blocks"`
	Spec          *designmodels.WorkflowSpec    `json:"spec"`
}

// buildSpecReviewMaterials encodes the spec and the facts the reviewer needs as JSON without HTML escaping.
func buildSpecReviewMaterials(specPath string, specHash string, spec *designmodels.WorkflowSpec) (json.RawMessage, error) {
	framework := "typescript"
	if spec != nil && spec.Target != nil && strings.TrimSpace(spec.Target.Framework) != "" {
		framework = strings.TrimSpace(spec.Target.Framework)
	}
	catalogue, err := definitions.DefaultBlockCatalogue()
	if err != nil {
		return nil, err
	}
	blocks := []definitions.BlockDefinition{}
	for _, name := range catalogue.Names() {
		if definition, found := catalogue.Definition(name); found {
			blocks = append(blocks, definition)
		}
	}
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	materials := specReviewMaterials{
		SpecPath: specPath, SpecHash: specHash, NodeIDs: nodeIdentifiersOf(spec),
		Framework: framework, FrameworkLine: shared.ProductLine(framework), FrameworkPage: assets.FrameworkPage(framework),
		Models: knownModelNames(), Blocks: blocks, Spec: spec,
	}
	if err := encoder.Encode(materials); err != nil {
		return nil, err
	}
	return json.RawMessage(strings.TrimSpace(buffer.String())), nil
}

// knownModelNames lists every model id and alias the embedded price list knows, sorted.
func knownModelNames() []string {
	var priceTable struct {
		Models []struct {
			Model string `json:"model"`
		} `json:"models"`
		Aliases map[string]string `json:"aliases"`
	}
	if err := json.Unmarshal(assets.ModelPricesJSON, &priceTable); err != nil {
		return []string{}
	}
	names := []string{}
	seen := map[string]bool{}
	for _, model := range priceTable.Models {
		if model.Model != "" && !seen[model.Model] {
			seen[model.Model] = true
			names = append(names, model.Model)
		}
	}
	for alias := range priceTable.Aliases {
		if alias != "" && !seen[alias] {
			seen[alias] = true
			names = append(names, alias)
		}
	}
	sort.Strings(names)
	return names
}

// dropFindingsWithInventedEvidence removes every finding whose evidence text is not a complete line or value
// of the spec. A spec that cannot be encoded drops every finding rather than accepting them unverified.
func dropFindingsWithInventedEvidence(findings []designmodels.SpecReviewFinding, spec *designmodels.WorkflowSpec) []designmodels.SpecReviewFinding {
	specJSON, err := json.Marshal(spec)
	if err != nil {
		return []designmodels.SpecReviewFinding{}
	}
	candidates := specEvidenceCandidates(specJSON)
	kept := []designmodels.SpecReviewFinding{}
	for _, finding := range findings {
		if strings.TrimSpace(finding.Evidence) == "" {
			continue
		}
		evidence := normalizeEvidenceText(finding.Evidence)
		evidence = strings.TrimPrefix(evidence, "-")
		if evidence == "" || !candidates[evidence] {
			continue
		}
		kept = append(kept, finding)
	}
	return kept
}

// specEvidenceCandidates collects every complete scalar value and every key/value line or pair of the spec JSON.
func specEvidenceCandidates(specJSON []byte) map[string]bool {
	candidates := map[string]bool{}
	collectSpecEvidence(json.RawMessage(specJSON), candidates)
	return candidates
}

// collectSpecEvidence walks one JSON value and adds its complete scalar values and key/value pairs.
func collectSpecEvidence(raw json.RawMessage, candidates map[string]bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return
	}
	switch trimmed[0] {
	case '{':
		collectSpecObjectEvidence(trimmed, candidates)
	case '[':
		collectSpecArrayEvidence(trimmed, candidates)
	default:
		collectSpecScalarEvidence(trimmed, candidates)
	}
}

// collectSpecObjectEvidence walks the fields of one JSON object.
func collectSpecObjectEvidence(trimmed json.RawMessage, candidates map[string]bool) {
	var fields map[string]json.RawMessage
	if json.Unmarshal(trimmed, &fields) != nil {
		return
	}
	for key, value := range fields {
		child := bytes.TrimSpace(value)
		if text, isScalar := evidenceScalarText(child); isScalar {
			normalizedValue := normalizeEvidenceText(text)
			if normalizedValue != "" {
				candidates[normalizedValue] = true
				candidates[normalizeEvidenceText(`"`+key+`":`+text)] = true
			}
			continue
		}
		collectSpecEvidence(child, candidates)
	}
}

// collectSpecArrayEvidence walks the items of one JSON array.
func collectSpecArrayEvidence(trimmed json.RawMessage, candidates map[string]bool) {
	var items []json.RawMessage
	if json.Unmarshal(trimmed, &items) != nil {
		return
	}
	for _, item := range items {
		collectSpecEvidence(item, candidates)
	}
}

// collectSpecScalarEvidence adds one JSON scalar value.
func collectSpecScalarEvidence(trimmed json.RawMessage, candidates map[string]bool) {
	if text, isScalar := evidenceScalarText(trimmed); isScalar {
		if normalized := normalizeEvidenceText(text); normalized != "" {
			candidates[normalized] = true
		}
	}
}

// evidenceScalarText returns the text of a JSON scalar, or false for an object or array.
func evidenceScalarText(raw []byte) (string, bool) {
	if len(raw) == 0 {
		return "", false
	}
	switch raw[0] {
	case '{', '[':
		return "", false
	case '"':
		var text string
		if json.Unmarshal(raw, &text) != nil {
			return "", false
		}
		return text, true
	default:
		return string(raw), true
	}
}

// normalizeEvidenceText removes formatting characters so an exact YAML line can be matched in JSON text.
func normalizeEvidenceText(text string) string {
	var builder strings.Builder
	for _, character := range text {
		switch character {
		case ' ', '\t', '\r', '\n', '"', '\\', '\'':
			continue
		}
		builder.WriteRune(character)
	}
	return builder.String()
}

// nodeIdentifiersOf returns the node ids in spec order; never nil.
func nodeIdentifiersOf(spec *designmodels.WorkflowSpec) []string {
	nodeIdentifiers := []string{}
	for _, node := range spec.Nodes {
		nodeIdentifiers = append(nodeIdentifiers, node.ID)
	}
	return nodeIdentifiers
}

// orderSpecReviewFindings puts block first, then major, then minor (model order kept) and numbers them F1, F2, ...
func orderSpecReviewFindings(findings []designmodels.SpecReviewFinding) []designmodels.SpecReviewFinding {
	orderedFindings := []designmodels.SpecReviewFinding{}
	for _, severity := range []string{designmodels.SpecReviewSeverityBlock, designmodels.SpecReviewSeverityMajor, designmodels.SpecReviewSeverityMinor} {
		for _, finding := range findings {
			if finding.Severity != severity {
				continue
			}
			finding.ID = fmt.Sprintf("F%d", len(orderedFindings)+1)
			orderedFindings = append(orderedFindings, finding)
		}
	}
	return orderedFindings
}

// decideSpecReviewVerdict is "fix" when any finding blocks or is major, and "pass" otherwise.
func decideSpecReviewVerdict(findings []designmodels.SpecReviewFinding) string {
	for _, finding := range findings {
		if finding.Severity == designmodels.SpecReviewSeverityBlock || finding.Severity == designmodels.SpecReviewSeverityMajor {
			return designmodels.SpecReviewVerdictFix
		}
	}
	return designmodels.SpecReviewVerdictPass
}

// countSpecReviewFindings counts the findings of one severity.
func countSpecReviewFindings(findings []designmodels.SpecReviewFinding, severity string) int {
	count := 0
	for _, finding := range findings {
		if finding.Severity == severity {
			count++
		}
	}
	return count
}

// reasonOf returns the reason of a verdict error, or its text for any other error.
func reasonOf(err error) string {
	var invalid *designerrors.ErrSpecReviewVerdictInvalid
	if errors.As(err, &invalid) {
		return invalid.Reason
	}
	return err.Error()
}
