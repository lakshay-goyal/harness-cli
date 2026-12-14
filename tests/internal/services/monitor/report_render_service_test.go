package monitor_test

import (
	"bytes"
	"errors"
	"html/template"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	monitor "harness_cli/internal/services/monitor"

	"harness_cli/internal/apperrors/monitorerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/verifyrepositories"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// reportRenderGoldenPath is the golden page of testutil.NewTestVerifyReport().
const reportRenderGoldenPath = "report_render_service_golden.html"

// reportRenderLatestPagePath is the page name the canonical report gets in the Forge store.
const reportRenderLatestPagePath = "reports/verify-2026-11-28T09-00.html"

// reportRenderTestSecret is built at run time so no secret-shaped text sits in the repo.
func reportRenderTestSecret() string { return "TOP" + "SECRET-" + "VALUE-1234" }

// reportRenderFixture holds a service on fake repositories and memory stores.
type reportRenderFixture struct {
	service           monitor.ReportRenderService
	forgeStore        *storage.MemoryFileStore
	projectStore      *storage.MemoryFileStore
	forgeRepository   *reportRenderFakeRepository
	projectRepository *reportRenderFakeRepository
	logOutput         *bytes.Buffer
}

// newReportRenderFixture builds the service with fake repositories and no scanner (the real one is used).
func newReportRenderFixture() *reportRenderFixture {
	fixture := &reportRenderFixture{
		forgeStore:        storage.NewMemoryFileStore(),
		projectStore:      storage.NewMemoryFileStore(),
		forgeRepository:   &reportRenderFakeRepository{},
		projectRepository: &reportRenderFakeRepository{reportsByPath: map[string]*verifymodels.VerifyReport{}},
		logOutput:         &bytes.Buffer{},
	}
	logger := slog.New(slog.NewTextHandler(fixture.logOutput, nil))
	fixture.service = monitor.NewReportRenderService(fixture.forgeRepository, fixture.projectRepository, fixture.forgeStore, fixture.projectStore, nil, logger)
	return fixture
}

// newReportRenderRealFixture builds the service on real report repositories over memory stores.
func newReportRenderRealFixture() *reportRenderFixture {
	fixture := newReportRenderFixture()
	forgeRepository := verifyrepositories.NewReportRepository(fixture.forgeStore)
	projectRepository := verifyrepositories.NewReportRepository(fixture.projectStore)
	logger := slog.New(slog.NewTextHandler(fixture.logOutput, nil))
	fixture.service = monitor.NewReportRenderService(forgeRepository, projectRepository, fixture.forgeStore, fixture.projectStore, nil, logger)
	return fixture
}

// reportRenderPage renders a report with a new fixture and returns the page text, failing on error.
func reportRenderPage(t *testing.T, report *verifymodels.VerifyReport) string {
	t.Helper()
	page, err := newReportRenderFixture().service.RenderHTML(report)
	if err != nil {
		t.Fatalf("RenderHTML returned an error: %v", err)
	}
	return string(page)
}

// reportRenderFindAttention returns the first attention item whose subject holds every part.
func reportRenderFindAttention(view monitor.ReportPageView, parts ...string) (monitor.AttentionItemView, bool) {
	for _, item := range view.Attention {
		matches := true
		for _, part := range parts {
			if !strings.Contains(item.Subject, part) {
				matches = false
			}
		}
		if matches {
			return item, true
		}
	}
	return monitor.AttentionItemView{}, false
}

// reportRenderFindSection returns the layer section with the id.
func reportRenderFindSection(view monitor.ReportPageView, layerID string) (monitor.LayerSectionView, bool) {
	for _, section := range view.LayerSections {
		if section.LayerID == layerID {
			return section, true
		}
	}
	return monitor.LayerSectionView{}, false
}

// reportRenderMinimalReport is a report with only a verdict and a workflow.
func reportRenderMinimalReport(verdict string) *verifymodels.VerifyReport {
	return &verifymodels.VerifyReport{
		SchemaVersion: verifymodels.CurrentVerifyReportSchemaVersion,
		Workflow:      "minimal",
		Verdict:       verdict,
		CreatedAt:     testutil.FixedTime,
	}
}

// T01 (R01): the embedded template parses with html/template and needs no FuncMap.
func TestReportPageTemplateParses(t *testing.T) {
	if strings.TrimSpace(assets.ReportPageTemplate) == "" {
		t.Fatalf("assets.ReportPageTemplate is empty")
	}
	if _, err := template.New("report").Parse(assets.ReportPageTemplate); err != nil {
		t.Fatalf("the report template does not parse: %v", err)
	}
}

// T02 (R01, R15): the canonical report renders to the golden page; FORGE_UPDATE_GOLDEN=1 rewrites it.
func TestRenderHTMLMatchesTheGoldenPage(t *testing.T) {
	page, err := newReportRenderFixture().service.RenderHTML(testutil.NewTestVerifyReport())
	if err != nil {
		t.Fatalf("RenderHTML returned an error: %v", err)
	}

	if os.Getenv(shared.UpdateGoldenEnvironment) == "1" {
		if err := os.WriteFile(reportRenderGoldenPath, page, 0o644); err != nil {
			t.Fatalf("could not write the golden page: %v", err)
		}
	}
	golden, err := os.ReadFile(reportRenderGoldenPath)
	if err != nil {
		t.Fatalf("could not read the golden page: %v", err)
	}
	if !bytes.Equal(page, golden) {
		t.Fatalf("the page differs from %s; run with %s=1 only if the change is on purpose", reportRenderGoldenPath, shared.UpdateGoldenEnvironment)
	}
}

// T03 (R15, E12, E21, E-C01, E-C03, E-C04): same report, same bytes, whatever the machine zone; header is UTC.
func TestRenderHTMLIsByteIdenticalForTheSameReport(t *testing.T) {
	t.Setenv("TZ", "America/New_York")
	report := testutil.NewTestVerifyReport()
	report.Layers[verifymodels.LayerL1].Nodes[0].Metrics["z"] = "1"
	report.Layers[verifymodels.LayerL1].Nodes[0].Metrics["a"] = "2"
	// 23:30 at UTC-5 is 04:30 UTC on the next day.
	report.CreatedAt = time.Date(2026, 11, 27, 23, 30, 0, 0, time.FixedZone("UTC-5", -5*60*60))

	first := reportRenderPage(t, report)
	second := reportRenderPage(t, report)

	if first != second {
		t.Fatalf("two renders of the same report differ")
	}
	if !strings.Contains(first, "2026-11-28 04:30 UTC") {
		t.Fatalf("the header does not show created_at in UTC")
	}
}

// T04 (R02): a nil report is invalid input on the field report.
func TestRenderHTMLWithNilReportReturnsInvalidInput(t *testing.T) {
	_, err := newReportRenderFixture().service.RenderHTML(nil)

	var invalidInput *sharederrors.ErrInvalidInput
	if !errors.As(err, &invalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
	if invalidInput.Field != "report" || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput {
		t.Fatalf("want field report and exit 2, got %q and %d", invalidInput.Field, sharederrors.ExitCodeFor(err))
	}
}

// T05 (R03, R04, E07, E-B01, E-B09): injected text is escaped, never active.
func TestRenderHTMLEscapesInjectedReportText(t *testing.T) {
	report := testutil.NewTestVerifyReport()
	report.Workflow = "<script>alert(1)</script>"
	report.Layers[verifymodels.LayerL1].Nodes[0].ID = `"><img src=x onerror=alert(1)>`
	report.Layers[verifymodels.LayerL1].Nodes[0].Metrics["rubric_pass"] = "javascript:alert(1)"
	layerFour := report.Layers[verifymodels.LayerL4]
	layerFour.Notes = []string{"</style><script>", "{{ .Workflow }}"}
	report.Layers[verifymodels.LayerL4] = layerFour

	page := reportRenderPage(t, report)

	for _, escaped := range []string{"&lt;script&gt;alert(1)&lt;/script&gt;", "&lt;img src=x onerror=alert(1)&gt;", "&lt;/style&gt;&lt;script&gt;"} {
		if !strings.Contains(page, escaped) {
			t.Errorf("the escaped form %q is missing from the page", escaped)
		}
	}
	for _, forbidden := range []string{"<script", "<img", `="javascript:`, `='javascript:`} {
		if strings.Contains(strings.ToLower(page), forbidden) {
			t.Errorf("the page holds %q", forbidden)
		}
	}
	if !strings.Contains(page, "{{ .Workflow }}") {
		t.Errorf("a template tag in report text must stay literal text")
	}
}

// T06 (R04): strict policy, language, charset, and no external resource.
func TestRenderHTMLIsSelfContainedWithAStrictPolicy(t *testing.T) {
	page := reportRenderPage(t, testutil.NewTestVerifyReport())

	policy := "default-src 'none'; style-src 'unsafe-inline'; img-src 'none'; base-uri 'none'; form-action 'none'"
	if !strings.Contains(page, "Content-Security-Policy") || !strings.Contains(page, policy) {
		t.Errorf("the Content-Security-Policy meta tag is missing or wrong")
	}
	if !strings.HasPrefix(page, "<!DOCTYPE html>") || !strings.Contains(page, `lang="en"`) {
		t.Errorf("the page must start with the doctype and carry lang=en")
	}
	lowerPage := strings.ToLower(page)
	if !strings.Contains(lowerPage, `charset="utf-8"`) || !strings.Contains(lowerPage, `name="viewport"`) {
		t.Errorf("the charset or viewport meta tag is missing")
	}
	for _, forbidden := range []string{"src=", "href=http", "<link", "<script"} {
		if strings.Contains(lowerPage, forbidden) {
			t.Errorf("the page holds %q", forbidden)
		}
	}
}

// T07 (R05, E08, E09, E10): secrets are redacted, control and bidi characters become a space, UTF-8 stays.
func TestRenderHTMLRedactsSecretsAndStripsControlCharacters(t *testing.T) {
	scanner := &reportRenderFakeSecretScanner{secret: reportRenderTestSecret()}
	fixture := newReportRenderFixture()
	service := monitor.NewReportRenderService(fixture.forgeRepository, fixture.projectRepository, fixture.forgeStore, fixture.projectStore, scanner, slog.New(slog.NewTextHandler(fixture.logOutput, nil)))
	report := testutil.NewTestVerifyReport()
	report.Workflow = "café-posts"
	layerFour := report.Layers[verifymodels.LayerL4]
	layerFour.Notes = []string{"token " + reportRenderTestSecret() + " leaked", "red\x1b[31mtext", "flip\u202eme"}
	report.Layers[verifymodels.LayerL4] = layerFour

	pageBytes, err := service.RenderHTML(report)
	if err != nil {
		t.Fatalf("RenderHTML returned an error: %v", err)
	}
	page := string(pageBytes)

	if strings.Contains(page, reportRenderTestSecret()) || !strings.Contains(page, sharedmodels.SecretRedactionMarker) {
		t.Errorf("the secret must be replaced by the redaction marker")
	}
	if strings.Contains(page, "\x1b") || strings.Contains(page, "\u202e") {
		t.Errorf("control and bidi characters must be removed")
	}
	if !strings.Contains(page, "red [31mtext") || !strings.Contains(page, "flip me") {
		t.Errorf("each removed character must become one space")
	}
	if !strings.Contains(page, "café-posts") {
		t.Errorf("unicode text must be kept as UTF-8")
	}
}

// T08 (R06, R14, E23): header time, mandatory layers and costs.
func TestBuildReportPageViewFormatsHeaderAndCosts(t *testing.T) {
	view := monitor.BuildReportPageView(testutil.NewTestVerifyReport())
	if view.Workflow != "x-scheduled-posts" || view.SpecHash != "9f2c" {
		t.Errorf("workflow and spec hash not copied: %q %q", view.Workflow, view.SpecHash)
	}
	if view.CreatedAt != "2026-11-28 09:00 UTC" {
		t.Errorf("created at = %q", view.CreatedAt)
	}
	if !strings.Contains(view.MandatoryLayers, "L0") || !strings.Contains(view.MandatoryLayers, "L4") {
		t.Errorf("mandatory layers = %q", view.MandatoryLayers)
	}
	if view.BuildCost != "$1.42" || view.MonthlyCost != "$3.10 / month" {
		t.Errorf("costs = %q and %q", view.BuildCost, view.MonthlyCost)
	}

	empty := monitor.BuildReportPageView(reportRenderMinimalReport(verifymodels.VerdictBlocked))
	if empty.MandatoryLayers != "none recorded" {
		t.Errorf("empty mandatory layers = %q", empty.MandatoryLayers)
	}
	zeroCost := reportRenderMinimalReport(verifymodels.VerdictPass)
	zeroCost.Cost = verifymodels.ReportCost{BuildUSD: 0, ProjectedRunUSDMonth: 3.1}
	zeroView := monitor.BuildReportPageView(zeroCost)
	if zeroView.BuildCost != "$0.00" || zeroView.MonthlyCost != "$3.10 / month" {
		t.Errorf("zero costs = %q and %q", zeroView.BuildCost, zeroView.MonthlyCost)
	}
}

// T09 (R07, E05, E-A04): banners for every non-passing verdict, and for unknown or blank ones.
func TestBuildReportPageViewShowsABannerForNonPassingVerdicts(t *testing.T) {
	cases := []struct {
		verdict     string
		showBanner  bool
		word        string
		meaning     string
		verdictName string
	}{
		{verifymodels.VerdictPass, false, "pass", "", "pass"},
		{verifymodels.VerdictPassWithWarnings, false, "pass with warnings", "", "pass_with_warnings"},
		{verifymodels.VerdictFail, true, "fail", "a check failed; see Needs attention", "fail"},
		{verifymodels.VerdictBlocked, true, "blocked", "a mandatory layer is unknown, missing or skipped; a human must look", "blocked"},
		{verifymodels.VerdictError, true, "error", "an infrastructure error stopped a mandatory layer; retry", "error"},
		{"shipped", true, "unknown", "the verdict is not recognised; treat it as not passed", "shipped"},
		{"", true, "unknown", "the verdict is not recognised; treat it as not passed", "blank"},
	}
	for _, testCase := range cases {
		t.Run(testCase.verdictName, func(t *testing.T) {
			view := monitor.BuildReportPageView(reportRenderMinimalReport(testCase.verdict))
			if view.ShowBanner != testCase.showBanner || view.VerdictMeaning != testCase.meaning {
				t.Errorf("banner = %v %q, want %v %q", view.ShowBanner, view.VerdictMeaning, testCase.showBanner, testCase.meaning)
			}
			if view.Verdict.Word != testCase.word {
				t.Errorf("verdict word = %q, want %q", view.Verdict.Word, testCase.word)
			}
		})
	}
}

// T10 (R08): the judge fallback warning shows only when the judge fell back.
func TestRenderHTMLShowsJudgeFallbackWarningOnlyWhenFellBack(t *testing.T) {
	warning := "The codex judge was not available, so the core model judged this report (fell_back: true). Judge scores may be less independent; check them by hand."
	report := testutil.NewTestVerifyReport()

	report.JudgeFellBack = true
	if !strings.Contains(reportRenderPage(t, report), warning) {
		t.Errorf("the fallback warning is missing")
	}
	report.JudgeFellBack = false
	if strings.Contains(reportRenderPage(t, report), "codex judge was not available") {
		t.Errorf("the fallback warning must be absent when the judge did not fall back")
	}
}

// T11 (R09, E01-E04): everything that is not a pass is listed, in layer order.
func TestBuildReportPageViewListsEverythingThatNeedsAttention(t *testing.T) {
	report := testutil.NewTestVerifyReport()
	report.Verdict = verifymodels.VerdictBlocked
	report.MandatoryLayers = []string{verifymodels.LayerL0, verifymodels.LayerL1, verifymodels.LayerL2, verifymodels.LayerL3, verifymodels.LayerL4}
	delete(report.Layers, verifymodels.LayerL3)
	layerOne := report.Layers[verifymodels.LayerL1]
	layerOne.Nodes = append(layerOne.Nodes,
		verifymodels.NodeResult{ID: "weirdnode", Kind: "llm", Status: "weird"},
		verifymodels.NodeResult{ID: "badnode", Kind: "llm", Status: sharedmodels.CheckStatusFail, Failures: []sharedmodels.CheckFailure{{Assertion: "schema", Message: "bad shape"}}},
	)
	layerOne.Nodes[0].Status = sharedmodels.CheckStatusUnknown
	report.Layers[verifymodels.LayerL1] = layerOne
	report.Layers[verifymodels.LayerL2] = verifymodels.LayerResult{Status: sharedmodels.CheckStatusFail, Edges: []verifymodels.EdgeResult{{From: "draft", To: "publish", Status: sharedmodels.CheckStatusErrorInfra}}}
	layerFour := report.Layers[verifymodels.LayerL4]
	layerFour.Criteria = append(layerFour.Criteria, verifymodels.CriterionResult{ID: "SC9", Status: sharedmodels.CheckStatusUnknown})
	report.Layers[verifymodels.LayerL4] = layerFour

	view := monitor.BuildReportPageView(report)

	draft, found := reportRenderFindAttention(view, "L1", "draft")
	if !found || draft.Status.Word != "unknown" || draft.Message != "no evidence; unknown is never a pass" {
		t.Errorf("unknown node draft not listed correctly: %+v found=%v", draft, found)
	}
	if weird, found := reportRenderFindAttention(view, "weirdnode"); !found || weird.Status.Word != "unknown" {
		t.Errorf("a node with an unrecognised status must be listed as unknown")
	}
	if bad, found := reportRenderFindAttention(view, "badnode"); !found || bad.Message != "bad shape" {
		t.Errorf("a failing node must show its first failure message")
	}
	if _, found := reportRenderFindAttention(view, "draft", "publish"); !found {
		t.Errorf("the failing edge is not listed")
	}
	if _, found := reportRenderFindAttention(view, "SC9"); !found {
		t.Errorf("the unknown criterion is not listed")
	}
	if _, found := reportRenderFindAttention(view, "SC3"); found {
		t.Errorf("a warn criterion must not be listed")
	}
	missing, found := reportRenderFindAttention(view, "L3 Simulation did not run (mandatory)")
	if !found || missing.Status.Word != "unknown" {
		t.Errorf("the missing mandatory layer L3 must be listed as unknown")
	}
	reportRenderAssertAttentionOrder(t, view)
}

// reportRenderAssertAttentionOrder checks the layer prefix of every attention subject never goes back.
func reportRenderAssertAttentionOrder(t *testing.T, view monitor.ReportPageView) {
	t.Helper()
	lastLayer := ""
	for _, item := range view.Attention {
		if len(item.Subject) < 2 || item.Subject[0] != 'L' {
			continue
		}
		layerID := item.Subject[:2]
		if layerID < lastLayer {
			t.Errorf("attention items are not in layer order: %s after %s", layerID, lastLayer)
		}
		lastLayer = layerID
	}
}

// T11 (R09, E01) part 2: the verdict item and the all-clear sentence.
func TestBuildReportPageViewAttentionForVerdictsWithoutItems(t *testing.T) {
	blocked := monitor.BuildReportPageView(reportRenderMinimalReport(verifymodels.VerdictBlocked))
	if len(blocked.Attention) != 1 || !strings.HasPrefix(blocked.Attention[0].Subject, "Verdict blocked") && !strings.HasPrefix(blocked.Attention[0].Message, "Verdict blocked") {
		t.Errorf("a blocked report with no items must hold the one verdict item, got %+v", blocked.Attention)
	}
	passing := monitor.BuildReportPageView(testutil.NewTestVerifyReport())
	if len(passing.Attention) != 0 {
		t.Errorf("the canonical report has nothing that needs attention, got %+v", passing.Attention)
	}
	page := reportRenderPage(t, testutil.NewTestVerifyReport())
	if !strings.Contains(page, "Nothing needs attention.") {
		t.Errorf("a passing page must say Nothing needs attention.")
	}
	blockedPage := reportRenderPage(t, reportRenderMinimalReport(verifymodels.VerdictBlocked))
	if strings.Contains(blockedPage, "Nothing needs attention.") {
		t.Errorf("a blocked page must never say Nothing needs attention.")
	}
}

// T11 (R09) part 3: simulation failures are listed.
func TestBuildReportPageViewListsSimulationFailures(t *testing.T) {
	report := testutil.NewTestVerifyReport()
	layerThree := report.Layers[verifymodels.LayerL3]
	layerThree.Status = sharedmodels.CheckStatusFail
	layerThree.Simulation.Failures = []sharedmodels.CheckFailure{{Assertion: "no_duplicate_effects", Message: "2 duplicates"}}
	report.Layers[verifymodels.LayerL3] = layerThree

	view := monitor.BuildReportPageView(report)

	if _, found := reportRenderFindAttention(view, "L3"); !found {
		t.Errorf("the simulation failure is not listed")
	}
}

// T12 (R10, E01, E02): six ladder rows in order, with the summaries of the spec.
func TestBuildReportPageViewAlwaysHasSixLadderRows(t *testing.T) {
	empty := monitor.BuildReportPageView(reportRenderMinimalReport(verifymodels.VerdictBlocked))
	wantIDs := []string{"L0", "L1", "L2", "L3", "L4", "L5"}
	if len(empty.Ladder) != 6 {
		t.Fatalf("ladder rows = %d, want 6", len(empty.Ladder))
	}
	for index, row := range empty.Ladder {
		if row.LayerID != wantIDs[index] || row.Status.Word != "not run" || row.Mandatory != "no" {
			t.Errorf("row %d = %+v", index, row)
		}
	}

	report := testutil.NewTestVerifyReport()
	report.MandatoryLayers = append(report.MandatoryLayers, verifymodels.LayerL2)
	view := monitor.BuildReportPageView(report)
	if view.Ladder[2].Status.ClassName != "status-unknown" || view.Ladder[2].Mandatory != "yes" {
		t.Errorf("a missing mandatory layer must be status-unknown: %+v", view.Ladder[2])
	}
	if view.Ladder[5].Status.ClassName != "status-skipped" {
		t.Errorf("a missing optional layer must be status-skipped: %+v", view.Ladder[5])
	}
	reportRenderAssertSummaries(t, view)
}

// reportRenderAssertSummaries checks the ladder summaries of the canonical report.
func reportRenderAssertSummaries(t *testing.T, view monitor.ReportPageView) {
	t.Helper()
	if view.Ladder[0].Name != "Spec lint" || view.Ladder[0].Summary != "14 rules" {
		t.Errorf("L0 row = %+v", view.Ladder[0])
	}
	if view.Ladder[1].Name != "Node tests and evals" || view.Ladder[1].Summary != "3/3 nodes pass" {
		t.Errorf("L1 row = %+v", view.Ladder[1])
	}
	if view.Ladder[3].Name != "Simulation" || view.Ladder[3].Summary != "window 7d" {
		t.Errorf("L3 row = %+v", view.Ladder[3])
	}
	if view.Ladder[4].Name != "Intent conformance" || !strings.Contains(view.Ladder[4].Summary, "/2 criteria pass") || !strings.Contains(view.Ladder[4].Summary, "judge–human agreement 0.88") {
		t.Errorf("L4 row = %+v", view.Ladder[4])
	}
}

// T13 (R11, E06, E13): sections with sorted metrics, failure text form and nil handling.
func TestBuildReportPageViewBuildsLayerSections(t *testing.T) {
	report := testutil.NewTestVerifyReport()
	layerOne := report.Layers[verifymodels.LayerL1]
	layerOne.Nodes[0].Metrics = map[string]string{"z": "1", "a": "2"}
	layerOne.Nodes[1].Failures = []sharedmodels.CheckFailure{
		{Assertion: "kills", Message: "mutant lived", NodeID: "guard"},
		{Assertion: "", Message: "only a message"},
	}
	report.Layers[verifymodels.LayerL1] = layerOne
	report.Layers[verifymodels.LayerL2] = verifymodels.LayerResult{Status: sharedmodels.CheckStatusPass, Edges: []verifymodels.EdgeResult{{From: "draft", To: "publish", Status: sharedmodels.CheckStatusPass}}}
	layerFive := verifymodels.LayerResult{Status: sharedmodels.CheckStatusPass, Notes: []string{"first", "second"}}
	report.Layers[verifymodels.LayerL5] = layerFive

	view := monitor.BuildReportPageView(report)

	layerSection, found := reportRenderFindSection(view, "L1")
	if !found || layerSection.Name != "Node tests and evals" || len(layerSection.Nodes) != 3 {
		t.Fatalf("L1 section wrong: %+v found=%v", layerSection, found)
	}
	if got := strings.Join(layerSection.Nodes[0].Metrics, "|"); got != "a: 2|z: 1" {
		t.Errorf("metrics = %q, want sorted a: 2|z: 1", got)
	}
	if got := strings.Join(layerSection.Nodes[1].Failures, "|"); got != "kills: mutant lived (node guard)|only a message" {
		t.Errorf("failures = %q", got)
	}
	edgeSection, found := reportRenderFindSection(view, "L2")
	if !found || len(edgeSection.Edges) != 1 || edgeSection.Edges[0].From != "draft" || edgeSection.Edges[0].To != "publish" {
		t.Errorf("L2 section wrong: %+v", edgeSection)
	}
	simulationSection, found := reportRenderFindSection(view, "L3")
	if !found || simulationSection.Simulation == nil || simulationSection.Simulation.Window != "7d" {
		t.Fatalf("L3 section wrong: %+v", simulationSection)
	}
	if got := strings.Join(simulationSection.Simulation.Ledger, "|"); got != "duplicates: 0|failures_notified: 2/2|posts: 15" {
		t.Errorf("ledger = %q", got)
	}
	intentSection, found := reportRenderFindSection(view, "L4")
	if !found || len(intentSection.Criteria) != 2 || intentSection.Agreement != "0.88" {
		t.Errorf("L4 section wrong: %+v", intentSection)
	}
	noteSection, found := reportRenderFindSection(view, "L5")
	if !found || strings.Join(noteSection.Notes, "|") != "first|second" {
		t.Errorf("L5 section wrong: %+v", noteSection)
	}
	if _, found := reportRenderFindSection(view, "L0"); found {
		t.Errorf("a layer without details must have no section")
	}
}

// T13 (R11, E06) part 2 (E-A07, E-A08, E-A09): nil simulation, nil and zero agreement, nil collections.
func TestBuildReportPageViewHandlesMissingDetails(t *testing.T) {
	report := reportRenderMinimalReport(verifymodels.VerdictPass)
	report.Layers = map[string]verifymodels.LayerResult{
		verifymodels.LayerL3: {Status: sharedmodels.CheckStatusPass, Notes: []string{"only a note"}},
		verifymodels.LayerL4: {Status: sharedmodels.CheckStatusPass, Notes: []string{"note"}},
		verifymodels.LayerL1: {Status: sharedmodels.CheckStatusPass, Nodes: []verifymodels.NodeResult{{ID: "n", Kind: "llm", Status: sharedmodels.CheckStatusPass}}},
	}

	view := monitor.BuildReportPageView(report)

	if section, _ := reportRenderFindSection(view, "L3"); section.Simulation != nil {
		t.Errorf("a nil simulation must give no simulation block")
	}
	if section, found := reportRenderFindSection(view, "L4"); !found || section.Agreement != "not measured" {
		t.Errorf("L4 with a nil agreement must say not measured: %+v", section)
	}
	if section, _ := reportRenderFindSection(view, "L1"); section.Agreement != "" {
		t.Errorf("only L4 may carry an agreement, got %q", section.Agreement)
	}
	if section, _ := reportRenderFindSection(view, "L1"); len(section.Nodes[0].Metrics) != 0 || len(section.Nodes[0].Failures) != 0 {
		t.Errorf("nil metrics and failures must give empty lists")
	}
}

// T14 (R12, E03, E04): every status has a symbol and a word, and the symbol is hidden from screen readers.
func TestStatusViewGivesASymbolAndWordForEveryStatus(t *testing.T) {
	cases := []struct {
		status    sharedmodels.CheckStatus
		symbol    string
		word      string
		className string
	}{
		{sharedmodels.CheckStatusPass, "✔", "pass", "status-pass"},
		{sharedmodels.CheckStatusWarn, "⚠", "warn", "status-warn"},
		{sharedmodels.CheckStatusFail, "✖", "fail", "status-fail"},
		{sharedmodels.CheckStatusErrorInfra, "⛔", "infra error", "status-error"},
		{sharedmodels.CheckStatusUnknown, "?", "unknown", "status-unknown"},
		{"weird", "?", "unknown", "status-unknown"},
		{sharedmodels.CheckStatusSkipped, "–", "skipped", "status-skipped"},
	}
	for _, testCase := range cases {
		t.Run(string(testCase.status), func(t *testing.T) {
			report := reportRenderMinimalReport(verifymodels.VerdictPass)
			report.Layers = map[string]verifymodels.LayerResult{verifymodels.LayerL1: {Status: sharedmodels.CheckStatusPass, Nodes: []verifymodels.NodeResult{{ID: "n", Kind: "llm", Status: testCase.status}}}}

			section, _ := reportRenderFindSection(monitor.BuildReportPageView(report), "L1")

			got := section.Nodes[0].Status
			if got.Symbol != testCase.symbol || got.Word != testCase.word || got.ClassName != testCase.className {
				t.Errorf("status %q = %+v, want %s %s %s", testCase.status, got, testCase.symbol, testCase.word, testCase.className)
			}
		})
	}
	if !strings.Contains(reportRenderPage(t, testutil.NewTestVerifyReport()), `aria-hidden="true"`) {
		t.Errorf("the status symbol must be marked aria-hidden")
	}
}

// T15 (R13): captions, scoped headers, one h1.
func TestRenderHTMLTablesHaveCaptionsAndScopedHeaders(t *testing.T) {
	page := reportRenderPage(t, testutil.NewTestVerifyReport())

	tableCount := strings.Count(page, "<table")
	if tableCount == 0 || tableCount != strings.Count(page, "<caption") {
		t.Errorf("every table needs a caption: %d tables, %d captions", tableCount, strings.Count(page, "<caption"))
	}
	headerCells := len(regexp.MustCompile(`<th[\s>]`).FindAllString(page, -1))
	scopedCells := len(regexp.MustCompile(`<th[^>]*scope="(col|row)"`).FindAllString(page, -1))
	if headerCells == 0 || headerCells != scopedCells {
		t.Errorf("every th needs a scope: %d cells, %d scoped", headerCells, scopedCells)
	}
	if strings.Count(page, `scope="col"`) < tableCount {
		t.Errorf("every table needs scope=col header cells")
	}
	if strings.Count(page, "<h1") != 1 {
		t.Errorf("the page needs exactly one h1")
	}
}

// T16 (R16, R20, R21): no flags renders the latest Forge-store report next to the reports.
func TestRenderReportFileWritesTheLatestReportNextToTheReports(t *testing.T) {
	fixture := newReportRenderFixture()
	fixture.forgeRepository.latestReport = testutil.NewTestVerifyReport()

	result, err := fixture.service.RenderReportFile(monitor.ReportRenderOptions{})

	if err != nil {
		t.Fatalf("RenderReportFile returned an error: %v", err)
	}
	if result.OutputPath != reportRenderLatestPagePath || result.DisplayPath != filepath.Join(fixture.forgeStore.RootDirectory(), reportRenderLatestPagePath) || result.Verdict != verifymodels.VerdictPassWithWarnings {
		t.Errorf("result = %+v", result)
	}
	page, err := fixture.forgeStore.ReadFile(reportRenderLatestPagePath)
	if err != nil || !strings.HasPrefix(string(page), "<!DOCTYPE html>") {
		t.Errorf("the page was not written to the Forge store: %v", err)
	}
	if fixture.forgeRepository.latestCalls != 1 || len(fixture.projectRepository.findPaths) != 0 {
		t.Errorf("wrong repository calls: latest=%d find=%v", fixture.forgeRepository.latestCalls, fixture.projectRepository.findPaths)
	}
	logText := fixture.logOutput.String()
	if !strings.Contains(logText, reportRenderLatestPagePath) || !strings.Contains(logText, verifymodels.VerdictPassWithWarnings) {
		t.Errorf("the info line must hold the path and verdict, got %q", logText)
	}
}

// T17 (R17, R20, E22): a given report gets a sibling page in the project store.
func TestRenderReportFileWritesAGivenReportAsASiblingPage(t *testing.T) {
	fixture := newReportRenderFixture()
	reportPath := ".forge/reports/verify-2026-11-28T09-00.json"
	fixture.projectRepository.reportsByPath[reportPath] = testutil.NewTestVerifyReport()

	result, err := fixture.service.RenderReportFile(monitor.ReportRenderOptions{ReportFile: reportPath, ReportFileGiven: true})

	if err != nil {
		t.Fatalf("RenderReportFile returned an error: %v", err)
	}
	wantPath := ".forge/reports/verify-2026-11-28T09-00.html"
	if result.OutputPath != wantPath {
		t.Errorf("output path = %q, want %q", result.OutputPath, wantPath)
	}
	if exists, _ := fixture.projectStore.FileExists(wantPath); !exists {
		t.Errorf("the page is not in the project store")
	}
	if fixture.forgeRepository.latestCalls != 0 {
		t.Errorf("the Forge repository must not be asked when --file is given")
	}
}

// T36 (R20, E-E02, E-E03): only the final .json becomes .html, and spaces in the path are kept.
func TestRenderReportFileSiblingPageKeepsOddPaths(t *testing.T) {
	cases := map[string]string{
		"x.json.json":         "x.json.html",
		"./x.json":            "./x.html",
		"my reports/a b.json": "my reports/a b.html",
	}
	for reportPath, wantPath := range cases {
		t.Run(reportPath, func(t *testing.T) {
			fixture := newReportRenderFixture()
			fixture.projectRepository.reportsByPath[reportPath] = testutil.NewTestVerifyReport()

			result, err := fixture.service.RenderReportFile(monitor.ReportRenderOptions{ReportFile: reportPath, ReportFileGiven: true})

			if err != nil {
				t.Fatalf("%q: %v", reportPath, err)
			}
			if result.OutputPath != wantPath {
				t.Errorf("%q: output path = %q, want %q", reportPath, result.OutputPath, wantPath)
			}
		})
	}
}

// T18 (R20, E-E05): --out wins, with or without --file, and replaces an older page.
func TestRenderReportFileWritesToTheOutPath(t *testing.T) {
	fixture := newReportRenderFixture()
	fixture.forgeRepository.latestReport = testutil.NewTestVerifyReport()
	if err := fixture.projectStore.WriteFile("out/page.html", []byte("old page")); err != nil {
		t.Fatalf("setup: %v", err)
	}

	result, err := fixture.service.RenderReportFile(monitor.ReportRenderOptions{OutputFile: "out/page.html", OutputFileGiven: true})

	if err != nil || result.OutputPath != "out/page.html" {
		t.Fatalf("result = %+v, err = %v", result, err)
	}
	page, _ := fixture.projectStore.ReadFile("out/page.html")
	if strings.Contains(string(page), "old page") || !strings.HasPrefix(string(page), "<!DOCTYPE html>") {
		t.Errorf("the old page must be replaced")
	}
	if exists, _ := fixture.forgeStore.FileExists(reportRenderLatestPagePath); exists {
		t.Errorf("nothing may be written to the Forge store when --out is given")
	}

	fileFixture := newReportRenderFixture()
	fileFixture.projectRepository.reportsByPath["r/a.json"] = testutil.NewTestVerifyReport()
	fileResult, err := fileFixture.service.RenderReportFile(monitor.ReportRenderOptions{ReportFile: "r/a.json", ReportFileGiven: true, OutputFile: "elsewhere/b.html", OutputFileGiven: true})
	if err != nil || fileResult.OutputPath != "elsewhere/b.html" {
		t.Errorf("--file with --out: %+v, %v", fileResult, err)
	}
}

// T19 (R19, E14, E-E01, E-E02, E-E07): bad paths fail before anything is read.
func TestRenderReportFileRejectsBadPaths(t *testing.T) {
	cases := []struct {
		name    string
		options monitor.ReportRenderOptions
		field   string
	}{
		{"absolute file", monitor.ReportRenderOptions{ReportFile: "/etc/x.json", ReportFileGiven: true}, "file"},
		{"parent file", monitor.ReportRenderOptions{ReportFile: "../x.json", ReportFileGiven: true}, "file"},
		{"wrong file extension", monitor.ReportRenderOptions{ReportFile: "r.txt", ReportFileGiven: true}, "file"},
		{"uppercase extension", monitor.ReportRenderOptions{ReportFile: "r.JSON", ReportFileGiven: true}, "file"},
		{"blank file", monitor.ReportRenderOptions{ReportFile: "", ReportFileGiven: true}, "file"},
		{"spaces file", monitor.ReportRenderOptions{ReportFile: "  ", ReportFileGiven: true}, "file"},
		{"parent out", monitor.ReportRenderOptions{OutputFile: "a/../../b.html", OutputFileGiven: true}, "out"},
		{"wrong out extension", monitor.ReportRenderOptions{OutputFile: "page.htm", OutputFileGiven: true}, "out"},
		{"absolute out", monitor.ReportRenderOptions{OutputFile: "/tmp/p.html", OutputFileGiven: true}, "out"},
		{"blank out", monitor.ReportRenderOptions{OutputFile: "", OutputFileGiven: true}, "out"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newReportRenderFixture()
			fixture.forgeRepository.latestReport = testutil.NewTestVerifyReport()

			_, err := fixture.service.RenderReportFile(testCase.options)

			var invalidInput *sharederrors.ErrInvalidInput
			if !errors.As(err, &invalidInput) || invalidInput.Field != testCase.field {
				t.Fatalf("want ErrInvalidInput field %s, got %v", testCase.field, err)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput {
				t.Errorf("exit code = %d, want 2", sharederrors.ExitCodeFor(err))
			}
			if fixture.forgeRepository.latestCalls != 0 || len(fixture.projectRepository.findPaths) != 0 {
				t.Errorf("nothing may be read before the paths are checked")
			}
		})
	}
}

// T20 (R16, R17, E15, E16, E-F01): no report is exit 3, for an empty store, a missing folder and a missing file.
func TestRenderReportFileWithoutAReportReturnsNotFound(t *testing.T) {
	fixture := newReportRenderFixture()
	_, err := fixture.service.RenderReportFile(monitor.ReportRenderOptions{})
	var notFound *monitorerrors.ErrReportNotFound
	if !errors.As(err, &notFound) || notFound.Directory != "reports" || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeNotFound {
		t.Errorf("no reports: want ErrReportNotFound reports exit 3, got %v", err)
	}

	realFixture := newReportRenderRealFixture()
	_, err = realFixture.service.RenderReportFile(monitor.ReportRenderOptions{})
	if !errors.As(err, &notFound) || notFound.Directory != "reports" {
		t.Errorf("a missing reports folder must be not found, got %v", err)
	}

	_, err = fixture.service.RenderReportFile(monitor.ReportRenderOptions{ReportFile: "missing.json", ReportFileGiven: true})
	if !errors.As(err, &notFound) || notFound.Directory != "missing.json" || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeNotFound {
		t.Errorf("missing file: want ErrReportNotFound naming the path, got %v", err)
	}
}

// T21 (R18, E17, E18, E-F03, E-F04): version errors pass through, other load errors are wrapped.
func TestRenderReportFileMapsLoadErrors(t *testing.T) {
	fixture := newReportRenderRealFixture()
	if err := fixture.projectStore.WriteFile("v2.json", []byte(`{"schema_version":2}`)); err != nil {
		t.Fatalf("setup: %v", err)
	}
	_, err := fixture.service.RenderReportFile(monitor.ReportRenderOptions{ReportFile: "v2.json", ReportFileGiven: true})
	var unsupported *monitorerrors.ErrUnsupportedReportVersion
	if !errors.As(err, &unsupported) || unsupported.Found != 2 || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
		t.Errorf("want ErrUnsupportedReportVersion for version 2, got %v", err)
	}
	if _, isVersionError := err.(*monitorerrors.ErrUnsupportedReportVersion); !isVersionError { //nolint:errorlint // the test checks the error is returned unwrapped
		t.Errorf("the version error must be returned unchanged, not wrapped, got %T", err)
	}

	for name, content := range map[string]string{"bad.json": "{bad", "empty.json": ""} {
		t.Run(name, func(t *testing.T) {
			if err := fixture.projectStore.WriteFile(name, []byte(content)); err != nil {
				t.Fatalf("setup: %v", err)
			}
			_, err := fixture.service.RenderReportFile(monitor.ReportRenderOptions{ReportFile: name, ReportFileGiven: true})
			var loading *monitorerrors.ErrLoadingReport
			if !errors.As(err, &loading) || loading.Path != name || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
				t.Errorf("%s: want ErrLoadingReport with the path, got %v", name, err)
			}
		})
	}
}

