package verifyrepositories_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"math"
	"path"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
	_ "time/tzdata" // Europe/Berlin must load even on machines without a zoneinfo folder

	verifyrepositories "harness_cli/internal/repositories/verifyrepositories"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/monitorerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// Europe/Berlin must load even on machines without a zoneinfo folder

// Europe/Berlin must load even on machines without a zoneinfo folder

// reportCanonicalPath is where the repository saves the canonical report (CreatedAt = FixedTime).
const reportCanonicalPath = "reports/verify-2026-11-28T09-00.json"

// T01 (R01, R02, E22, E45): the canonical text decodes and encodes again to the very same bytes.
func TestCanonicalVerifyReportRoundTripsByteForByte(t *testing.T) {
	var decodedReport verifymodels.VerifyReport

	decodeErr := json.Unmarshal([]byte(testutil.CanonicalVerifyReportJSON), &decodedReport)
	encodedAgain, encodeErr := json.MarshalIndent(decodedReport, "", "  ")
	encodedFixture, fixtureErr := json.MarshalIndent(testutil.NewTestVerifyReport(), "", "  ")

	if decodeErr != nil || encodeErr != nil || fixtureErr != nil {
		t.Fatalf("expected no errors, got decode %v, encode %v, fixture %v", decodeErr, encodeErr, fixtureErr)
	}
	if string(encodedAgain) != testutil.CanonicalVerifyReportJSON {
		t.Errorf("round trip changed the bytes:\n%s", encodedAgain)
	}
	if string(encodedFixture) != testutil.CanonicalVerifyReportJSON {
		t.Errorf("NewTestVerifyReport does not encode to the canonical text:\n%s", encodedFixture)
	}
	if decodedReport.SchemaVersion != verifymodels.CurrentVerifyReportSchemaVersion || verifymodels.CurrentVerifyReportSchemaVersion != 1 {
		t.Errorf("expected schema_version 1, got %d (current %d)", decodedReport.SchemaVersion, verifymodels.CurrentVerifyReportSchemaVersion)
	}
	if decodedReport.Cost.ProjectedRunUSDMonth != 3.1 || !strings.Contains(testutil.CanonicalVerifyReportJSON, `"projected_run_usd_month": 3.1`+"\n") {
		t.Errorf("expected 3.10 stored as 3.1, got %v", decodedReport.Cost.ProjectedRunUSDMonth)
	}
}

// T02 (R03, E30): the PRD §10.6 text as printed decodes, and layers without a status read as empty.
func TestPRDVerifyReportExampleDecodes(t *testing.T) {
	var report verifymodels.VerifyReport

	err := json.Unmarshal([]byte(testutil.PRDVerifyReportExampleJSON), &report)

	if err != nil {
		t.Fatalf("expected the PRD text to decode, got %v", err)
	}
	if report.SchemaVersion != 0 || report.Workflow != "x-scheduled-posts" || report.SpecHash != "9f2c…" || report.Verdict != verifymodels.VerdictPassWithWarnings {
		t.Errorf("unexpected header: version %d, workflow %q, spec hash %q, verdict %q", report.SchemaVersion, report.Workflow, report.SpecHash, report.Verdict)
	}
	if report.Layers[verifymodels.LayerL0].Status != sharedmodels.CheckStatusPass || report.Layers[verifymodels.LayerL0].Rules != 14 {
		t.Errorf("unexpected L0 %+v", report.Layers[verifymodels.LayerL0])
	}
	for _, layerName := range []string{verifymodels.LayerL1, verifymodels.LayerL3, verifymodels.LayerL4} {
		if _, found := report.Layers[layerName]; !found || report.Layers[layerName].Status != "" {
			t.Errorf("expected layer %s present with an empty status, got %+v (found %v)", layerName, report.Layers[layerName], found)
		}
	}
	reportExpectNodes(t, report.Layers[verifymodels.LayerL1].Nodes)
	criteria := report.Layers[verifymodels.LayerL4].Criteria
	expectedCriteria := []verifymodels.CriterionResult{
		{ID: "SC1", Status: sharedmodels.CheckStatusPass},
		{ID: "SC3", Status: sharedmodels.CheckStatusWarn, Note: "2/12 drafts below voice rubric"},
	}
	if !reflect.DeepEqual(criteria, expectedCriteria) {
		t.Errorf("expected criteria %+v, got %+v", expectedCriteria, criteria)
	}
	agreement := report.Layers[verifymodels.LayerL4].JudgeHumanAgreement
	if agreement == nil || *agreement != 0.88 {
		t.Errorf("expected judge-human agreement 0.88, got %v", agreement)
	}
	if report.Cost.BuildUSD != 1.42 || report.Cost.ProjectedRunUSDMonth != 3.1 {
		t.Errorf("expected cost 1.42 and 3.1, got %+v", report.Cost)
	}
}

