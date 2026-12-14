package monitor

import (
	"bytes"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	"harness_cli/internal/apperrors/monitorerrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/verifyrepositories"
	"harness_cli/internal/services/design"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
)

// ReportRenderService turns a verification report into a self-contained HTML page.
type ReportRenderService interface {
	RenderHTML(report *verifymodels.VerifyReport) ([]byte, error)
	RenderReportFile(options ReportRenderOptions) (RenderedReportFile, error)
}

// ReportRenderOptions are the optional paths of `forge report`.
type ReportRenderOptions struct {
	ReportFile      string // project-store path of a report JSON
	ReportFileGiven bool   // --file was on the command line (even empty)
	OutputFile      string // project-store path of the page
	OutputFileGiven bool   // --out was on the command line (even empty)
}

// RenderedReportFile says where the page was written.
type RenderedReportFile struct {
	OutputPath  string // store-relative
	DisplayPath string // filepath.Join(store.RootDirectory(), OutputPath)
	Verdict     string // the report verdict as stored (redacted)
}

const (
	reportPageDirectory       = "reports"
	reportPageTimestampLayout = "2006-01-02T15-04"
	reportHeaderTimeLayout    = "2006-01-02 15:04 UTC"
	reportPageExtension       = ".html"
	reportFileExtension       = ".json"
)

// Fixed texts of the page (the spec's section 4.4).
const (
	reportNoEvidenceMessage     = "no evidence; unknown is never a pass"
	reportNoMessageRecorded     = "no message recorded"
	reportUnknownVerdictMeaning = "the verdict is not recognised; treat it as not passed"
	reportNoMandatoryLayersText = "none recorded"
	reportAgreementNotMeasured  = "not measured"
)

type reportRenderService struct {
	forgeReportRepository   verifyrepositories.ReportRepository
	projectReportRepository verifyrepositories.ReportRepository
	forgeFileStore          storage.FileStore
	projectFileStore        storage.FileStore
	viewBuilder             reportViewBuilder
	logger                  *slog.Logger
	specService             design.SpecService        // nil unless built by NewReportRenderServiceWithDiagram
	specDiagramService      design.SpecDiagramService // nil unless built by NewReportRenderServiceWithDiagram
}

// NewReportRenderService creates a ReportRenderService. A nil secretScanner means the built-in scanner.
func NewReportRenderService(
	forgeReportRepository verifyrepositories.ReportRepository,
	projectReportRepository verifyrepositories.ReportRepository,
	forgeFileStore storage.FileStore,
	projectFileStore storage.FileStore,
	secretScanner shared.SecretScanner,
	logger *slog.Logger,
) ReportRenderService {
	return &reportRenderService{
		forgeReportRepository:   forgeReportRepository,
		projectReportRepository: projectReportRepository,
		forgeFileStore:          forgeFileStore,
		projectFileStore:        projectFileStore,
		viewBuilder:             reportViewBuilder{secretScanner: secretScanner},
		logger:                  logger,
	}
}

// NewReportRenderServiceWithDiagram builds the report service of S50 and adds the "Workflow diagram" section.
// The first six parameters are those of NewReportRenderService.
func NewReportRenderServiceWithDiagram(
	forgeReportRepository verifyrepositories.ReportRepository,
	projectReportRepository verifyrepositories.ReportRepository,
	forgeFileStore storage.FileStore,
	projectFileStore storage.FileStore,
	secretScanner shared.SecretScanner,
	logger *slog.Logger,
	specService design.SpecService,
	specDiagramService design.SpecDiagramService,
) ReportRenderService {
	service := NewReportRenderService(forgeReportRepository, projectReportRepository, forgeFileStore, projectFileStore, secretScanner, logger)
	reportService, isReportService := service.(*reportRenderService)
	if !isReportService {
		return service
	}
	reportService.specService = specService
	reportService.specDiagramService = specDiagramService
	return reportService
}