// T37 (R18, E-F04): JSON null must not panic and must not give a page.
func TestRenderReportFileWithNullJSONReturnsAnError(t *testing.T) {
	fixture := newReportRenderRealFixture()
	if err := fixture.projectStore.WriteFile("null.json", []byte("null")); err != nil {
		t.Fatalf("setup: %v", err)
	}

	_, err := fixture.service.RenderReportFile(monitor.ReportRenderOptions{ReportFile: "null.json", ReportFileGiven: true})

	if err == nil {
		t.Fatalf("a null report must be an error")
	}
	if exists, _ := fixture.projectStore.FileExists("null.html"); exists {
		t.Errorf("no page may be written for a null report")
	}
}

// T38 (R18, E-F05): a corrupt newest report is an error; an older good report is never shown instead.
func TestRenderReportFileNeverFallsBackToAnOlderReport(t *testing.T) {
	fixture := newReportRenderRealFixture()
	older := testutil.NewTestVerifyReport()
	olderPath, err := verifyrepositories.NewReportRepository(fixture.forgeStore).SaveReport(older)
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	if err := fixture.forgeStore.WriteFile("reports/verify-2026-12-01T09-00.json", []byte("{bad")); err != nil {
		t.Fatalf("setup: %v", err)
	}

	_, err = fixture.service.RenderReportFile(monitor.ReportRenderOptions{})

	var loading *monitorerrors.ErrLoadingReport
	if !errors.As(err, &loading) {
		t.Fatalf("want ErrLoadingReport for the corrupt newest report, got %v", err)
	}
	if exists, _ := fixture.forgeStore.FileExists(strings.TrimSuffix(olderPath, ".json") + ".html"); exists {
		t.Errorf("the older report must not be rendered")
	}
}