// reportExpectNodes checks the three L1 nodes of the PRD example by id, kind and status.
func reportExpectNodes(t *testing.T, nodes []verifymodels.NodeResult) {
	t.Helper()
	expectedNodes := []struct{ id, kind string }{{"draft", "llm"}, {"guard", "check"}, {"publish", "action"}}
	if len(nodes) != len(expectedNodes) {
		t.Fatalf("expected %d L1 nodes, got %+v", len(expectedNodes), nodes)
	}
	for index, expectedNode := range expectedNodes {
		node := nodes[index]
		if node.ID != expectedNode.id || node.Kind != expectedNode.kind || node.Status != sharedmodels.CheckStatusPass {
			t.Errorf("node %d: expected %s/%s/pass, got %+v", index, expectedNode.id, expectedNode.kind, node)
		}
	}
}

// T03 (R04): the traceability matrix round-trips and uses the documented json tags.
func TestTraceabilityMatrixRoundTrips(t *testing.T) {
	matrix := testutil.NewTestTraceabilityMatrix()

	encoded, encodeErr := json.Marshal(matrix)
	var decodedMatrix designmodels.TraceabilityMatrix
	decodeErr := json.Unmarshal(encoded, &decodedMatrix)

	if encodeErr != nil || decodeErr != nil {
		t.Fatalf("expected no errors, got encode %v, decode %v", encodeErr, decodeErr)
	}
	if !reflect.DeepEqual(&decodedMatrix, matrix) {
		t.Errorf("expected %+v, got %+v", matrix, decodedMatrix)
	}
	expectedFragments := []string{`"schema_version":1`, `"criteria":[`, `"id":"SC1"`, `"text":"`, `"covers":[`, `"kind":"test"`, `"kind":"judge"`, `"kind":"node"`, `"status":"unknown"`}
	for _, fragment := range expectedFragments {
		if !strings.Contains(string(encoded), fragment) {
			t.Errorf("expected %s in %s", fragment, encoded)
		}
	}
	if designmodels.CurrentTraceabilitySchemaVersion != 1 || designmodels.CoverKindTest != "test" || designmodels.CoverKindJudge != "judge" || designmodels.CoverKindNode != "node" {
		t.Errorf("unexpected traceability constants")
	}
}

// T14 (R15, E14, E36, E37): the report is saved as the canonical bytes under its UTC minute stamp.
func TestSaveReportWritesTheCanonicalFileUnderAUTCName(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatalf("could not load Europe/Berlin: %v", err)
	}
	testCases := []struct {
		name      string
		createdAt time.Time
	}{
		{"UTC", testutil.FixedTime},
		{"Europe/Berlin 10:00 is 09:00 UTC", time.Date(2026, 11, 28, 10, 0, 0, 0, berlin)},
		{"seconds are dropped", time.Date(2026, 11, 28, 9, 0, 59, 999, time.UTC)},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := storage.NewMemoryFileStore()
			repository := verifyrepositories.NewReportRepository(fileStore)
			report := testutil.NewTestVerifyReport()
			report.CreatedAt = testCase.createdAt
			expectedBytes, encodeErr := json.MarshalIndent(report, "", "  ")
			if encodeErr != nil {
				t.Fatalf("could not encode the expected report: %v", encodeErr)
			}

			savedPath, err := repository.SaveReport(report)

			if err != nil {
				t.Fatalf("save failed: %v", err)
			}
			if savedPath != reportCanonicalPath {
				t.Errorf("expected path %q, got %q", reportCanonicalPath, savedPath)
			}
			storedData, readErr := fileStore.ReadFile(reportCanonicalPath)
			if readErr != nil || !bytes.Equal(storedData, expectedBytes) {
				t.Errorf("expected the MarshalIndent bytes, got %s (err %v)", storedData, readErr)
			}
		})
	}

	t.Run("the canonical report is stored as the canonical text", func(t *testing.T) {
		fileStore := storage.NewMemoryFileStore()

		_, err := verifyrepositories.NewReportRepository(fileStore).SaveReport(testutil.NewTestVerifyReport())

		storedData, readErr := fileStore.ReadFile(reportCanonicalPath)
		if err != nil || readErr != nil || string(storedData) != testutil.CanonicalVerifyReportJSON {
			t.Errorf("expected the canonical text, got %s (save %v, read %v)", storedData, err, readErr)
		}
	})
}