// RenderReportFile loads a report, renders it and writes the page. It is the feature function of `forge report`.
func (service *reportRenderService) RenderReportFile(options ReportRenderOptions) (RenderedReportFile, error) {
	// 1. Check the paths the user gave, before anything is read.
	if err := guardReportRenderPaths(options); err != nil {
		return RenderedReportFile{}, err
	}
	// 2. Load the report: the given file from the project store, else the latest in the Forge store.
	report, err := service.loadReport(options)
	if err != nil {
		return RenderedReportFile{}, err
	}
	// 3. Build the workflow diagram section; a spec problem becomes a note, never an error.
	diagramSection := service.buildDiagramSection(report)
	// 4. Render the page.
	page, err := service.renderPage(report, diagramSection)
	if err != nil {
		return RenderedReportFile{}, err
	}
	// 5. Decide where the page goes and write it in one atomic write.
	outputPath, fileStore := service.pickOutputPlace(options, report)
	if err := fileStore.WriteFile(outputPath, page); err != nil {
		service.logger.Error("saving the report page failed", "path", outputPath, "error", err)
		return RenderedReportFile{}, monitorerrors.NewErrSavingReportPage(outputPath, err)
	}
	// 6. Log one line and say where the page is.
	verdict := service.viewBuilder.cleanText(report.Verdict)
	service.logger.Info("report page written", "path", outputPath, "verdict", verdict)
	return RenderedReportFile{
		OutputPath:  outputPath,
		DisplayPath: filepath.Join(fileStore.RootDirectory(), outputPath),
		Verdict:     verdict,
	}, nil
}

// RenderHTML builds the page for one report.
func (service *reportRenderService) RenderHTML(report *verifymodels.VerifyReport) ([]byte, error) {
	return service.renderPage(report, nil)
}

// renderPage builds the page; a nil diagram means the page has no "Workflow diagram" section.
func (service *reportRenderService) renderPage(report *verifymodels.VerifyReport, diagram *diagramSectionView) ([]byte, error) {
	if err := guardReportIsNotNil(report); err != nil {
		return nil, err
	}
	view := service.viewBuilder.buildPageView(report)
	view.Diagram = diagram

	pageTemplate, err := template.New("report").Parse(assets.ReportPageTemplate)
	if err != nil {
		service.logger.Error("parsing the report template failed", "error", err)
		return nil, monitorerrors.NewErrRenderingReport(err)
	}
	var page bytes.Buffer
	if err := pageTemplate.Execute(&page, view); err != nil {
		service.logger.Error("running the report template failed", "error", err)
		return nil, monitorerrors.NewErrRenderingReport(err)
	}
	return page.Bytes(), nil
}

// loadReport reads the report the options name, or the latest one in the Forge store.
func (service *reportRenderService) loadReport(options ReportRenderOptions) (*verifymodels.VerifyReport, error) {
	if options.ReportFileGiven {
		report, err := service.projectReportRepository.FindReport(options.ReportFile)
		return service.checkLoadedReport(report, err, options.ReportFile)
	}
	report, err := service.forgeReportRepository.FindLatestReport()
	return service.checkLoadedReport(report, err, reportPageDirectory)
}

// checkLoadedReport turns a load failure into the typed error the spec names.
func (service *reportRenderService) checkLoadedReport(report *verifymodels.VerifyReport, loadError error, reportPath string) (*verifymodels.VerifyReport, error) {
	if loadError == nil && report != nil {
		return report, nil
	}
	if loadError == nil {
		// A JSON null decodes to a nil report; treat it as a load failure.
		loadError = fs.ErrInvalid
	}
	service.logger.Error("loading the report failed", "path", reportPath, "error", loadError)

	if errors.Is(loadError, fs.ErrNotExist) {
		return nil, monitorerrors.NewErrReportNotFound(reportPath)
	}
	var unsupportedVersion *monitorerrors.ErrUnsupportedReportVersion
	if errors.As(loadError, &unsupportedVersion) {
		return nil, loadError
	}
	return nil, monitorerrors.NewErrLoadingReport(reportPath, loadError)
}

