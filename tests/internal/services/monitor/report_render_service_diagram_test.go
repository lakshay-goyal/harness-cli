package monitor_test

import (
	"bytes"
	"errors"
	"log/slog"
	"os"
	"strings"
	"testing"

	monitor "harness_cli/internal/services/monitor"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/apperrors/monitorerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/services/design"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// specDiagramReportGoldenPath is the golden page of the test report plus the diagram section.
const specDiagramReportGoldenPath = "report_render_service_diagram_golden.html"

// specDiagramHostileSpecYAML holds ids that would be dangerous if they were not escaped.
const specDiagramHostileSpecYAML = `version: 1
id: hostile
trigger: { type: manual }
nodes:
  - id: "<script>alert(1)</script>"
    kind: action
  - id: "\"><img src=x onerror=alert(1)>"
    kind: action
edges:
  - ["<script>alert(1)</script>", "\"><img src=x onerror=alert(1)>"]
`

// specDiagramReportFixture is the report service with the diagram section, on fake report repositories.
type specDiagramReportFixture struct {
	service         types.ReportRenderService
	forgeStore      *storage.MemoryFileStore
	forgeRepository *reportRenderFakeRepository
	logOutput       *bytes.Buffer
}

// newSpecDiagramReportFixture builds the service; specYAML is the text of spec.yaml ("" means no spec file).
func newSpecDiagramReportFixture(t *testing.T, specYAML string, report *verifymodels.VerifyReport) *specDiagramReportFixture {
	t.Helper()
	fixture := &specDiagramReportFixture{
		forgeStore:      storage.NewMemoryFileStore(),
		forgeRepository: &reportRenderFakeRepository{latestReport: report},
		logOutput:       &bytes.Buffer{},
	}
	specStore := storage.NewMemoryFileStore()
	if specYAML != "" {
		if err := specStore.WriteFile(designmodels.DefaultSpecPath, []byte(specYAML)); err != nil {
			t.Fatalf("could not write spec.yaml: %v", err)
		}
	}
	projectStore := storage.NewMemoryFileStore()
	logger := slog.New(slog.NewTextHandler(fixture.logOutput, nil))
	specService := newTestSpecService(specStore)
	diagramService := design.NewSpecDiagramService(specService, designrepositories.NewVariantRepository(specStore), projectStore, nil, logger)
	projectRepository := &reportRenderFakeRepository{reportsByPath: map[string]*verifymodels.VerifyReport{}}
	fixture.service = monitor.NewReportRenderServiceWithDiagram(fixture.forgeRepository, projectRepository, fixture.forgeStore, projectStore, nil, logger, specService, diagramService)
	return fixture
}

// specDiagramPostingSpecYAML is the text of x_posting_valid.yaml.
func specDiagramPostingSpecYAML(t *testing.T) string {
	t.Helper()
	return string(testutil.SpecTestdata(t, "x_posting_valid.yaml"))
}

// specDiagramHashOf returns the real hash of a spec written as YAML text.
func specDiagramHashOf(t *testing.T, specYAML string) string {
	t.Helper()
	spec := loadSpecFromYAML(t, specYAML)
	hash, err := newTestSpecService(storage.NewMemoryFileStore()).SpecHash(spec)
	if err != nil {
		t.Fatalf("could not hash the spec: %v", err)
	}
	return hash
}

// specDiagramReportWithHash returns the canonical report with the given spec hash.
func specDiagramReportWithHash(specHash string) *verifymodels.VerifyReport {
	report := testutil.NewTestVerifyReport()
	report.SpecHash = specHash
	return report
}

// specDiagramRenderPage renders the latest report and returns the page the service wrote.
func specDiagramRenderPage(t *testing.T, fixture *specDiagramReportFixture) string {
	t.Helper()
	if _, err := fixture.service.RenderReportFile(types.ReportRenderOptions{}); err != nil {
		t.Fatalf("RenderReportFile returned an error: %v", err)
	}
	page, err := fixture.forgeStore.ReadFile(reportRenderLatestPagePath)
	if err != nil {
		t.Fatalf("the page was not written: %v", err)
	}
	return string(page)
}

// specDiagramMatchedPage renders a page whose report hash matches the posting spec.
func specDiagramMatchedPage(t *testing.T) string {
	t.Helper()
	specYAML := specDiagramPostingSpecYAML(t)
	fixture := newSpecDiagramReportFixture(t, specYAML, specDiagramReportWithHash(specDiagramHashOf(t, specYAML)))
	return specDiagramRenderPage(t, fixture)
}

// specDiagramFirstTwelve returns the first 12 characters of a hash.
func specDiagramFirstTwelve(hash string) string {
	if len(hash) < 12 {
		return hash
	}
	return hash[:12]
}

// specDiagramWithoutSection removes the Workflow diagram section and all line breaks, for comparing pages.
func specDiagramWithoutSection(page string) string {
	headingAt := strings.Index(page, "<h2>Workflow diagram</h2>")
	if headingAt < 0 {
		return strings.ReplaceAll(page, "\n", "")
	}
	startAt := strings.LastIndex(page[:headingAt], "<section>")
	endAt := headingAt + strings.Index(page[headingAt:], "</section>") + len("</section>")
	return strings.ReplaceAll(page[:startAt]+page[endAt:], "\n", "")
}

// T24 (R19, R22): the test report with a matching hash renders to the golden page; FORGE_UPDATE_GOLDEN=1 rewrites it.
func TestReportWithDiagramMatchesTheGoldenPage(t *testing.T) {
	page := specDiagramMatchedPage(t)

	if os.Getenv(shared.UpdateGoldenEnvironment) == "1" {
		if err := os.WriteFile(specDiagramReportGoldenPath, []byte(page), 0o644); err != nil {
			t.Fatalf("could not write the golden page: %v", err)
		}
	}
	golden, err := os.ReadFile(specDiagramReportGoldenPath)
	if err != nil {
		t.Fatalf("could not read %s (create it with %s=1): %v", specDiagramReportGoldenPath, shared.UpdateGoldenEnvironment, err)
	}
	if page != string(golden) {
		t.Fatalf("the page differs from %s; run with %s=1 only if the change is on purpose", specDiagramReportGoldenPath, shared.UpdateGoldenEnvironment)
	}
}

// T25 (R19): source in a pre element, two captioned tables, one h1, section between Cost and footer.
func TestReportDiagramSectionHasSourceAndTwoCaptionedTables(t *testing.T) {
	page := specDiagramMatchedPage(t)

	headingAt := strings.Index(page, "<h2>Workflow diagram</h2>")
	costAt := strings.Index(page, "<h2>Cost</h2>")
	footerAt := strings.Index(page, "<footer>")
	if costAt < 0 || headingAt < costAt || footerAt < headingAt {
		t.Fatalf("the section must sit after Cost and before the footer: cost %d, section %d, footer %d", costAt, headingAt, footerAt)
	}
	section := page[headingAt:footerAt]
	if !strings.Contains(section, `<pre tabindex="0" aria-label="Mermaid source of the workflow">flowchart TD`) {
		t.Errorf("the source is not in the pre element")
	}
	for _, want := range []string{"Steps in the diagram", "Connections in the diagram", "Diagram of the workflow spec (hash ", "It is Mermaid source for review only; paste it into a Mermaid viewer. This page runs no scripts.", "human gate"} {
		if !strings.Contains(section, want) {
			t.Errorf("the section lacks %q", want)
		}
	}
	if strings.Count(section, "<caption>") != 2 || strings.Count(section, `<th scope="col">`) != 6 || strings.Count(section, `<th scope="row">`) < 12 {
		t.Errorf("want 2 captions, 6 column headers and at least 12 row headers, got %d, %d, %d",
			strings.Count(section, "<caption>"), strings.Count(section, `<th scope="col">`), strings.Count(section, `<th scope="row">`))
	}
	if strings.Count(page, "<h1") != 1 {
		t.Errorf("the page must hold exactly one h1")
	}
}

// T26 (R20, E24, E25): a report for another spec shows a note and no source; the rest of the page is unchanged.
func TestReportShowsANoteWhenTheSpecHashDiffers(t *testing.T) {
	specYAML := specDiagramPostingSpecYAML(t)
	specHash := specDiagramFirstTwelve(specDiagramHashOf(t, specYAML))
	cases := []struct{ name, reportHash, wantNote string }{
		{"different hash", "9f2c", "Diagram not shown: the spec changed since this report (report hash 9f2c, spec hash " + specHash + ")."},
		{"blank hash", "", "Diagram not shown: the spec changed since this report (report hash none, spec hash " + specHash + ")."},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newSpecDiagramReportFixture(t, specYAML, specDiagramReportWithHash(testCase.reportHash))

			page := specDiagramRenderPage(t, fixture)

			if !strings.Contains(page, "<h2>Workflow diagram</h2>") || !strings.Contains(page, testCase.wantNote) {
				t.Errorf("the note %q is missing", testCase.wantNote)
			}
			if strings.Contains(page, "flowchart TD") || strings.Contains(page, "<pre") {
				t.Errorf("no source may be shown")
			}
			wantRest := specDiagramWithoutSection(reportRenderPage(t, specDiagramReportWithHash(testCase.reportHash)))
			if specDiagramWithoutSection(page) != wantRest {
				t.Errorf("the rest of the page changed")
			}
		})
	}
}