// T22 (R21, E19, E-D01): a failing write is logged and returned as ErrSavingReportPage.
func TestRenderReportFileReturnsSavingErrorWhenWriteFails(t *testing.T) {
	fixture := newReportRenderFixture()
	fixture.forgeRepository.latestReport = testutil.NewTestVerifyReport()
	logger := slog.New(slog.NewTextHandler(fixture.logOutput, nil))
	service := monitor.NewReportRenderService(fixture.forgeRepository, fixture.projectRepository, testutil.FailingFileStore{}, fixture.projectStore, nil, logger)

	_, err := service.RenderReportFile(monitor.ReportRenderOptions{})

	var saving *monitorerrors.ErrSavingReportPage
	if !errors.As(err, &saving) || saving.Path != reportRenderLatestPagePath {
		t.Fatalf("want ErrSavingReportPage with the path, got %v", err)
	}
	if !errors.Is(err, testutil.ErrDiskFull) || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
		t.Errorf("the cause must be kept and the exit code must be 1")
	}
	if !strings.Contains(fixture.logOutput.String(), "level=ERROR") {
		t.Errorf("the failure must be logged as an error, got %q", fixture.logOutput.String())
	}
}

// T29 (R10, E-A05, E-A06): unknown layer ids, and mandatory ids outside L0-L5, never break the ladder.
func TestBuildReportPageViewIgnoresLayerIdsOutsideTheLadder(t *testing.T) {
	report := testutil.NewTestVerifyReport()
	report.Layers["L9"] = verifymodels.LayerResult{Status: sharedmodels.CheckStatusFail}
	report.Layers["l1"] = verifymodels.LayerResult{Status: sharedmodels.CheckStatusFail}
	report.MandatoryLayers = append(report.MandatoryLayers, "L9", "", "L1")

	view := monitor.BuildReportPageView(report)

	wantIDs := []string{"L0", "L1", "L2", "L3", "L4", "L5"}
	if len(view.Ladder) != 6 {
		t.Fatalf("ladder rows = %d, want 6", len(view.Ladder))
	}
	for index, row := range view.Ladder {
		if row.LayerID != wantIDs[index] {
			t.Errorf("row %d is %q, want %q", index, row.LayerID, wantIDs[index])
		}
	}
	if view.Ladder[1].Status.Word != "pass" {
		t.Errorf("L1 must keep its own result, got %+v", view.Ladder[1].Status)
	}
}