// T15 (R16, E12, E13, E41): a second save in the same minute gets the next free number; 99 taken is fs.ErrExist.
func TestSaveReportInTheSameMinuteUsesTheNextFreeName(t *testing.T) {
	t.Run("second save gets -2 and the first file is unchanged", func(t *testing.T) {
		fileStore := storage.NewMemoryFileStore()
		repository := verifyrepositories.NewReportRepository(fileStore)
		secondReport := testutil.NewTestVerifyReport()
		secondReport.Workflow = "second"

		firstPath, firstErr := repository.SaveReport(testutil.NewTestVerifyReport())
		secondPath, secondErr := repository.SaveReport(secondReport)

		if firstErr != nil || secondErr != nil {
			t.Fatalf("expected two saves, got %v and %v", firstErr, secondErr)
		}
		if firstPath != reportCanonicalPath || secondPath != "reports/verify-2026-11-28T09-00-2.json" {
			t.Errorf("expected the plain name then -2, got %q and %q", firstPath, secondPath)
		}
		firstData, firstReadErr := fileStore.ReadFile(firstPath)
		if firstReadErr != nil || string(firstData) != testutil.CanonicalVerifyReportJSON {
			t.Errorf("the first report was overwritten: %s (err %v)", firstData, firstReadErr)
		}
		secondData, secondReadErr := fileStore.ReadFile(secondPath)
		if secondReadErr != nil || !strings.Contains(string(secondData), `"workflow": "second"`) {
			t.Errorf("expected the second report in the -2 file, got %s (err %v)", secondData, secondReadErr)
		}
	})

	t.Run("the first free number is used", func(t *testing.T) {
		fileStore := storage.NewMemoryFileStore()
		reportTestWriteFile(t, fileStore, reportCanonicalPath, []byte("taken"))
		reportTestWriteFile(t, fileStore, "reports/verify-2026-11-28T09-00-3.json", []byte("taken"))

		savedPath, err := verifyrepositories.NewReportRepository(fileStore).SaveReport(testutil.NewTestVerifyReport())

		if err != nil || savedPath != "reports/verify-2026-11-28T09-00-2.json" {
			t.Errorf("expected the -2 name, got %q (err %v)", savedPath, err)
		}
	})

	t.Run("all 99 names taken gives fs.ErrExist and writes nothing", func(t *testing.T) {
		fileStore := storage.NewMemoryFileStore()
		reportTestWriteFile(t, fileStore, reportCanonicalPath, []byte("taken"))
		for number := 2; number <= 99; number++ {
			reportTestWriteFile(t, fileStore, reportTestNumberedPath(number), []byte("taken"))
		}

		_, err := verifyrepositories.NewReportRepository(fileStore).SaveReport(testutil.NewTestVerifyReport())

		if !errors.Is(err, fs.ErrExist) {
			t.Fatalf("expected fs.ErrExist, got %v", err)
		}
		files, listErr := fileStore.ListFiles("reports")
		if listErr != nil || len(files) != 99 {
			t.Errorf("expected still 99 files, got %d (err %v)", len(files), listErr)
		}
		for _, file := range files {
			data, readErr := fileStore.ReadFile(file)
			if readErr != nil || string(data) != "taken" {
				t.Errorf("expected %s unchanged, got %s (err %v)", file, data, readErr)
			}
		}
		reportExpectMissing(t, fileStore, "reports/verify-2026-11-28T09-00-1.json")
		reportExpectMissing(t, fileStore, "reports/verify-2026-11-28T09-00-100.json")
	})
}

// T16 (R17, E20, E21, E25): a nil report is fs.ErrInvalid; a store failure comes back unchanged.
func TestSaveReportRejectsNilAndReturnsStoreErrors(t *testing.T) {
	t.Run("nil report", func(t *testing.T) {
		fileStore := storage.NewMemoryFileStore()

		_, err := verifyrepositories.NewReportRepository(fileStore).SaveReport(nil)

		if !errors.Is(err, fs.ErrInvalid) {
			t.Errorf("expected fs.ErrInvalid, got %v", err)
		}
		reportExpectNoReports(t, fileStore)
	})

	t.Run("disk full", func(t *testing.T) {
		_, err := verifyrepositories.NewReportRepository(testutil.FailingFileStore{}).SaveReport(testutil.NewTestVerifyReport())

		if !errors.Is(err, testutil.ErrDiskFull) {
			t.Errorf("expected testutil.ErrDiskFull, got %v", err)
		}
	})
}