// pickOutputPlace returns the page path and the store it is written to.
func (service *reportRenderService) pickOutputPlace(options ReportRenderOptions, report *verifymodels.VerifyReport) (string, storage.FileStore) {
	if options.OutputFileGiven {
		return options.OutputFile, service.projectFileStore
	}
	if options.ReportFileGiven {
		siblingPath := strings.TrimSuffix(options.ReportFile, reportFileExtension) + reportPageExtension
		return siblingPath, service.projectFileStore
	}
	pageName := "verify-" + report.CreatedAt.UTC().Format(reportPageTimestampLayout) + reportPageExtension
	return reportPageDirectory + "/" + pageName, service.forgeFileStore
}

// ---- the view: every word, symbol, number format and sort is decided here, so the template stays simple ----

type statusView struct{ Symbol, Word, ClassName string } // ClassName comes from a fixed list only

// ReportPageView is the data the HTML report template renders.
type ReportPageView struct {
	Workflow, SpecHash, CreatedAt, MandatoryLayers string
	Verdict                                        statusView
	VerdictMeaning                                 string // "" for pass and pass_with_warnings
	ShowBanner                                     bool
	JudgeFellBack                                  bool
	Attention                                      []AttentionItemView
	Ladder                                         []ladderRowView
	LayerSections                                  []LayerSectionView
	BuildCost, MonthlyCost                         string
	Diagram                                        *diagramSectionView // nil means no "Workflow diagram" section
}

// AttentionItemView is one item in the report attention list.
type AttentionItemView struct {
	Subject string
	Status  statusView
	Message string
}

type ladderRowView struct {
	LayerID, Name string
	Status        statusView
	Mandatory     string
	Summary       string
}

// LayerSectionView is one layer section of the report.
type LayerSectionView struct {
	LayerID, Name string
	Nodes         []nodeRowView
	Edges         []edgeRowView
	Simulation    *simulationView
	Criteria      []criterionRowView
	Notes         []string
	Agreement     string // "0.88" | "not measured" | "" when the layer is not L4
}

type nodeRowView struct {
	ID, Kind string
	Status   statusView
	Metrics  []string
	Failures []string
}

type edgeRowView struct {
	From, To string
	Status   statusView
	Failures []string
}

type simulationView struct {
	RunID, Window string
	Ledger        []string
	Failures      []string
}

type criterionRowView struct {
	ID     string
	Status statusView
	Note   string
}

// reportLayerInfo is the id and display name of one ladder layer.
type reportLayerInfo struct{ ID, Name string }

// reportLadderLayers lists the six layers in ladder order.
func reportLadderLayers() []reportLayerInfo {
	return []reportLayerInfo{
		{verifymodels.LayerL0, "Spec lint"},
		{verifymodels.LayerL1, "Node tests and evals"},
		{verifymodels.LayerL2, "Edges"},
		{verifymodels.LayerL3, "Simulation"},
		{verifymodels.LayerL4, "Intent conformance"},
		{verifymodels.LayerL5, "Production canary"},
	}
}

// reportViewBuilder builds the view; every text from the report goes through cleanText.
type reportViewBuilder struct {
	secretScanner shared.SecretScanner
}

// BuildReportPageView builds the view with the built-in secret scanner. RenderHTML does not call it;
// it exists so view tests can build a view without a service.
func BuildReportPageView(report *verifymodels.VerifyReport) ReportPageView {
	return reportViewBuilder{}.buildPageView(report)
}

// buildPageView builds the whole page view from a report.
func (builder reportViewBuilder) buildPageView(report *verifymodels.VerifyReport) ReportPageView {
	verdictView, verdictMeaning, verdictPasses := reportVerdictView(report.Verdict)
	view := ReportPageView{
		Workflow:        builder.cleanText(report.Workflow),
		SpecHash:        builder.cleanText(report.SpecHash),
		CreatedAt:       report.CreatedAt.UTC().Format(reportHeaderTimeLayout),
		MandatoryLayers: builder.mandatoryLayersText(report),
		Verdict:         verdictView,
		VerdictMeaning:  verdictMeaning,
		ShowBanner:      !verdictPasses,
		JudgeFellBack:   report.JudgeFellBack,
		Ladder:          builder.buildLadder(report),
		LayerSections:   builder.buildLayerSections(report),
		BuildCost:       fmt.Sprintf("$%.2f", report.Cost.BuildUSD),
		MonthlyCost:     fmt.Sprintf("$%.2f / month", report.Cost.ProjectedRunUSDMonth),
	}
	view.Attention = builder.buildAttention(report)
	if len(view.Attention) == 0 && !verdictPasses {
		view.Attention = []AttentionItemView{{
			Subject: "Verdict " + verdictView.Word + ": " + verdictMeaning,
			Status:  verdictView,
		}}
	}
	return view
}