// T30 (R11, E-A09): agreement formatting, and zero is not the same as unset.
func TestBuildReportPageViewFormatsAgreementWithTwoDecimals(t *testing.T) {
	cases := []struct {
		value float64
		want  string
	}{{0.875, "0.88"}, {0, "0.00"}, {1, "1.00"}}
	for _, testCase := range cases {
		report := reportRenderMinimalReport(verifymodels.VerdictPass)
		agreement := testCase.value
		report.Layers = map[string]verifymodels.LayerResult{verifymodels.LayerL4: {Status: sharedmodels.CheckStatusPass, JudgeHumanAgreement: &agreement}}

		section, found := reportRenderFindSection(monitor.BuildReportPageView(report), "L4")

		if !found || section.Agreement != testCase.want {
			t.Errorf("agreement %v = %q, want %q", testCase.value, section.Agreement, testCase.want)
		}
	}
}

// T31 (R05, E-B03): DEL, C1 and carriage return are control characters too; newline and tab stay.
func TestBuildReportPageViewStripsEveryControlCharacter(t *testing.T) {
	report := testutil.NewTestVerifyReport()
	layerOne := report.Layers[verifymodels.LayerL1]
	layerOne.Nodes[0].Failures = []sharedmodels.CheckFailure{{Assertion: "a", Message: "x\x7fy\u0085z\rw\nline\ttab"}}
	layerOne.Nodes[0].Status = sharedmodels.CheckStatusFail
	report.Layers[verifymodels.LayerL1] = layerOne

	section, _ := reportRenderFindSection(monitor.BuildReportPageView(report), "L1")

	if got := section.Nodes[0].Failures[0]; got != "a: x y z w\nline\ttab" {
		t.Errorf("failure text = %q", got)
	}
}