// T17 (R18, E16, E17, E31, E32, E41): the newest stamp wins, then the highest number; other names are ignored.
func TestFindLatestReportPicksTheNewestReportName(t *testing.T) {
	testCases := []struct {
		name             string
		reportNames      []string
		ignoredNames     []string
		expectedWorkflow string
	}{
		{"stamps across days", []string{"verify-2026-11-27T23-59.json", "verify-2026-11-28T09-00.json", "verify-2026-11-28T08-59-5.json"}, nil, "verify-2026-11-28T09-00.json"},
		{"-2 beats no number", []string{"verify-2026-11-28T09-00.json", "verify-2026-11-28T09-00-2.json"}, nil, "verify-2026-11-28T09-00-2.json"},
		{"-10 beats -9", []string{"verify-2026-11-28T09-00-9.json", "verify-2026-11-28T09-00-10.json"}, nil, "verify-2026-11-28T09-00-10.json"},
		{"-99 beats -10", []string{"verify-2026-11-28T09-00-10.json", "verify-2026-11-28T09-00-99.json"}, nil, "verify-2026-11-28T09-00-99.json"},
		{"a later minute beats -99", []string{"verify-2026-11-28T09-00-99.json", "verify-2026-11-28T09-01.json"}, nil, "verify-2026-11-28T09-01.json"},
		{"a leap day stamp counts", []string{"verify-2026-11-28T09-00.json", "verify-2028-02-29T09-00.json"}, nil, "verify-2028-02-29T09-00.json"},
		{"names that look newer but are not reports are ignored", []string{"verify-2026-11-28T09-00.json"}, []string{
			"verify-2026-12-31T23-59-1.json", "verify-2026-12-31T23-59-0.json", "verify-2026-12-31T23-59-100.json",
			"verify-2026-12-31T23-59-x.json", "verify-2026-13-40T09-00.json", "verify-2027-02-30T09-00.json",
			"verify-2026-12-31T24-00.json", "verify-2026-12-31T23-60.json", "verify-2026-12-31T23-59.html",
			"blocked-2026-12-31T23-59.json", "VERIFY-2026-12-31T23-59.json", "verify-2026-12-31T23-59.json.bak",
			"verify-.json", "verify-x.json", "verify-2026-12-31T23-592.json",
		}, "verify-2026-11-28T09-00.json"},
	}

	for _, testCase := range testCases {
		memoryStore := reportTestStoreWith(t, testCase.reportNames, testCase.ignoredNames)
		fileStores := map[string]types.FileStore{
			"root-relative paths": memoryStore,
			"bare names":          reportBareNameListFileStore{MemoryFileStore: memoryStore},
		}
		for storeName, fileStore := range fileStores {
			t.Run(testCase.name+" with "+storeName, func(t *testing.T) {
				repository := verifyrepositories.NewReportRepository(fileStore)

				firstReport, firstErr := repository.FindLatestReport()
				secondReport, secondErr := repository.FindLatestReport()

				if firstErr != nil || secondErr != nil {
					t.Fatalf("expected a report, got %v and %v", firstErr, secondErr)
				}
				if firstReport.Workflow != testCase.expectedWorkflow || secondReport.Workflow != testCase.expectedWorkflow {
					t.Errorf("expected %q twice, got %q and %q", testCase.expectedWorkflow, firstReport.Workflow, secondReport.Workflow)
				}
			})
		}
	}
}

// Branch review B01: the newest report's path is "reports/<name>"; no report or a failing list is an error.
func TestFindLatestReportPathReturnsTheNewestReportPath(t *testing.T) {
	t.Run("newest report", func(t *testing.T) {
		fileStore := reportTestStoreWith(t, []string{"verify-2026-11-27T23-59.json", "verify-2026-11-28T09-00-2.json"}, []string{"verify-2026-12-31T23-59.html"})

		latestPath, err := verifyrepositories.NewReportRepository(fileStore).FindLatestReportPath()

		if err != nil {
			t.Fatalf("expected a path, got %v", err)
		}
		if latestPath != "reports/verify-2026-11-28T09-00-2.json" {
			t.Errorf("expected the -2 report, got %q", latestPath)
		}
	})

	t.Run("no reports", func(t *testing.T) {
		_, err := verifyrepositories.NewReportRepository(storage.NewMemoryFileStore()).FindLatestReportPath()

		if !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("expected fs.ErrNotExist, got %v", err)
		}
	})

	t.Run("failing list", func(t *testing.T) {
		fileStore := reportProbeFailingFileStore{MemoryFileStore: storage.NewMemoryFileStore()}

		_, err := verifyrepositories.NewReportRepository(fileStore).FindLatestReportPath()

		if !errors.Is(err, errReportProbe) {
			t.Errorf("expected the list error, got %v", err)
		}
	})
}

// T18 (R19, E16, E19, E33): no recognised report gives fs.ErrNotExist; a failing list gives the store error.
func TestFindLatestReportWithoutReportsReturnsNotExist(t *testing.T) {
	t.Run("reports folder missing", func(t *testing.T) {
		_, err := verifyrepositories.NewReportRepository(storage.NewMemoryFileStore()).FindLatestReport()

		if !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("expected fs.ErrNotExist, got %v", err)
		}
	})

	t.Run("only names that are not reports", func(t *testing.T) {
		fileStore := reportTestStoreWith(t, nil, []string{
			"verify-2026-11-28T09-00.html", "blocked-2026-11-28T09-00.json", "verify-2026-13-40T09-00.json",
			"verify-2026-11-28T09-00-1.json", "verify-2026-11-28T09-00-0.json", "verify-2026-11-28T09-00-100.json",
			"verify-2026-11-28T09-00-x.json", "VERIFY-2026-11-28T09-00.json", ".verify-2026-11-28T09-00.json.tmp",
			"verify-.json", "verify-x.json", "verify-2026-11-28T09-002.json",
		})
		reportTestWriteFile(t, fileStore, "reports/sub/verify-2026-11-28T09-00.json", reportTestJSON(t, "nested", 1))
		reportTestWriteFile(t, fileStore, "verify-2026-11-28T09-00.json", reportTestJSON(t, "in the root", 1))

		_, err := verifyrepositories.NewReportRepository(fileStore).FindLatestReport()

		if !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("expected fs.ErrNotExist, got %v", err)
		}
	})

	t.Run("listing fails", func(t *testing.T) {
		_, err := verifyrepositories.NewReportRepository(testutil.FailingFileStore{}).FindLatestReport()

		if !errors.Is(err, testutil.ErrDiskFull) {
			t.Errorf("expected testutil.ErrDiskFull, got %v", err)
		}
	})
}