// cleanText redacts secrets first, then replaces control and bidirectional characters with one space.
func (builder reportViewBuilder) cleanText(text string) string {
	redactedText := shared.RedactText(text, builder.secretScanner)
	var cleaned strings.Builder
	for _, character := range redactedText {
		if isUnsafeReportCharacter(character) {
			cleaned.WriteRune(' ')
			continue
		}
		cleaned.WriteRune(character)
	}
	return cleaned.String()
}

// isUnsafeReportCharacter is true for control characters (except newline and tab) and bidi controls.
func isUnsafeReportCharacter(character rune) bool {
	if character == '\n' || character == '\t' {
		return false
	}
	if unicode.IsControl(character) {
		return true
	}
	return (character >= 0x202A && character <= 0x202E) || (character >= 0x2066 && character <= 0x2069)
}

// mandatoryLayersText lists the mandatory layers, or says none were recorded.
func (builder reportViewBuilder) mandatoryLayersText(report *verifymodels.VerifyReport) string {
	if len(report.MandatoryLayers) == 0 {
		return reportNoMandatoryLayersText
	}
	cleanedLayers := []string{}
	for _, layerID := range report.MandatoryLayers {
		cleanedLayers = append(cleanedLayers, builder.cleanText(layerID))
	}
	return strings.Join(cleanedLayers, ", ")
}

// reportLayerIsMandatory says whether the report lists the layer as mandatory.
func reportLayerIsMandatory(report *verifymodels.VerifyReport, layerID string) bool {
	for _, mandatoryLayer := range report.MandatoryLayers {
		if mandatoryLayer == layerID {
			return true
		}
	}
	return false
}

// reportStatusView gives the symbol, word and class of a status; anything unrecognised is unknown.
func reportStatusView(status sharedmodels.CheckStatus) statusView {
	switch shared.NormalizeCheckStatus(status) {
	case sharedmodels.CheckStatusPass:
		return statusView{"✔", "pass", "status-pass"}
	case sharedmodels.CheckStatusWarn:
		return statusView{"⚠", "warn", "status-warn"}
	case sharedmodels.CheckStatusFail:
		return statusView{"✖", "fail", "status-fail"}
	case sharedmodels.CheckStatusErrorInfra:
		return statusView{"⛔", "infra error", "status-error"}
	case sharedmodels.CheckStatusSkipped:
		return statusView{"–", "skipped", "status-skipped"}
	default:
		return statusView{"?", shared.UnknownValueText, "status-unknown"}
	}
}

// reportMissingLayerView is the status of a layer that is not in the report.
func reportMissingLayerView(isMandatory bool) statusView {
	if isMandatory {
		return statusView{"–", "not run", "status-unknown"}
	}
	return statusView{"–", "not run", "status-skipped"}
}

// reportVerdictView gives the verdict look, its banner meaning, and whether it counts as passing.
func reportVerdictView(verdict string) (statusView, string, bool) {
	switch verdict {
	case verifymodels.VerdictPass:
		return statusView{"✔", "pass", "status-pass"}, "", true
	case verifymodels.VerdictPassWithWarnings:
		return statusView{"⚠", "pass with warnings", "status-warn"}, "", true
	case verifymodels.VerdictFail:
		return statusView{"✖", "fail", "status-fail"}, "a check failed; see Needs attention", false
	case verifymodels.VerdictBlocked:
		return statusView{"⛔", "blocked", "status-error"}, "a mandatory layer is unknown, missing or skipped; a human must look", false
	case verifymodels.VerdictError:
		return statusView{"⛔", "error", "status-error"}, "an infrastructure error stopped a mandatory layer; retry", false
	}
	return statusView{"?", "unknown", "status-unknown"}, reportUnknownVerdictMeaning, false
}