// T32 (R05, E-B02, E-B05): every report field is redacted, and redaction sees the text before the strip.
func TestRenderHTMLRedactsEveryReportField(t *testing.T) {
	secret := reportRenderTestSecret()
	scanner := &reportRenderFakeSecretScanner{secret: secret}
	fixture := newReportRenderFixture()
	service := monitor.NewReportRenderService(fixture.forgeRepository, fixture.projectRepository, fixture.forgeStore, fixture.projectStore, scanner, slog.New(slog.NewTextHandler(fixture.logOutput, nil)))
	agreement := 0.5
	report := &verifymodels.VerifyReport{
		SchemaVersion: 1, Workflow: "w" + secret, SpecHash: "h" + secret, Verdict: verifymodels.VerdictFail, CreatedAt: testutil.FixedTime,
		MandatoryLayers: []string{verifymodels.LayerL1},
		Layers: map[string]verifymodels.LayerResult{
			verifymodels.LayerL1: {Status: sharedmodels.CheckStatusFail, Nodes: []verifymodels.NodeResult{{
				ID: "i" + secret, Kind: "k" + secret, Status: sharedmodels.CheckStatusFail, Metrics: map[string]string{"n" + secret: "v" + secret},
				Failures: []sharedmodels.CheckFailure{{Assertion: "a" + secret, Message: "m\x1b" + secret, NodeID: "d" + secret}},
			}}},
			verifymodels.LayerL2: {Status: sharedmodels.CheckStatusFail, Edges: []verifymodels.EdgeResult{{From: "f" + secret, To: "t" + secret, Status: sharedmodels.CheckStatusFail}}},
			verifymodels.LayerL3: {Status: sharedmodels.CheckStatusFail, Simulation: &verifymodels.SimulationResult{RunID: "r" + secret, Window: "w" + secret, Ledger: map[string]string{"l" + secret: "x" + secret}}},
			verifymodels.LayerL4: {Status: sharedmodels.CheckStatusFail, Criteria: []verifymodels.CriterionResult{{ID: "c" + secret, Status: sharedmodels.CheckStatusFail, Note: "n" + secret}}, Notes: []string{"o" + secret}, JudgeHumanAgreement: &agreement},
		},
	}

	pageBytes, err := service.RenderHTML(report)
	if err != nil {
		t.Fatalf("RenderHTML returned an error: %v", err)
	}

	if strings.Contains(string(pageBytes), secret) {
		t.Errorf("a secret reached the page")
	}
	sawRawControlCharacter := false
	for _, scannedText := range scanner.scannedTexts {
		if strings.Contains(scannedText, "\x1b") {
			sawRawControlCharacter = true
		}
	}
	if !sawRawControlCharacter {
		t.Errorf("redaction must run on the text before control characters are stripped")
	}
}