// T19 (R19, E18): a corrupt newest report is an error; an older report is never shown instead.
func TestFindLatestReportWithCorruptNewestReportReturnsDecodeError(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	reportTestWriteFile(t, fileStore, "reports/verify-2026-11-27T09-00.json", reportTestJSON(t, "older", 1))
	reportTestWriteFile(t, fileStore, reportCanonicalPath, []byte(`{ "schema_version": 1, "workflow": `))

	report, err := verifyrepositories.NewReportRepository(fileStore).FindLatestReport()

	if err == nil || report != nil {
		t.Fatalf("expected a decode error and no report, got %+v (err %v)", report, err)
	}
	if errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a corrupt report must not look like a missing one: %v", err)
	}
	var syntaxError *json.SyntaxError
	if !errors.As(err, &syntaxError) {
		t.Errorf("expected the JSON decode error, got %T %v", err, err)
	}
}

// T20 (R20, E41): FindReport loads one report by path, every time the same.
func TestFindReportReadsOneReportByPath(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	reportTestWriteFile(t, fileStore, reportCanonicalPath, []byte(testutil.CanonicalVerifyReportJSON))
	reportTestWriteFile(t, fileStore, "reports/broken.json", []byte(`not json`))
	repository := verifyrepositories.NewReportRepository(fileStore)

	t.Run("found, twice", func(t *testing.T) {
		firstReport, firstErr := repository.FindReport(reportCanonicalPath)
		secondReport, secondErr := repository.FindReport(reportCanonicalPath)

		if firstErr != nil || secondErr != nil {
			t.Fatalf("expected the report, got %v and %v", firstErr, secondErr)
		}
		for _, report := range []*verifymodels.VerifyReport{firstReport, secondReport} {
			encoded, encodeErr := json.MarshalIndent(report, "", "  ")
			if encodeErr != nil || string(encoded) != testutil.CanonicalVerifyReportJSON {
				t.Errorf("expected the canonical report, got %s (err %v)", encoded, encodeErr)
			}
		}
	})

	t.Run("missing", func(t *testing.T) {
		report, err := repository.FindReport("reports/verify-2026-01-01T00-00.json")

		if !errors.Is(err, fs.ErrNotExist) || report != nil {
			t.Errorf("expected fs.ErrNotExist and no report, got %+v (err %v)", report, err)
		}
	})

	t.Run("bad JSON", func(t *testing.T) {
		report, err := repository.FindReport("reports/broken.json")

		var syntaxError *json.SyntaxError
		if !errors.As(err, &syntaxError) || report != nil {
			t.Errorf("expected the JSON decode error and no report, got %+v (err %T %v)", report, err, err)
		}
	})
}

// T21 (R21, E11, E35): a schema_version below 1 or above the current one is refused, naming the path.
func TestLoadingAReportWithUnsupportedSchemaVersionFails(t *testing.T) {
	testCases := []struct {
		name          string
		data          []byte
		expectedFound int
	}{
		{"version 0", reportTestJSON(t, "old", 0), 0},
		{"version 2 from a newer forge", reportTestJSON(t, "new", 2), 2},
		{"negative version", reportTestJSON(t, "negative", -1), -1},
		{"the PRD text has no version", []byte(testutil.PRDVerifyReportExampleJSON), 0},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name+" through FindReport", func(t *testing.T) {
			fileStore := storage.NewMemoryFileStore()
			reportTestWriteFile(t, fileStore, "reports/picked.json", testCase.data)

			report, err := verifyrepositories.NewReportRepository(fileStore).FindReport("reports/picked.json")

			reportExpectUnsupportedVersion(t, err, "reports/picked.json", testCase.expectedFound)
			if report != nil {
				t.Errorf("expected no report, got %+v", report)
			}
		})
		t.Run(testCase.name+" through FindLatestReport", func(t *testing.T) {
			fileStore := storage.NewMemoryFileStore()
			reportTestWriteFile(t, fileStore, reportCanonicalPath, testCase.data)

			_, err := verifyrepositories.NewReportRepository(fileStore).FindLatestReport()

			reportExpectUnsupportedVersion(t, err, reportCanonicalPath, testCase.expectedFound)
		})
	}
}

// reportExpectUnsupportedVersion checks the typed version error, its fields and its exit code.
func reportExpectUnsupportedVersion(t *testing.T, err error, expectedPath string, expectedFound int) {
	t.Helper()
	var unsupportedError *monitorerrors.ErrUnsupportedReportVersion
	if !errors.As(err, &unsupportedError) {
		t.Fatalf("expected ErrUnsupportedReportVersion, got %T %v", err, err)
	}
	if unsupportedError.Path != expectedPath || unsupportedError.Found != expectedFound || unsupportedError.Supported != verifymodels.CurrentVerifyReportSchemaVersion {
		t.Errorf("expected path %q, found %d, supported %d, got %+v", expectedPath, expectedFound, verifymodels.CurrentVerifyReportSchemaVersion, unsupportedError)
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
		t.Errorf("expected exit 1, got %d", sharederrors.ExitCodeFor(err))
	}
}