// reportStatusNeedsAttention is true for fail, error_infra and unknown (after normalizing).
func reportStatusNeedsAttention(status sharedmodels.CheckStatus) bool {
	normalizedStatus := shared.NormalizeCheckStatus(status)
	return normalizedStatus == sharedmodels.CheckStatusFail ||
		normalizedStatus == sharedmodels.CheckStatusErrorInfra ||
		normalizedStatus == sharedmodels.CheckStatusUnknown
}

// buildLadder makes the six ladder rows, with "not run" for a layer that is missing.
func (builder reportViewBuilder) buildLadder(report *verifymodels.VerifyReport) []ladderRowView {
	rows := []ladderRowView{}
	for _, layer := range reportLadderLayers() {
		isMandatory := reportLayerIsMandatory(report, layer.ID)
		row := ladderRowView{LayerID: layer.ID, Name: layer.Name, Mandatory: "no"}
		if isMandatory {
			row.Mandatory = "yes"
		}
		result, found := report.Layers[layer.ID]
		if found {
			row.Status = reportStatusView(result.Status)
			row.Summary = builder.ladderSummary(layer.ID, result)
		} else {
			row.Status = reportMissingLayerView(isMandatory)
		}
		rows = append(rows, row)
	}
	return rows
}

// ladderSummary is the one-line summary of a layer in the ladder table.
func (builder reportViewBuilder) ladderSummary(layerID string, result verifymodels.LayerResult) string {
	switch layerID {
	case verifymodels.LayerL0:
		return fmt.Sprintf("%d rules", result.Rules)
	case verifymodels.LayerL1:
		return fmt.Sprintf("%d/%d nodes pass", countPassingNodes(result.Nodes), len(result.Nodes))
	case verifymodels.LayerL2:
		return fmt.Sprintf("%d/%d edges pass", countPassingEdges(result.Edges), len(result.Edges))
	case verifymodels.LayerL3:
		return builder.simulationSummary(result.Simulation)
	case verifymodels.LayerL4:
		return builder.criteriaSummary(result)
	}
	if len(result.Notes) == 0 {
		return ""
	}
	return fmt.Sprintf("%d notes", len(result.Notes))
}

// simulationSummary reads "window 7d · run abc" for the L3 ladder row.
func (builder reportViewBuilder) simulationSummary(simulation *verifymodels.SimulationResult) string {
	if simulation == nil {
		return ""
	}
	summary := "window " + builder.cleanText(simulation.Window)
	if simulation.RunID != "" {
		summary += " · run " + builder.cleanText(simulation.RunID)
	}
	return summary
}

// criteriaSummary reads "1/2 criteria pass · judge–human agreement 0.88" for the L4 ladder row.
func (builder reportViewBuilder) criteriaSummary(result verifymodels.LayerResult) string {
	passingCount := 0
	for _, criterion := range result.Criteria {
		if shared.NormalizeCheckStatus(criterion.Status) == sharedmodels.CheckStatusPass {
			passingCount++
		}
	}
	summary := fmt.Sprintf("%d/%d criteria pass", passingCount, len(result.Criteria))
	if result.JudgeHumanAgreement != nil {
		summary += fmt.Sprintf(" · judge–human agreement %.2f", *result.JudgeHumanAgreement)
	}
	return summary
}

// countPassingNodes counts the nodes whose status is pass.
func countPassingNodes(nodes []verifymodels.NodeResult) int {
	passingCount := 0
	for _, node := range nodes {
		if shared.NormalizeCheckStatus(node.Status) == sharedmodels.CheckStatusPass {
			passingCount++
		}
	}
	return passingCount
}

// countPassingEdges counts the edges whose status is pass.
func countPassingEdges(edges []verifymodels.EdgeResult) int {
	passingCount := 0
	for _, edge := range edges {
		if shared.NormalizeCheckStatus(edge.Status) == sharedmodels.CheckStatusPass {
			passingCount++
		}
	}
	return passingCount
}