// T27 (R20, E26): an unreadable or undrawable spec shows a note, logs a warning and never fails the report.
func TestReportShowsANoteWhenTheSpecCannotBeReadOrDrawn(t *testing.T) {
	undrawableYAML := string(testutil.SpecTestdata(t, "broken_edge_unknown_node.yaml"))
	cases := []struct{ name, specYAML, reportHash, wantNote string }{
		{"no spec file", "", "9f2c", "Diagram not shown: the spec could not be read ("},
		{"undrawable spec", undrawableYAML, specDiagramHashOf(t, undrawableYAML), "Diagram not shown: the spec cannot be drawn ("},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newSpecDiagramReportFixture(t, testCase.specYAML, specDiagramReportWithHash(testCase.reportHash))

			page := specDiagramRenderPage(t, fixture)

			if !strings.Contains(page, testCase.wantNote) || strings.Contains(page, "flowchart TD") {
				t.Errorf("the page lacks the note %q", testCase.wantNote)
			}
			if !strings.Contains(fixture.logOutput.String(), "level=WARN") {
				t.Errorf("no warning was logged: %s", fixture.logOutput.String())
			}
		})
	}
}

// T27 (R20): a spec that cannot be hashed shows a note, logs a warning and never fails the report.
func TestReportShowsANoteWhenTheSpecCannotBeHashed(t *testing.T) {
	specYAML := specDiagramPostingSpecYAML(t)
	fixture := newSpecDiagramReportFixture(t, specYAML, specDiagramReportWithHash("9f2c"))
	specStore := storage.NewMemoryFileStore()
	if err := specStore.WriteFile(designmodels.DefaultSpecPath, []byte(specYAML)); err != nil {
		t.Fatalf("could not write spec.yaml: %v", err)
	}
	realSpecService := newTestSpecService(specStore)
	hashFailingSpecService := &specDiagramFakeSpecService{SpecService: realSpecService, hashError: designerrors.NewErrSpecUnhashable(errors.New("cannot hash"))}
	fixture.service = monitor.NewReportRenderServiceWithDiagram(fixture.forgeRepository, &reportRenderFakeRepository{reportsByPath: map[string]*verifymodels.VerifyReport{}},
		fixture.forgeStore, storage.NewMemoryFileStore(), nil, slog.New(slog.NewTextHandler(fixture.logOutput, nil)), hashFailingSpecService, design.NewSpecDiagramService(realSpecService, nil, storage.NewMemoryFileStore(), nil, nil))
	fixture.forgeRepository.latestReport = specDiagramReportWithHash("9f2c")

	page := specDiagramRenderPage(t, fixture)

	if !strings.Contains(page, "Diagram not shown: the spec could not be read (") {
		t.Errorf("the page lacks the note")
	}
	if !strings.Contains(fixture.logOutput.String(), "level=WARN") {
		t.Errorf("no warning was logged: %s", fixture.logOutput.String())
	}
}