// T22 (R22, E44): the four report errors carry their exit codes, error codes, messages and causes.
func TestReportErrorsReportTheirExitAndErrorCodes(t *testing.T) {
	testCases := []struct {
		name          string
		err           error
		expectedExit  int
		expectedCode  string
		expectedText  string
		expectedCause error
	}{
		{"not found", monitorerrors.NewErrReportNotFound(".forge/reports"), 3, "report_not_found",
			"no verification report found in .forge/reports; run the verify first (run_verify)", nil},
		{"saving", monitorerrors.NewErrSavingReport(testutil.ErrDiskFull), 1, "report_save_failed",
			"could not save the verification report: disk full", testutil.ErrDiskFull},
		{"loading", monitorerrors.NewErrLoadingReport(reportCanonicalPath, testutil.ErrDiskFull), 1, "report_load_failed",
			"could not load the verification report reports/verify-2026-11-28T09-00.json: disk full", testutil.ErrDiskFull},
		{"unsupported version", monitorerrors.NewErrUnsupportedReportVersion(reportCanonicalPath, 2, 1), 1, "report_version_unsupported",
			"verification report reports/verify-2026-11-28T09-00.json has schema_version 2; this forge reads version 1", nil},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			if actualExit := sharederrors.ExitCodeFor(testCase.err); actualExit != testCase.expectedExit {
				t.Errorf("expected exit %d, got %d", testCase.expectedExit, actualExit)
			}
			errorCoder, isErrorCoder := testCase.err.(types.ErrorCoder)
			if !isErrorCoder || errorCoder.ErrorCode() != testCase.expectedCode {
				t.Errorf("expected error code %q", testCase.expectedCode)
			}
			if testCase.err.Error() != testCase.expectedText {
				t.Errorf("expected message %q, got %q", testCase.expectedText, testCase.err.Error())
			}
			if cause := errors.Unwrap(testCase.err); !errors.Is(cause, testCase.expectedCause) {
				t.Errorf("expected cause %v, got %v", testCase.expectedCause, cause)
			}
		})
	}
}

// T23 (R23, E45): the shared fixtures agree with the canonical text, and NewTestLayers sets only Status.
func TestReportFixturesMatchTheCanonicalText(t *testing.T) {
	statuses := map[string]sharedmodels.CheckStatus{verifymodels.LayerL0: sharedmodels.CheckStatusPass, verifymodels.LayerL4: sharedmodels.CheckStatusWarn, "L9": "bogus"}

	encoded, err := json.MarshalIndent(testutil.NewTestVerifyReport(), "", "  ")
	layers := testutil.NewTestLayers(statuses)
	changedReport := testutil.NewTestVerifyReport()
	changedReport.Layers[verifymodels.LayerL0] = verifymodels.LayerResult{Status: sharedmodels.CheckStatusFail}
	changedReport.MandatoryLayers[0] = "changed"

	if err != nil || string(encoded) != testutil.CanonicalVerifyReportJSON {
		t.Errorf("expected the canonical text, got %s (err %v)", encoded, err)
	}
	if len(layers) != len(statuses) {
		t.Errorf("expected %d layers, got %d", len(statuses), len(layers))
	}
	for layerName, status := range statuses {
		if !reflect.DeepEqual(layers[layerName], verifymodels.LayerResult{Status: status}) {
			t.Errorf("layer %s: expected only Status %q, got %+v", layerName, status, layers[layerName])
		}
	}
	freshEncoded, freshErr := json.MarshalIndent(testutil.NewTestVerifyReport(), "", "  ")
	if freshErr != nil || string(freshEncoded) != testutil.CanonicalVerifyReportJSON {
		t.Errorf("changing one fixture report changed the next one (err %v)", freshErr)
	}
	matrix := testutil.NewTestTraceabilityMatrix()
	if len(matrix.Criteria) != 3 || matrix.Criteria[0].ID != "SC1" || matrix.Criteria[1].ID != "SC2" || matrix.Criteria[2].ID != "SC3" {
		t.Errorf("expected criteria SC1, SC2, SC3, got %+v", matrix.Criteria)
	}
}

// T25 (R15, E15, Q03): a zero CreatedAt is saved under the zero stamp; the repository decides nothing.
func TestSaveReportWithZeroCreatedAtUsesTheZeroStamp(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	report := testutil.NewTestVerifyReport()
	report.CreatedAt = time.Time{}

	savedPath, err := verifyrepositories.NewReportRepository(fileStore).SaveReport(report)

	if err != nil || savedPath != "reports/verify-0001-01-01T00-00.json" {
		t.Fatalf("expected the zero stamp name, got %q (err %v)", savedPath, err)
	}
	if exists, _ := fileStore.FileExists(savedPath); !exists {
		t.Errorf("expected %s to be written", savedPath)
	}
}

// T26 (R16, R17, D11, E24): when the "is this name free?" check fails, the store error comes back and nothing is written.
func TestSaveReportReturnsTheFreeNameCheckErrorAndWritesNothing(t *testing.T) {
	memoryStore := storage.NewMemoryFileStore()
	fileStore := reportProbeFailingFileStore{MemoryFileStore: memoryStore}

	savedPath, err := verifyrepositories.NewReportRepository(fileStore).SaveReport(testutil.NewTestVerifyReport())

	if !errors.Is(err, errReportProbe) {
		t.Errorf("expected the store's probe error, got %q (err %v)", savedPath, err)
	}
	reportExpectNoReports(t, memoryStore)
}