// buildLayerSections makes a section for every layer that has details, in ladder order.
func (builder reportViewBuilder) buildLayerSections(report *verifymodels.VerifyReport) []LayerSectionView {
	sections := []LayerSectionView{}
	for _, layer := range reportLadderLayers() {
		result, found := report.Layers[layer.ID]
		if !found || !layerHasDetails(result) {
			continue
		}
		section := LayerSectionView{LayerID: layer.ID, Name: layer.Name}
		section.Nodes = builder.buildNodeRows(result.Nodes)
		section.Edges = builder.buildEdgeRows(result.Edges)
		section.Simulation = builder.buildSimulation(result.Simulation)
		section.Criteria = builder.buildCriterionRows(result.Criteria)
		section.Notes = builder.cleanTexts(result.Notes)
		if layer.ID == verifymodels.LayerL4 {
			section.Agreement = formatAgreement(result.JudgeHumanAgreement)
		}
		sections = append(sections, section)
	}
	return sections
}

// layerHasDetails is true when a layer has anything to show below the ladder.
func layerHasDetails(result verifymodels.LayerResult) bool {
	return len(result.Nodes) > 0 || len(result.Edges) > 0 || result.Simulation != nil ||
		len(result.Criteria) > 0 || len(result.Notes) > 0 || result.JudgeHumanAgreement != nil
}

// formatAgreement shows the judge-human agreement with two decimals, or "not measured".
func formatAgreement(agreement *float64) string {
	if agreement == nil {
		return reportAgreementNotMeasured
	}
	return fmt.Sprintf("%.2f", *agreement)
}

// cleanTexts cleans every text of a list.
func (builder reportViewBuilder) cleanTexts(texts []string) []string {
	cleanedTexts := []string{}
	for _, text := range texts {
		cleanedTexts = append(cleanedTexts, builder.cleanText(text))
	}
	return cleanedTexts
}

// buildNodeRows makes the L1 node table rows.
func (builder reportViewBuilder) buildNodeRows(nodes []verifymodels.NodeResult) []nodeRowView {
	rows := []nodeRowView{}
	for _, node := range nodes {
		rows = append(rows, nodeRowView{
			ID:       builder.cleanText(node.ID),
			Kind:     builder.cleanText(node.Kind),
			Status:   reportStatusView(node.Status),
			Metrics:  builder.sortedPairs(node.Metrics),
			Failures: builder.failureTexts(node.Failures),
		})
	}
	return rows
}

// buildEdgeRows makes the L2 edge table rows.
func (builder reportViewBuilder) buildEdgeRows(edges []verifymodels.EdgeResult) []edgeRowView {
	rows := []edgeRowView{}
	for _, edge := range edges {
		rows = append(rows, edgeRowView{
			From:     builder.cleanText(edge.From),
			To:       builder.cleanText(edge.To),
			Status:   reportStatusView(edge.Status),
			Failures: builder.failureTexts(edge.Failures),
		})
	}
	return rows
}

// buildSimulation makes the L3 facts, or nil when the report has no simulation.
func (builder reportViewBuilder) buildSimulation(simulation *verifymodels.SimulationResult) *simulationView {
	if simulation == nil {
		return nil
	}
	return &simulationView{
		RunID:    builder.cleanText(simulation.RunID),
		Window:   builder.cleanText(simulation.Window),
		Ledger:   builder.sortedPairs(simulation.Ledger),
		Failures: builder.failureTexts(simulation.Failures),
	}
}

// buildCriterionRows makes the L4 criteria table rows.
func (builder reportViewBuilder) buildCriterionRows(criteria []verifymodels.CriterionResult) []criterionRowView {
	rows := []criterionRowView{}
	for _, criterion := range criteria {
		rows = append(rows, criterionRowView{
			ID:     builder.cleanText(criterion.ID),
			Status: reportStatusView(criterion.Status),
			Note:   builder.cleanText(criterion.Note),
		})
	}
	return rows
}

// sortedPairs turns a map into "name: value" texts, sorted by name.
func (builder reportViewBuilder) sortedPairs(values map[string]string) []string {
	names := []string{}
	for name := range values {
		names = append(names, name)
	}
	sort.Strings(names)

	pairs := []string{}
	for _, name := range names {
		pairs = append(pairs, builder.cleanText(name)+": "+builder.cleanText(values[name]))
	}
	return pairs
}