// T28 (R21, E27): without the diagram dependencies the page has no section and equals S50's golden page.
func TestReportWithoutDiagramDependenciesIsUnchanged(t *testing.T) {
	golden, err := os.ReadFile(reportRenderGoldenPath)
	if err != nil {
		t.Fatalf("could not read the S50 golden page: %v", err)
	}
	oldFixture := newReportRenderFixture()

	htmlPage, htmlError := oldFixture.service.RenderHTML(testutil.NewTestVerifyReport())
	oldFixture.forgeRepository.latestReport = testutil.NewTestVerifyReport()
	if _, fileError := oldFixture.service.RenderReportFile(types.ReportRenderOptions{}); fileError != nil {
		t.Fatalf("RenderReportFile failed: %v", fileError)
	}
	filePage, _ := oldFixture.forgeStore.ReadFile(reportRenderLatestPagePath)
	newFixture := newSpecDiagramReportFixture(t, specDiagramPostingSpecYAML(t), testutil.NewTestVerifyReport())
	diagramHTMLPage, diagramHTMLError := newFixture.service.RenderHTML(testutil.NewTestVerifyReport())

	if htmlError != nil || diagramHTMLError != nil {
		t.Fatalf("RenderHTML failed: %v, %v", htmlError, diagramHTMLError)
	}
	for name, page := range map[string][]byte{"NewReportRenderService RenderHTML": htmlPage, "NewReportRenderService file": filePage, "WithDiagram RenderHTML": diagramHTMLPage} {
		if !bytes.Equal(page, golden) || bytes.Contains(page, []byte("Workflow diagram")) {
			t.Errorf("%s differs from S50's golden page or holds a diagram section", name)
		}
	}
}