// T27 (R19, E26, E27): store errors from listing and reading the latest report come back unchanged.
func TestFindLatestReportReturnsStoreErrorsUnchanged(t *testing.T) {
	t.Run("reports is a file", func(t *testing.T) {
		fileStore := storage.NewMemoryFileStore()
		reportTestWriteFile(t, fileStore, "reports", []byte("not a folder"))

		_, err := verifyrepositories.NewReportRepository(fileStore).FindLatestReport()

		if !errors.Is(err, storage.ErrNotDirectory) || errors.Is(err, fs.ErrNotExist) {
			t.Errorf("expected storage.ErrNotDirectory and not fs.ErrNotExist, got %v", err)
		}
	})

	t.Run("reading the latest report fails", func(t *testing.T) {
		memoryStore := reportTestStoreWith(t, []string{"verify-2026-11-28T09-00.json"}, nil)

		report, err := verifyrepositories.NewReportRepository(reportReadFailingFileStore{MemoryFileStore: memoryStore}).FindLatestReport()

		if !errors.Is(err, errReportRead) || report != nil {
			t.Errorf("expected the store's read error and no report, got %+v (err %v)", report, err)
		}
	})
}

// T28 (R20, R21, D10, E28, E29): odd JSON shapes give a version or decode error; extra fields are fine.
func TestFindReportHandlesOddJSONShapes(t *testing.T) {
	testCases := []struct {
		name                   string
		data                   string
		expectUnsupportedFound bool
	}{
		{"null", `null`, true},
		{"empty object", `{}`, true},
		{"array", `[]`, false},
		{"empty file", ``, false},
		{"truncated file", testutil.CanonicalVerifyReportJSON[:120], false},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := storage.NewMemoryFileStore()
			reportTestWriteFile(t, fileStore, "reports/odd.json", []byte(testCase.data))

			report, err := verifyrepositories.NewReportRepository(fileStore).FindReport("reports/odd.json")

			if err == nil || report != nil {
				t.Fatalf("expected an error and no report, got %+v (err %v)", report, err)
			}
			var unsupportedError *monitorerrors.ErrUnsupportedReportVersion
			if errors.As(err, &unsupportedError) != testCase.expectUnsupportedFound {
				t.Errorf("expected ErrUnsupportedReportVersion = %v, got %T %v", testCase.expectUnsupportedFound, err, err)
			}
			if errors.Is(err, fs.ErrNotExist) {
				t.Errorf("an unreadable report must not look missing: %v", err)
			}
		})
	}

	t.Run("unknown extra fields are tolerated", func(t *testing.T) {
		fileStore := storage.NewMemoryFileStore()
		withExtraField := strings.Replace(testutil.CanonicalVerifyReportJSON, `"workflow"`, `"added_by_a_later_forge": {"x": 1}, "workflow"`, 1)
		reportTestWriteFile(t, fileStore, "reports/extra.json", []byte(withExtraField))

		report, err := verifyrepositories.NewReportRepository(fileStore).FindReport("reports/extra.json")

		if err != nil || report.Workflow != "x-scheduled-posts" {
			t.Errorf("expected the report to load, got %+v (err %v)", report, err)
		}
	})
}

// T29 (R15, R17, E38): a cost that JSON cannot hold (NaN, infinity) is an encode error and nothing is written.
func TestSaveReportWithANonFiniteCostReturnsTheEncodeErrorAndWritesNothing(t *testing.T) {
	testCases := []struct {
		name string
		cost verifymodels.ReportCost
	}{
		{"NaN build cost", verifymodels.ReportCost{BuildUSD: math.NaN()}},
		{"infinite monthly cost", verifymodels.ReportCost{ProjectedRunUSDMonth: math.Inf(1)}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := storage.NewMemoryFileStore()
			report := testutil.NewTestVerifyReport()
			report.Cost = testCase.cost

			_, err := verifyrepositories.NewReportRepository(fileStore).SaveReport(report)

			var unsupportedValueError *json.UnsupportedValueError
			if !errors.As(err, &unsupportedValueError) {
				t.Errorf("expected the JSON encode error, got %T %v", err, err)
			}
			reportExpectNoReports(t, fileStore)
		})
	}
}