// T33 (R21, E-B08): the verdict in the result and the log line is the redacted stored string.
func TestRenderReportFileRedactsTheVerdict(t *testing.T) {
	secret := reportRenderTestSecret()
	scanner := &reportRenderFakeSecretScanner{secret: secret}
	fixture := newReportRenderFixture()
	report := testutil.NewTestVerifyReport()
	report.Verdict = "shipped-" + secret
	fixture.forgeRepository.latestReport = report
	service := monitor.NewReportRenderService(fixture.forgeRepository, fixture.projectRepository, fixture.forgeStore, fixture.projectStore, scanner, slog.New(slog.NewTextHandler(fixture.logOutput, nil)))

	result, err := service.RenderReportFile(monitor.ReportRenderOptions{})

	if err != nil {
		t.Fatalf("RenderReportFile returned an error: %v", err)
	}
	if strings.Contains(result.Verdict, secret) || strings.Contains(fixture.logOutput.String(), secret) {
		t.Errorf("the verdict must be redacted in the result and the log")
	}
}

// T34 (R14, E-A11): a large cost keeps two decimals.
func TestBuildReportPageViewFormatsLargeCosts(t *testing.T) {
	report := reportRenderMinimalReport(verifymodels.VerdictPass)
	report.Cost = verifymodels.ReportCost{BuildUSD: 1234567.891, ProjectedRunUSDMonth: 0.004}

	view := monitor.BuildReportPageView(report)

	if view.BuildCost != "$1234567.89" || view.MonthlyCost != "$0.00 / month" {
		t.Errorf("costs = %q and %q", view.BuildCost, view.MonthlyCost)
	}
}