// failureTexts shows each failure as "<assertion>: <message>" plus " (node <id>)" when it has a node.
func (builder reportViewBuilder) failureTexts(failures []sharedmodels.CheckFailure) []string {
	texts := []string{}
	for _, failure := range failures {
		texts = append(texts, builder.failureText(failure))
	}
	return texts
}

// failureText shows one failure.
func (builder reportViewBuilder) failureText(failure sharedmodels.CheckFailure) string {
	text := builder.cleanText(failure.Message)
	if strings.TrimSpace(failure.Assertion) != "" {
		text = builder.cleanText(failure.Assertion) + ": " + text
	}
	if failure.NodeID != "" {
		text += " (node " + builder.cleanText(failure.NodeID) + ")"
	}
	return text
}

// buildAttention lists everything that is not a pass, in layer order L0-L5.
func (builder reportViewBuilder) buildAttention(report *verifymodels.VerifyReport) []AttentionItemView {
	items := []AttentionItemView{}
	for _, layer := range reportLadderLayers() {
		result, found := report.Layers[layer.ID]
		if !found {
			if reportLayerIsMandatory(report, layer.ID) {
				items = append(items, AttentionItemView{
					Subject: layer.ID + " " + layer.Name + " did not run (mandatory)",
					Status:  reportStatusView(sharedmodels.CheckStatusUnknown),
					Message: reportNoEvidenceMessage,
				})
			}
			continue
		}
		items = append(items, builder.layerAttention(layer, result)...)
	}
	return items
}

// layerAttention lists the layer itself, then its nodes, edges, simulation failures and criteria.
func (builder reportViewBuilder) layerAttention(layer reportLayerInfo, result verifymodels.LayerResult) []AttentionItemView {
	items := []AttentionItemView{}
	if reportStatusNeedsAttention(result.Status) {
		items = append(items, builder.attentionItem(layer.ID+" "+layer.Name, result.Status, nil, result.Notes))
	}
	for _, node := range result.Nodes {
		if reportStatusNeedsAttention(node.Status) {
			items = append(items, builder.attentionItem(layer.ID+" node "+builder.cleanText(node.ID), node.Status, node.Failures, nil))
		}
	}
	for _, edge := range result.Edges {
		if reportStatusNeedsAttention(edge.Status) {
			subject := layer.ID + " edge " + builder.cleanText(edge.From) + " → " + builder.cleanText(edge.To)
			items = append(items, builder.attentionItem(subject, edge.Status, edge.Failures, nil))
		}
	}
	if result.Simulation != nil {
		for _, failure := range result.Simulation.Failures {
			items = append(items, builder.attentionItem(layer.ID+" simulation", sharedmodels.CheckStatusFail, []sharedmodels.CheckFailure{failure}, nil))
		}
	}
	for _, criterion := range result.Criteria {
		if reportStatusNeedsAttention(criterion.Status) {
			items = append(items, builder.attentionItem(layer.ID+" criterion "+builder.cleanText(criterion.ID), criterion.Status, nil, []string{criterion.Note}))
		}
	}
	return items
}

// attentionItem builds one item; the message is the first failure, else the first non-blank note.
func (builder reportViewBuilder) attentionItem(subject string, status sharedmodels.CheckStatus, failures []sharedmodels.CheckFailure, notes []string) AttentionItemView {
	item := AttentionItemView{Subject: subject, Status: reportStatusView(status)}
	if len(failures) > 0 {
		item.Message = builder.failureMessage(failures[0])
		return item
	}
	for _, note := range notes {
		if strings.TrimSpace(note) != "" {
			item.Message = builder.cleanText(note)
			return item
		}
	}
	item.Message = reportNoMessageRecorded
	if shared.NormalizeCheckStatus(status) == sharedmodels.CheckStatusUnknown {
		item.Message = reportNoEvidenceMessage
	}
	return item
}

// failureMessage is the message of a failure, or its full text when the message is blank.
func (builder reportViewBuilder) failureMessage(failure sharedmodels.CheckFailure) string {
	if strings.TrimSpace(failure.Message) == "" {
		return builder.failureText(failure)
	}
	return builder.cleanText(failure.Message)
}