// T30 (R01, E38): judge_human_agreement 0 is kept as 0, and a missing one stays missing.
func TestJudgeHumanAgreementKeepsZeroAndOmitsAbsent(t *testing.T) {
	zeroAgreement := 0.0
	withZero := verifymodels.LayerResult{Status: sharedmodels.CheckStatusPass, JudgeHumanAgreement: &zeroAgreement}
	withoutAgreement := verifymodels.LayerResult{Status: sharedmodels.CheckStatusPass}

	encodedZero, zeroErr := json.Marshal(withZero)
	encodedAbsent, absentErr := json.Marshal(withoutAgreement)
	var decodedZero, decodedAbsent verifymodels.LayerResult
	decodeZeroErr := json.Unmarshal(encodedZero, &decodedZero)
	decodeAbsentErr := json.Unmarshal(encodedAbsent, &decodedAbsent)

	if zeroErr != nil || absentErr != nil || decodeZeroErr != nil || decodeAbsentErr != nil {
		t.Fatalf("expected no errors, got %v %v %v %v", zeroErr, absentErr, decodeZeroErr, decodeAbsentErr)
	}
	if string(encodedZero) != `{"status":"pass","judge_human_agreement":0}` {
		t.Errorf("expected agreement 0 to be written, got %s", encodedZero)
	}
	if string(encodedAbsent) != `{"status":"pass"}` {
		t.Errorf("expected no agreement key, got %s", encodedAbsent)
	}
	if decodedZero.JudgeHumanAgreement == nil || *decodedZero.JudgeHumanAgreement != 0 || decodedAbsent.JudgeHumanAgreement != nil {
		t.Errorf("expected 0 kept and absent nil, got %v and %v", decodedZero.JudgeHumanAgreement, decodedAbsent.JudgeHumanAgreement)
	}
}

// reportTestJSON returns the canonical report text with another workflow name and schema version.
func reportTestJSON(t *testing.T, workflow string, schemaVersion int) []byte {
	t.Helper()
	report := testutil.NewTestVerifyReport()
	report.Workflow = workflow
	report.SchemaVersion = schemaVersion
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		t.Fatalf("could not encode the test report: %v", err)
	}
	return data
}

// reportTestWriteFile writes one file straight into the store, failing the test on error.
func reportTestWriteFile(t *testing.T, fileStore types.FileStore, relativePath string, data []byte) {
	t.Helper()
	if err := fileStore.WriteFile(relativePath, data); err != nil {
		t.Fatalf("could not write %s: %v", relativePath, err)
	}
}

// reportTestStoreWith returns a memory store whose reports/ folder holds a valid report per report name
// (its workflow is the file name, so a test can see which one was loaded) and garbage per ignored name.
func reportTestStoreWith(t *testing.T, reportNames []string, ignoredNames []string) *storage.MemoryFileStore {
	t.Helper()
	fileStore := storage.NewMemoryFileStore()
	for _, reportName := range reportNames {
		reportTestWriteFile(t, fileStore, "reports/"+reportName, reportTestJSON(t, reportName, verifymodels.CurrentVerifyReportSchemaVersion))
	}
	for _, ignoredName := range ignoredNames {
		reportTestWriteFile(t, fileStore, "reports/"+ignoredName, []byte("not a report"))
	}
	return fileStore
}

// reportTestNumberedPath is the path of the numbered report for the canonical minute.
func reportTestNumberedPath(number int) string {
	return "reports/verify-2026-11-28T09-00-" + strconv.Itoa(number) + ".json"
}

// reportExpectMissing fails the test when the file exists.
func reportExpectMissing(t *testing.T, fileStore types.FileStore, relativePath string) {
	t.Helper()
	if exists, _ := fileStore.FileExists(relativePath); exists {
		t.Errorf("expected %s not to exist", relativePath)
	}
}

// reportExpectNoReports fails the test when anything was written to reports/.
func reportExpectNoReports(t *testing.T, fileStore types.FileStore) {
	t.Helper()
	files, err := fileStore.ListFiles("reports")
	if err != nil || len(files) != 0 {
		t.Errorf("expected no files in reports/, got %v (err %v)", files, err)
	}
}

// reportBareNameListFileStore lists bare file names ("verify-x.json") instead of root-relative paths (D13).
type reportBareNameListFileStore struct {
	*storage.MemoryFileStore
}

// ListFiles returns the base name of every file in the folder.
func (store reportBareNameListFileStore) ListFiles(relativeDirectory string) ([]string, error) {
	files, err := store.MemoryFileStore.ListFiles(relativeDirectory)
	if err != nil {
		return nil, err
	}
	bareNames := []string{}
	for _, file := range files {
		bareNames = append(bareNames, path.Base(file))
	}
	return bareNames, nil
}

// errReportProbe is the fake failure of every way to check whether a report name is free.
var errReportProbe = errors.New("could not check the report name")

// reportProbeFailingFileStore fails FileExists, ReadFile and ListFiles but still accepts writes.
type reportProbeFailingFileStore struct {
	*storage.MemoryFileStore
}

// FileExists always fails.
func (reportProbeFailingFileStore) FileExists(string) (bool, error) { return false, errReportProbe }

// ReadFile always fails.
func (reportProbeFailingFileStore) ReadFile(string) ([]byte, error) { return nil, errReportProbe }

// ListFiles always fails.
func (reportProbeFailingFileStore) ListFiles(string) ([]string, error) { return nil, errReportProbe }

// errReportRead is the fake failure of reading a report file.
var errReportRead = errors.New("could not read the report")

// reportReadFailingFileStore lists files normally but fails every read.
type reportReadFailingFileStore struct {
	*storage.MemoryFileStore
}

// ReadFile always fails.
func (reportReadFailingFileStore) ReadFile(string) ([]byte, error) { return nil, errReportRead }