// T35 (R06, E-C03): a zero created_at gives year 0001 in the header and still renders.
func TestBuildReportPageViewShowsAZeroCreatedAtInUTC(t *testing.T) {
	report := reportRenderMinimalReport(verifymodels.VerdictPass)
	report.CreatedAt = time.Time{}

	view := monitor.BuildReportPageView(report)

	if view.CreatedAt != "0001-01-01 00:00 UTC" {
		t.Errorf("created at = %q", view.CreatedAt)
	}
}

// T16b (E21): the page name uses the report time in UTC, whatever zone the time carries.
func TestRenderReportFilePageNameUsesUTC(t *testing.T) {
	fixture := newReportRenderFixture()
	latestReport := testutil.NewTestVerifyReport()
	latestReport.CreatedAt = time.Date(2026, 11, 27, 23, 30, 0, 0, time.FixedZone("UTC-5", -5*3600))
	fixture.forgeRepository.latestReport = latestReport

	result, err := fixture.service.RenderReportFile(monitor.ReportRenderOptions{})

	if err != nil {
		t.Fatalf("RenderReportFile returned an error: %v", err)
	}
	if result.OutputPath != "reports/verify-2026-11-28T04-30.html" {
		t.Errorf("output path = %q, want the UTC time in the name", result.OutputPath)
	}
}