// T29 (R22, E03, E28): hostile ids stay inert text and the CSP is the one of S50.
func TestReportDiagramTextIsEscapedAndPageStaysSelfContained(t *testing.T) {
	fixture := newSpecDiagramReportFixture(t, specDiagramHostileSpecYAML, specDiagramReportWithHash(specDiagramHashOf(t, specDiagramHostileSpecYAML)))

	page := specDiagramRenderPage(t, fixture)

	if !strings.Contains(page, "flowchart TD") {
		t.Fatalf("the diagram is missing from the page")
	}
	for _, forbidden := range []string{"<script", "<img", "<iframe", `(["Trigger`} {
		if strings.Contains(strings.ToLower(page), strings.ToLower(forbidden)) {
			t.Errorf("the page holds raw %q", forbidden)
		}
	}
	golden, err := os.ReadFile(reportRenderGoldenPath)
	if err != nil {
		t.Fatalf("could not read the S50 golden page: %v", err)
	}
	cspLine := ""
	for _, line := range strings.Split(string(golden), "\n") {
		if strings.Contains(line, "Content-Security-Policy") {
			cspLine = line
		}
	}
	if cspLine == "" || !strings.Contains(page, cspLine) {
		t.Errorf("the CSP meta line changed")
	}
}

// T30 (R10, R22, E29): the same inputs give the same page bytes.
func TestReportWithDiagramIsByteIdenticalForTheSameInputs(t *testing.T) {
	first := specDiagramMatchedPage(t)
	second := specDiagramMatchedPage(t)

	if first != second {
		t.Fatalf("two renders of the same inputs differ")
	}
}

// T44 (R20, R21, E40): missing diagram dependencies do not panic, and a report load error stays as S50 had it.
func TestReportServiceWithNilDiagramDependenciesDoesNotPanic(t *testing.T) {
	forgeStore := storage.NewMemoryFileStore()
	forgeRepository := &reportRenderFakeRepository{latestReport: testutil.NewTestVerifyReport()}
	projectRepository := &reportRenderFakeRepository{reportsByPath: map[string]*verifymodels.VerifyReport{}}
	logger := slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))
	service := monitor.NewReportRenderServiceWithDiagram(forgeRepository, projectRepository, forgeStore, storage.NewMemoryFileStore(), nil, logger, nil, nil)

	if _, err := service.RenderReportFile(types.ReportRenderOptions{}); err != nil {
		t.Fatalf("a report with no diagram dependencies must still render: %v", err)
	}

	missingFixture := newSpecDiagramReportFixture(t, specDiagramPostingSpecYAML(t), nil)
	_, err := missingFixture.service.RenderReportFile(types.ReportRenderOptions{})
	var notFound *monitorerrors.ErrReportNotFound
	if !errors.As(err, &notFound) || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeNotFound {
		t.Errorf("want ErrReportNotFound exit 3 as in S50, got %v", err)
	}
}