// A failing layer with no failure and no note says "no message recorded", never a pass-like text.
func TestBuildReportPageViewFailingItemWithoutMessageSaysNoMessageRecorded(t *testing.T) {
	report := reportRenderMinimalReport(verifymodels.VerdictBlocked)
	report.Layers = map[string]verifymodels.LayerResult{verifymodels.LayerL2: {Status: sharedmodels.CheckStatusFail}}

	item, found := reportRenderFindAttention(monitor.BuildReportPageView(report), "L2")

	if !found || item.Message != "no message recorded" {
		t.Errorf("attention item = %+v found=%v, want the message %q", item, found, "no message recorded")
	}
}

// The two report page errors keep the message, code and exit code of spec section 4.2.
func TestReportRenderErrorsHaveTheSpecTextCodeAndExitCode(t *testing.T) {
	renderingError := monitorerrors.NewErrRenderingReport(testutil.ErrDiskFull)
	savingError := monitorerrors.NewErrSavingReportPage("out/page.html", testutil.ErrDiskFull)
	cases := []struct {
		name        string
		err         error
		wantMessage string
		wantCode    string
	}{
		{"rendering", renderingError, "could not render the verification report page: " + testutil.ErrDiskFull.Error(), "report_render_failed"},
		{"saving", savingError, "could not save the report page out/page.html: " + testutil.ErrDiskFull.Error(), "report_page_save_failed"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if testCase.err.Error() != testCase.wantMessage {
				t.Errorf("message = %q, want %q", testCase.err.Error(), testCase.wantMessage)
			}
			codedError, hasCode := testCase.err.(interface{ ErrorCode() string })
			if !hasCode || codedError.ErrorCode() != testCase.wantCode {
				t.Errorf("error code of %T is not %q", testCase.err, testCase.wantCode)
			}
			if sharederrors.ExitCodeFor(testCase.err) != 1 {
				t.Errorf("exit code = %d, want 1", sharederrors.ExitCodeFor(testCase.err))
			}
			if !errors.Is(testCase.err, testutil.ErrDiskFull) {
				t.Errorf("the error must unwrap to its cause")
			}
		})
	}
}
