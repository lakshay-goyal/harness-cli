package monitor_test

import (
	"bytes"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	monitor "harness_cli/internal/services/monitor"

	"harness_cli/internal/apperrors/monitorerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/monitormodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/deployrepositories"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/repositories/verifyrepositories"
	"harness_cli/internal/requests"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// northStarSpecHash is a full 64-character spec hash used by the fixtures.
const northStarSpecHash = "9f2c41aa07be5d3e1c0b8a7f6e5d4c3b2a1908f7e6d5c4b3a29180f7e6d5c4b3"

// northStarKeepWindow is the 14 days of the metric.
const northStarKeepWindow = 14 * 24 * time.Hour

// northStarFixture is one fake project folder on a memory store. A new fixture is a "kept" workflow.
type northStarFixture struct {
	directory    string
	store        *storage.MemoryFileStore
	visibleStore storage.FileStore // what the repositories read; a test may wrap the store
	deployedAt   time.Time
}

// newNorthStarKeptFixture builds a folder whose five checks all pass: deployed 20 days ago, live, verified with the
// same hash, six succeeded runs on the last six days, an approved user gate and two thumbs-up labels.
func newNorthStarKeptFixture(t *testing.T, directory string) *northStarFixture {
	t.Helper()
	store := storage.NewMemoryFileStore()
	fixture := &northStarFixture{directory: directory, store: store, visibleStore: store}
	fixture.deployedAt = testutil.FixedTime.Add(-20 * 24 * time.Hour)
	fixture.setState(t, filepath.Base(directory), []sharedmodels.GateRecord{northStarGate(sharedmodels.GateDecisionApproved, sharedmodels.GateDeciderUser, 1)})
	fixture.setReport(t, verifymodels.VerdictPass, northStarSpecHash)
	fixture.setDeployment(t, deploymodels.DeploymentStatusLive, northStarSpecHash, fixture.deployedAt)
	runs := []deploymodels.RunIndexEntry{}
	for dayNumber := 6; dayNumber >= 1; dayNumber-- {
		startedAt := testutil.FixedTime.Add(-time.Duration(dayNumber) * 24 * time.Hour)
		runs = append(runs, northStarRunEntry("run-000"+string(rune('0'+7-dayNumber)), deploymodels.RunStatusSucceeded, startedAt))
	}
	fixture.setRuns(t, runs)
	fixture.setLabels(t, []verifymodels.AcceptanceLabel{northStarLabel(1, verifymodels.AcceptanceVerdictPass), northStarLabel(1, verifymodels.AcceptanceVerdictPass)})
	return fixture
}

// northStarGate builds a simulation_accepted gate record decided minute number "minute" after the fixed time.
func northStarGate(decision string, decidedBy string, minute int) sharedmodels.GateRecord {
	return sharedmodels.GateRecord{
		Gate:      sharedmodels.GateSimulationAccepted,
		Decision:  decision,
		DecidedBy: decidedBy,
		DecidedAt: testutil.FixedTime.Add(-30 * 24 * time.Hour).Add(time.Duration(minute) * time.Minute),
	}
}

// northStarLabel builds one acceptance label of a session.
func northStarLabel(session int, verdict string) verifymodels.AcceptanceLabel {
	return verifymodels.AcceptanceLabel{
		SchemaVersion: verifymodels.CurrentAcceptanceLabelSchemaVersion,
		Session:       session,
		SampleID:      "S01",
		OutputID:      "ledger:1",
		Kind:          verifymodels.AcceptanceSampleKindRepresentative,
		Shown:         "shown text",
		Verdict:       verdict,
		Accepted:      verdict == verifymodels.AcceptanceVerdictPass,
	}
}

// setState saves state.json with a name and gate records.
func (fixture *northStarFixture) setState(t *testing.T, name string, gates []sharedmodels.GateRecord) {
	t.Helper()
	state := &sharedmodels.ProjectState{
		SchemaVersion: sharedmodels.CurrentProjectStateSchemaVersion,
		Name:          name,
		Goal:          "goal",
		Phase:         sharedmodels.PhaseMonitor,
		Phases:        map[sharedmodels.ProjectPhase]sharedmodels.PhaseRecord{},
		Gates:         gates,
		CreatedAt:     testutil.FixedTime.Add(-40 * 24 * time.Hour),
		UpdatedAt:     testutil.FixedTime.Add(-30 * 24 * time.Hour),
	}
	if err := sharedrepositories.NewProjectRepository(fixture.store).SaveProjectState(state); err != nil {
		t.Fatalf("could not save the state: %v", err)
	}
}

// setReport replaces every verify report with one report.
func (fixture *northStarFixture) setReport(t *testing.T, verdict string, specHash string) {
	t.Helper()
	listed, err := fixture.store.ListFiles("reports")
	if err != nil {
		t.Fatalf("could not list reports: %v", err)
	}
	for _, reportPath := range listed {
		if err := fixture.store.DeleteFile(reportPath); err != nil {
			t.Fatalf("could not delete a report: %v", err)
		}
	}
	report := &verifymodels.VerifyReport{
		SchemaVersion: verifymodels.CurrentVerifyReportSchemaVersion,
		Workflow:      "demo",
		SpecHash:      specHash,
		Verdict:       verdict,
		Layers:        map[string]verifymodels.LayerResult{},
		CreatedAt:     testutil.FixedTime.Add(-25 * 24 * time.Hour),
	}
	if _, err := verifyrepositories.NewReportRepository(fixture.store).SaveReport(report); err != nil {
		t.Fatalf("could not save the report: %v", err)
	}
}

// setDeployment saves deploy/deployment.json.
func (fixture *northStarFixture) setDeployment(t *testing.T, status string, specHash string, deployedAt time.Time) {
	t.Helper()
	fixture.deployedAt = deployedAt
	deployment := &deploymodels.Deployment{
		SchemaVersion: deploymodels.CurrentDeploymentSchemaVersion,
		Target:        deploymodels.DeployTargetLocalCron,
		Status:        status,
		SpecHash:      specHash,
		DeployedAt:    deployedAt,
	}
	if err := deployrepositories.NewDeploymentRepository(fixture.store).SaveDeployment(deployment); err != nil {
		t.Fatalf("could not save the deployment: %v", err)
	}
}

// setRuns replaces the run index with the given lines.
func (fixture *northStarFixture) setRuns(t *testing.T, entries []deploymodels.RunIndexEntry) {
	t.Helper()
	if err := fixture.store.DeleteFile("deploy/runs.jsonl"); err != nil {
		t.Fatalf("could not delete the run index: %v", err)
	}
	runRepository := deployrepositories.NewRunRepository(fixture.store)
	for _, entry := range entries {
		if err := runRepository.AppendRunIndexEntry(entry); err != nil {
			t.Fatalf("could not append a run: %v", err)
		}
	}
}

// setLabels replaces the labels file with the given labels (none removes the file).
func (fixture *northStarFixture) setLabels(t *testing.T, labels []verifymodels.AcceptanceLabel) {
	t.Helper()
	if err := fixture.store.DeleteFile(verifymodels.AcceptanceLabelsFile); err != nil {
		t.Fatalf("could not delete the labels: %v", err)
	}
	if err := verifyrepositories.NewAcceptanceRepository(fixture.store).AppendAcceptanceLabels(labels); err != nil {
		t.Fatalf("could not append the labels: %v", err)
	}
}

// writeRaw writes bytes to a path of the project's forge folder, for corrupt-file cases.
func (fixture *northStarFixture) writeRaw(t *testing.T, relativePath string, text string) {
	t.Helper()
	if err := fixture.store.WriteFile(relativePath, []byte(text)); err != nil {
		t.Fatalf("could not write %s: %v", relativePath, err)
	}
}

// removeFile deletes one file of the project's forge folder.
func (fixture *northStarFixture) removeFile(t *testing.T, relativePath string) {
	t.Helper()
	if err := fixture.store.DeleteFile(relativePath); err != nil {
		t.Fatalf("could not delete %s: %v", relativePath, err)
	}
}

// project builds the repositories of the fixture on the store a test can see.
func (fixture *northStarFixture) project() monitor.NorthStarProject {
	return monitor.NorthStarProject{
		ProjectRepository:    sharedrepositories.NewProjectRepository(fixture.visibleStore),
		ReportRepository:     verifyrepositories.NewReportRepository(fixture.visibleStore),
		DeploymentRepository: deployrepositories.NewDeploymentRepository(fixture.visibleStore),
		RunRepository:        deployrepositories.NewRunRepository(fixture.visibleStore),
		AcceptanceRepository: verifyrepositories.NewAcceptanceRepository(fixture.visibleStore),
	}
}

// northStarFakeOpener hands out the fixtures by folder. An unknown folder is an empty project (no state.json).
type northStarFakeOpener struct {
	projects map[string]monitor.NorthStarProject
	opened   []string
}

// newNorthStarFakeOpener maps every fixture to its folder.
func newNorthStarFakeOpener(fixtures ...*northStarFixture) *northStarFakeOpener {
	opener := &northStarFakeOpener{projects: map[string]monitor.NorthStarProject{}}
	for _, fixture := range fixtures {
		opener.projects[fixture.directory] = fixture.project()
	}
	return opener
}

// OpenNorthStarProject records the folder and returns its repositories.
func (opener *northStarFakeOpener) OpenNorthStarProject(projectDirectory string) monitor.NorthStarProject {
	opener.opened = append(opener.opened, projectDirectory)
	if project, found := opener.projects[projectDirectory]; found {
		return project
	}
	emptyFixture := &northStarFixture{store: storage.NewMemoryFileStore()}
	emptyFixture.visibleStore = emptyFixture.store
	return emptyFixture.project()
}

// northStarMeasureWithLogger measures the fixtures in the given order with a chosen logger.
func northStarMeasureWithLogger(logger *slog.Logger, opener monitor.NorthStarProjectOpener, directories ...string) (*monitormodels.NorthStarResult, error) {
	service := monitor.NewNorthStarService(opener, logger, testutil.FixedClock())
	return service.MeasureNorthStar(requests.NorthStarRequest{ProjectDirectories: directories})
}

// northStarMeasure measures the fixtures in the given order.
func northStarMeasure(fixtures ...*northStarFixture) (*monitormodels.NorthStarResult, error) {
	directories := []string{}
	for _, fixture := range fixtures {
		directories = append(directories, fixture.directory)
	}
	return northStarMeasureWithLogger(testutil.DiscardLogger(), newNorthStarFakeOpener(fixtures...), directories...)
}

// northStarMeasureOne measures one fixture and returns its workflow.
func northStarMeasureOne(t *testing.T, fixture *northStarFixture) monitormodels.NorthStarWorkflow {
	t.Helper()
	result, err := northStarMeasure(fixture)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(result.Workflows) != 1 {
		t.Fatalf("expected one workflow, got %d", len(result.Workflows))
	}
	return result.Workflows[0]
}

// northStarFindCheck returns the check of a workflow by name.
func northStarFindCheck(t *testing.T, workflow monitormodels.NorthStarWorkflow, checkName string) monitormodels.NorthStarCheck {
	t.Helper()
	for _, check := range workflow.Checks {
		if check.Name == checkName {
			return check
		}
	}
	t.Fatalf("workflow %s has no check %q (checks: %+v)", workflow.Directory, checkName, workflow.Checks)
	return monitormodels.NorthStarCheck{}
}

// northStarExistsFailingStore fails FileExists, as a broken disk would.
type northStarExistsFailingStore struct {
	storage.FileStore
}

// FileExists always fails.
func (northStarExistsFailingStore) FileExists(string) (bool, error) {
	return false, testutil.ErrDiskFull
}

// northStarReadFailingStore fails ReadFile for one path with the given error.
type northStarReadFailingStore struct {
	storage.FileStore
	failingPath string
	failure     error
}

// ReadFile fails for the chosen path and passes every other read on.
func (store northStarReadFailingStore) ReadFile(relativePath string) ([]byte, error) {
	if relativePath == store.failingPath {
		return nil, store.failure
	}
	return store.FileStore.ReadFile(relativePath)
}

// T04 (R03, E04, E05): the second folder has no project, so the command fails with exit 3 and returns no result.
func TestMeasureNorthStarWithMissingProjectReturnsNotFound(t *testing.T) {
	goodFixture := newNorthStarKeptFixture(t, "/work/good")
	opener := newNorthStarFakeOpener(goodFixture)

	result, err := northStarMeasureWithLogger(testutil.DiscardLogger(), opener, "/work/good", "/work/missing")

	var notFound *monitorerrors.ErrNorthStarProjectNotFound
	if !errors.As(err, &notFound) {
		t.Fatalf("expected ErrNorthStarProjectNotFound, got %T: %v", err, err)
	}
	if notFound.Directory != "/work/missing" {
		t.Errorf("expected the folder /work/missing, got %q", notFound.Directory)
	}
	if err.(sharederrors.ExitCoder).ExitCode() != sharederrors.ExitCodeNotFound {
		t.Errorf("expected exit code 3, got %d", err.(sharederrors.ExitCoder).ExitCode())
	}
	if !strings.Contains(err.Error(), "/work/missing/.forge/state.json") {
		t.Errorf("expected the message to name the expected state file, got %q", err.Error())
	}
	if result != nil {
		t.Errorf("expected no result, got %+v", result)
	}
}

// T05 (R03, E07): a storage failure while checking for the project is exit 1 and keeps its cause.
func TestMeasureNorthStarWithStorageFailureReturnsReadingError(t *testing.T) {
	fixture := newNorthStarKeptFixture(t, "/work/broken")
	fixture.visibleStore = northStarExistsFailingStore{FileStore: fixture.store}

	result, err := northStarMeasure(fixture)

	var readingError *monitorerrors.ErrReadingNorthStarProject
	if !errors.As(err, &readingError) {
		t.Fatalf("expected ErrReadingNorthStarProject, got %T: %v", err, err)
	}
	if readingError.Directory != "/work/broken" {
		t.Errorf("expected the folder /work/broken, got %q", readingError.Directory)
	}
	if !errors.Is(err, testutil.ErrDiskFull) {
		t.Errorf("expected the cause to stay reachable with errors.Is, got %v", err)
	}
	if err.(sharederrors.ExitCoder).ExitCode() != sharederrors.ExitCodeInternalError {
		t.Errorf("expected exit code 1, got %d", err.(sharederrors.ExitCoder).ExitCode())
	}
	if result != nil {
		t.Errorf("expected no result, got %+v", result)
	}
}

// T06 (R05, E06): no deployment file means not_deployed, listed but not in the rate.
func TestMeasureNorthStarWithoutDeploymentIsNotDeployedAndNotCounted(t *testing.T) {
	fixture := newNorthStarKeptFixture(t, "/work/draft")
	fixture.removeFile(t, "deploy/deployment.json")

	result, err := northStarMeasure(fixture)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	workflow := result.Workflows[0]
	if workflow.Status != monitormodels.NorthStarStatusNotDeployed {
		t.Errorf("expected not_deployed, got %q", workflow.Status)
	}
	if !reflect.DeepEqual(workflow.Reasons, []string{"no deployment"}) {
		t.Errorf("expected the reason 'no deployment', got %v", workflow.Reasons)
	}
	if workflow.AgeDays != 0 || workflow.DeployedAt != nil || len(workflow.Checks) != 0 {
		t.Errorf("expected age 0, no deployed_at and no checks, got %+v", workflow)
	}
	if result.Generated != 1 || result.NotDeployed != 1 || result.Eligible != 0 || result.Rate != nil {
		t.Errorf("expected generated 1, not deployed 1, eligible 0 and no rate, got %+v", result)
	}
}

// T07 (R06, E07, E08, E09, E19): the 14 day window is measured by the clock, inclusive at exactly 14 days.
func TestMeasureNorthStarAgeWindowIsFourteenDaysByTheClock(t *testing.T) {
	testCases := []struct {
		name           string
		deployedAgo    time.Duration
		expectedStatus string
		expectedAge    int
	}{
		{name: "13 days 23 hours", deployedAgo: northStarKeepWindow - time.Hour, expectedStatus: monitormodels.NorthStarStatusTooYoung, expectedAge: 13},
		{name: "exactly 14 days", deployedAgo: northStarKeepWindow, expectedStatus: monitormodels.NorthStarStatusKept, expectedAge: 14},
		{name: "14 days 23 hours", deployedAgo: northStarKeepWindow + 23*time.Hour, expectedStatus: monitormodels.NorthStarStatusKept, expectedAge: 14},
		{name: "58 days", deployedAgo: 58 * 24 * time.Hour, expectedStatus: monitormodels.NorthStarStatusKept, expectedAge: 58},
		{name: "in the future", deployedAgo: -3 * time.Hour, expectedStatus: monitormodels.NorthStarStatusTooYoung, expectedAge: 0},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newNorthStarKeptFixture(t, "/work/aged")
			deployedAt := testutil.FixedTime.Add(-testCase.deployedAgo)
			fixture.setDeployment(t, deploymodels.DeploymentStatusLive, northStarSpecHash, deployedAt)
			fixture.setRuns(t, []deploymodels.RunIndexEntry{})

			workflow := northStarMeasureOne(t, fixture)

			tooYoung := testCase.expectedStatus == monitormodels.NorthStarStatusTooYoung
			if tooYoung {
				if workflow.Status != monitormodels.NorthStarStatusTooYoung {
					t.Fatalf("expected too_young, got %q", workflow.Status)
				}
				if workflow.EligibleAt == nil || !workflow.EligibleAt.Equal(deployedAt.Add(northStarKeepWindow)) {
					t.Errorf("expected eligible_at %v, got %v", deployedAt.Add(northStarKeepWindow), workflow.EligibleAt)
				}
				if len(workflow.Checks) != 0 {
					t.Errorf("expected no checks for a young workflow, got %d", len(workflow.Checks))
				}
			} else {
				if workflow.Status != monitormodels.NorthStarStatusNotKept && workflow.Status != monitormodels.NorthStarStatusKept {
					t.Fatalf("expected an eligible status, got %q", workflow.Status)
				}
				if len(workflow.Checks) != 5 {
					t.Errorf("expected five checks for an eligible workflow, got %d", len(workflow.Checks))
				}
			}
			if workflow.AgeDays != testCase.expectedAge {
				t.Errorf("expected age %d days, got %d", testCase.expectedAge, workflow.AgeDays)
			}
		})
	}
}

// T16 (R13, E10, E15): a corrupt deployment is eligible and not kept; the checks that need it are unknown and warned.
func TestMeasureNorthStarWithCorruptDeploymentIsEligibleAndNotKept(t *testing.T) {
	fixture := newNorthStarKeptFixture(t, "/work/corrupt-deploy")
	fixture.writeRaw(t, "deploy/deployment.json", "{this is not json")
	var logBuffer bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuffer, nil))

	result, err := northStarMeasureWithLogger(logger, newNorthStarFakeOpener(fixture), fixture.directory)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	workflow := result.Workflows[0]
	if workflow.Status != monitormodels.NorthStarStatusNotKept {
		t.Fatalf("expected not_kept, got %q", workflow.Status)
	}
	if result.Eligible != 1 || result.Kept != 0 || result.Rate == nil || *result.Rate != 0 {
		t.Errorf("expected eligible 1, kept 0 and a 0 rate, got %+v", result)
	}
	for _, checkName := range []string{monitormodels.NorthStarCheckDeployedSpecMatches, monitormodels.NorthStarCheckDeploymentLive, monitormodels.NorthStarCheckStillRunning} {
		check := northStarFindCheck(t, workflow, checkName)
		if check.Status != monitormodels.NorthStarCheckUnknown || strings.TrimSpace(check.Reason) == "" {
			t.Errorf("expected %s unknown with a reason, got %+v", checkName, check)
		}
	}
	for _, checkName := range []string{monitormodels.NorthStarCheckVerified, monitormodels.NorthStarCheckOutputsAccepted} {
		if check := northStarFindCheck(t, workflow, checkName); check.Status != monitormodels.NorthStarCheckPass {
			t.Errorf("expected %s to still be checked and pass, got %+v", checkName, check)
		}
	}
	warnLines := 0
	for _, line := range strings.Split(logBuffer.String(), "\n") {
		if strings.Contains(line, "level=WARN") {
			warnLines++
		}
	}
	if warnLines != 3 {
		t.Errorf("expected one warn line per unknown check (3), got %d in:\n%s", warnLines, logBuffer.String())
	}
}

// T17 (R07, R14): kept needs all five checks; one failing check at a time gives not_kept with only that reason.
func TestWorkflowIsKeptOnlyWhenAllFiveChecksPass(t *testing.T) {
	testCases := []struct {
		name          string
		failingCheck  string
		breakFixture  func(t *testing.T, fixture *northStarFixture)
		expectedStart string
	}{
		{name: "verified fails", failingCheck: monitormodels.NorthStarCheckVerified, breakFixture: func(t *testing.T, fixture *northStarFixture) {
			t.Helper()

			fixture.setReport(t, verifymodels.VerdictFail, northStarSpecHash)
		}},
		{name: "deployed spec differs", failingCheck: monitormodels.NorthStarCheckDeployedSpecMatches, breakFixture: func(t *testing.T, fixture *northStarFixture) {
			t.Helper()

			fixture.setDeployment(t, deploymodels.DeploymentStatusLive, "1111111111112222222222223333333333334444444444445555555555556666", fixture.deployedAt)
		}},
		{name: "deployment canary", failingCheck: monitormodels.NorthStarCheckDeploymentLive, breakFixture: func(t *testing.T, fixture *northStarFixture) {
			t.Helper()

			fixture.setDeployment(t, deploymodels.DeploymentStatusCanary, northStarSpecHash, fixture.deployedAt)
		}},
		{name: "latest run failed", failingCheck: monitormodels.NorthStarCheckStillRunning, breakFixture: func(t *testing.T, fixture *northStarFixture) {
			t.Helper()

			fixture.setRuns(t, []deploymodels.RunIndexEntry{
				northStarRunEntry("run-0001", deploymodels.RunStatusSucceeded, testutil.FixedTime.Add(-48*time.Hour)),
				northStarRunEntry("run-0002", deploymodels.RunStatusFailed, testutil.FixedTime.Add(-24*time.Hour)),
			})
		}},
		{name: "gate rejected", failingCheck: monitormodels.NorthStarCheckOutputsAccepted, breakFixture: func(t *testing.T, fixture *northStarFixture) {
			t.Helper()

			fixture.setState(t, "rejected", []sharedmodels.GateRecord{northStarGate(sharedmodels.GateDecisionRejected, sharedmodels.GateDeciderUser, 1)})
		}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newNorthStarKeptFixture(t, "/work/one-failure")
			testCase.breakFixture(t, fixture)

			workflow := northStarMeasureOne(t, fixture)

			if workflow.Status != monitormodels.NorthStarStatusNotKept {
				t.Fatalf("expected not_kept, got %q", workflow.Status)
			}
			if len(workflow.Checks) != 5 {
				t.Fatalf("expected five checks, got %d", len(workflow.Checks))
			}
			for _, check := range workflow.Checks {
				if check.Name == testCase.failingCheck && check.Status == monitormodels.NorthStarCheckPass {
					t.Errorf("expected %s not to pass", check.Name)
				}
				if check.Name != testCase.failingCheck && check.Status != monitormodels.NorthStarCheckPass {
					t.Errorf("expected %s to pass, got %+v", check.Name, check)
				}
			}
			if len(workflow.Reasons) != 1 || !strings.HasPrefix(workflow.Reasons[0], testCase.failingCheck+": ") {
				t.Errorf("expected one reason starting with %q, got %v", testCase.failingCheck+": ", workflow.Reasons)
			}
		})
	}
}

// T17 (R14): all five checks passing is kept, with no reasons and the checks in report order.
func TestWorkflowWithAllChecksPassingIsKept(t *testing.T) {
	fixture := newNorthStarKeptFixture(t, "/work/kept")

	workflow := northStarMeasureOne(t, fixture)

	if workflow.Status != monitormodels.NorthStarStatusKept {
		t.Fatalf("expected kept, got %q (%v)", workflow.Status, workflow.Reasons)
	}
	if len(workflow.Reasons) != 0 {
		t.Errorf("expected no reasons, got %v", workflow.Reasons)
	}
	expectedOrder := []string{
		monitormodels.NorthStarCheckVerified, monitormodels.NorthStarCheckDeployedSpecMatches, monitormodels.NorthStarCheckDeploymentLive,
		monitormodels.NorthStarCheckStillRunning, monitormodels.NorthStarCheckOutputsAccepted,
	}
	for index, check := range workflow.Checks {
		if index >= len(expectedOrder) || check.Name != expectedOrder[index] {
			t.Fatalf("expected the check order %v, got %+v", expectedOrder, workflow.Checks)
		}
	}
	if workflow.Name != "kept" {
		t.Errorf("expected the name from state.json (kept), got %q", workflow.Name)
	}
}

// T18 (R15): the rate is kept divided by eligible.
func TestMeasureNorthStarRateIsKeptOverEligible(t *testing.T) {
	testCases := []struct {
		name          string
		keptCount     int
		notKeptCount  int
		expectedRate  float64
		expectedKept  int
		expectedTotal int
	}{
		{name: "1 of 2", keptCount: 1, notKeptCount: 1, expectedRate: 0.5, expectedKept: 1, expectedTotal: 2},
		{name: "3 of 3", keptCount: 3, notKeptCount: 0, expectedRate: 1, expectedKept: 3, expectedTotal: 3},
		{name: "0 of 2", keptCount: 0, notKeptCount: 2, expectedRate: 0, expectedKept: 0, expectedTotal: 2},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixtures := []*northStarFixture{}
			for number := 0; number < testCase.keptCount; number++ {
				fixtures = append(fixtures, newNorthStarKeptFixture(t, "/work/kept-"+string(rune('a'+number))))
			}
			for number := 0; number < testCase.notKeptCount; number++ {
				notKept := newNorthStarKeptFixture(t, "/work/not-kept-"+string(rune('a'+number)))
				notKept.setReport(t, verifymodels.VerdictFail, northStarSpecHash)
				fixtures = append(fixtures, notKept)
			}

			result, err := northStarMeasure(fixtures...)

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if result.Kept != testCase.expectedKept || result.Eligible != testCase.expectedTotal || result.Generated != testCase.expectedTotal {
				t.Errorf("expected kept %d of %d, got %+v", testCase.expectedKept, testCase.expectedTotal, result)
			}
			if result.Rate == nil || *result.Rate != testCase.expectedRate {
				t.Errorf("expected rate %v, got %v", testCase.expectedRate, result.Rate)
			}
			if result.KeepDays != monitormodels.NorthStarKeepDays || !result.MeasuredAt.Equal(testutil.FixedTime) {
				t.Errorf("expected keep days 14 measured at the fixed time, got %d at %v", result.KeepDays, result.MeasuredAt)
			}
		})
	}
}

// T19 (R15, E29): with no eligible workflow there is no rate (nil), and no error.
func TestMeasureNorthStarWithNoEligibleWorkflowHasNoRate(t *testing.T) {
	young := newNorthStarKeptFixture(t, "/work/young")
	young.setDeployment(t, deploymodels.DeploymentStatusLive, northStarSpecHash, testutil.FixedTime.Add(-3*24*time.Hour))
	draft := newNorthStarKeptFixture(t, "/work/draft")
	draft.removeFile(t, "deploy/deployment.json")

	result, err := northStarMeasure(young, draft)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if result.Rate != nil {
		t.Errorf("expected no rate, got %v", *result.Rate)
	}
	if result.Eligible != 0 || result.Kept != 0 || result.TooYoung != 1 || result.NotDeployed != 1 || result.Generated != 2 {
		t.Errorf("expected generated 2, eligible 0, kept 0, too young 1, not deployed 1, got %+v", result)
	}
}

// T20 (R01, R18, E31): workflows keep the argument order, and the same inputs and clock give the same result.
func TestMeasureNorthStarKeepsArgumentOrderAndIsRepeatable(t *testing.T) {
	first := newNorthStarKeptFixture(t, "/work/c")
	second := newNorthStarKeptFixture(t, "/work/a")
	second.setReport(t, verifymodels.VerdictBlocked, northStarSpecHash)
	third := newNorthStarKeptFixture(t, "/work/b")
	third.removeFile(t, "deploy/deployment.json")

	firstResult, firstError := northStarMeasure(first, second, third)
	secondResult, secondError := northStarMeasure(first, second, third)

	if firstError != nil || secondError != nil {
		t.Fatalf("expected no errors, got %v and %v", firstError, secondError)
	}
	gotDirectories := []string{}
	for _, workflow := range firstResult.Workflows {
		gotDirectories = append(gotDirectories, workflow.Directory)
	}
	if !reflect.DeepEqual(gotDirectories, []string{"/work/c", "/work/a", "/work/b"}) {
		t.Errorf("expected argument order c, a, b, got %v", gotDirectories)
	}
	if !reflect.DeepEqual(firstResult, secondResult) {
		t.Errorf("expected identical results, got\n%+v\n%+v", firstResult, secondResult)
	}
}

// T21 (R04, E32): measuring a mixed set of folders never writes, appends or deletes anything.
func TestMeasureNorthStarNeverWritesToAnyProjectStore(t *testing.T) {
	keptFixture := newNorthStarKeptFixture(t, "/work/kept")
	youngFixture := newNorthStarKeptFixture(t, "/work/young")
	youngFixture.setDeployment(t, deploymodels.DeploymentStatusLive, northStarSpecHash, testutil.FixedTime.Add(-2*24*time.Hour))
	draftFixture := newNorthStarKeptFixture(t, "/work/draft")
	draftFixture.removeFile(t, "deploy/deployment.json")
	corruptFixture := newNorthStarKeptFixture(t, "/work/corrupt")
	corruptFixture.writeRaw(t, "deploy/runs.jsonl", "garbage\n")
	corruptFixture.writeRaw(t, verifymodels.AcceptanceLabelsFile, "garbage\n")
	fixtures := []*northStarFixture{keptFixture, youngFixture, draftFixture, corruptFixture}
	countingStores := []*northStarCountingStore{}
	for _, fixture := range fixtures {
		countingStore := &northStarCountingStore{inner: fixture.store}
		fixture.visibleStore = countingStore
		countingStores = append(countingStores, countingStore)
	}

	_, err := northStarMeasure(fixtures...)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	for index, countingStore := range countingStores {
		if northStarWriteCallCount(countingStore) != 0 {
			t.Errorf("folder %s: expected zero write, append and delete calls, got %+v", fixtures[index].directory, countingStore)
		}
		if countingStore.readCalls+countingStore.existsCalls == 0 {
			t.Errorf("folder %s: expected the store to be read", fixtures[index].directory)
		}
	}
}

// T22 (R19, E10): one info line with the counts, one warn per unknown check, and no file content in the log.
func TestMeasureNorthStarLogsCountsAndUnknownChecks(t *testing.T) {
	fixture := newNorthStarKeptFixture(t, "/work/logged")
	secretLabel := northStarLabel(1, verifymodels.AcceptanceVerdictPass)
	secretLabel.Output = "SECRET-OUTPUT-TEXT"
	secretLabel.Reason = "SECRET-REASON-TEXT"
	fixture.setLabels(t, []verifymodels.AcceptanceLabel{secretLabel})
	fixture.writeRaw(t, "deploy/runs.jsonl", "SECRET-RUN-LINE not json\n")
	var logBuffer bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuffer, &slog.HandlerOptions{Level: slog.LevelDebug}))

	_, err := northStarMeasureWithLogger(logger, newNorthStarFakeOpener(fixture), fixture.directory)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	infoLines := []string{}
	warnLines := []string{}
	for _, line := range strings.Split(logBuffer.String(), "\n") {
		if strings.Contains(line, "level=INFO") {
			infoLines = append(infoLines, line)
		}
		if strings.Contains(line, "level=WARN") {
			warnLines = append(warnLines, line)
		}
	}
	if len(infoLines) != 1 {
		t.Fatalf("expected one info line, got %d in:\n%s", len(infoLines), logBuffer.String())
	}
	for _, expectedPart := range []string{"generated=1", "eligible=1", "kept=0"} {
		if !strings.Contains(infoLines[0], expectedPart) {
			t.Errorf("expected the info line to contain %q, got %q", expectedPart, infoLines[0])
		}
	}
	if len(warnLines) != 1 {
		t.Fatalf("expected one warn line for the one unknown check, got %d in:\n%s", len(warnLines), logBuffer.String())
	}
	for _, expectedPart := range []string{"/work/logged", monitormodels.NorthStarCheckStillRunning} {
		if !strings.Contains(warnLines[0], expectedPart) {
			t.Errorf("expected the warn line to contain %q, got %q", expectedPart, warnLines[0])
		}
	}
	if strings.Contains(logBuffer.String(), "SECRET-") {
		t.Errorf("expected no file content in the log, got:\n%s", logBuffer.String())
	}
}

// T30 (R02, E06): a blank folder is refused with exit 2 before anything is opened, even when an earlier folder is missing.
func TestMeasureNorthStarChecksInputBeforeReadingAnything(t *testing.T) {
	testCases := []struct {
		name        string
		directories []string
	}{
		{name: "missing then blank", directories: []string{"/work/missing", ""}},
		{name: "missing then duplicates", directories: []string{"/work/missing", "/work/other", "/work/other/"}},
		{name: "good then blank", directories: []string{"/work/good", "  "}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			opener := newNorthStarFakeOpener(newNorthStarKeptFixture(t, "/work/good"))

			result, err := northStarMeasureWithLogger(testutil.DiscardLogger(), opener, testCase.directories...)

			var invalidInput *sharederrors.ErrInvalidInput
			if !errors.As(err, &invalidInput) || invalidInput.Field != "project-dir" {
				t.Fatalf("expected ErrInvalidInput on project-dir, got %T: %v", err, err)
			}
			if len(opener.opened) != 0 {
				t.Errorf("expected nothing to be opened, got %v", opener.opened)
			}
			if result != nil {
				t.Errorf("expected no result, got %+v", result)
			}
		})
	}
}

// T31 (R03, E08): a folder path that is a file, or does not exist, is a clean typed error and never a panic.
func TestMeasureNorthStarWithAFileOrMissingPathInsteadOfAFolderFailsCleanly(t *testing.T) {
	temporaryFolder := t.TempDir()
	filePath := filepath.Join(temporaryFolder, "i-am-a-file")
	if err := os.WriteFile(filePath, []byte("text"), 0o600); err != nil {
		t.Fatalf("could not write the file: %v", err)
	}
	testCases := []struct {
		name string
		path string
	}{
		{name: "path is a file", path: filePath},
		{name: "path does not exist", path: filepath.Join(temporaryFolder, "nope")},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			opener := monitor.NewLocalNorthStarProjectOpener()

			result, err := northStarMeasureWithLogger(testutil.DiscardLogger(), opener, testCase.path)

			if err == nil {
				t.Fatal("expected an error, got none")
			}
			exitCoder, isExitCoder := err.(sharederrors.ExitCoder)
			if !isExitCoder {
				t.Fatalf("expected a typed error, got %T: %v", err, err)
			}
			if exitCoder.ExitCode() != sharederrors.ExitCodeNotFound && exitCoder.ExitCode() != sharederrors.ExitCodeInternalError {
				t.Errorf("expected exit code 3 or 1, got %d", exitCoder.ExitCode())
			}
			if result != nil {
				t.Errorf("expected no result, got %+v", result)
			}
		})
	}
}

// T32 (R13, E11): an unreadable state.json (permission denied) makes the gate check unknown; the folder is not silently dropped.
func TestMeasureNorthStarWithUnreadableStateKeepsTheWorkflowAndMarksTheGateUnknown(t *testing.T) {
	fixture := newNorthStarKeptFixture(t, "/work/locked-state")
	fixture.visibleStore = northStarReadFailingStore{FileStore: fixture.store, failingPath: "state.json", failure: fs.ErrPermission}

	workflow := northStarMeasureOne(t, fixture)

	if workflow.Status != monitormodels.NorthStarStatusNotKept {
		t.Errorf("expected not_kept, got %q", workflow.Status)
	}
	check := northStarFindCheck(t, workflow, monitormodels.NorthStarCheckOutputsAccepted)
	if check.Status != monitormodels.NorthStarCheckUnknown || !strings.Contains(check.Reason, "could not read the project state:") {
		t.Errorf("expected outputs_accepted unknown with the cause, got %+v", check)
	}
	if workflow.Name != "locked-state" {
		t.Errorf("expected the name to fall back to the folder name, got %q", workflow.Name)
	}
	if northStarFindCheck(t, workflow, monitormodels.NorthStarCheckVerified).Status != monitormodels.NorthStarCheckPass {
		t.Error("expected the other checks to still run")
	}
}

// S74 review F08: a readable state.json with an empty name falls back to the folder name.
func TestMeasureNorthStarWithEmptyStateNameUsesTheFolderName(t *testing.T) {
	fixture := newNorthStarKeptFixture(t, "/work/nameless")
	fixture.setState(t, "", []sharedmodels.GateRecord{northStarGate(sharedmodels.GateDecisionApproved, sharedmodels.GateDeciderUser, 1)})

	workflow := northStarMeasureOne(t, fixture)

	if workflow.Name != "nameless" {
		t.Errorf("expected the folder name, got %q", workflow.Name)
	}
}

// T33 (R13, E16): a deployment without deployed_at is never read as "very old and eligible and kept".
func TestMeasureNorthStarWithZeroDeployedAtIsNeverKept(t *testing.T) {
	fixture := newNorthStarKeptFixture(t, "/work/zero-time")
	fixture.setDeployment(t, deploymodels.DeploymentStatusLive, northStarSpecHash, time.Time{})

	result, err := northStarMeasure(fixture)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	workflow := result.Workflows[0]
	if workflow.Status == monitormodels.NorthStarStatusKept {
		t.Error("expected a deployment without a time never to be kept")
	}
	if workflow.AgeDays != 0 || workflow.DeployedAt != nil {
		t.Errorf("expected age 0 and no deployed_at, got %+v", workflow)
	}
	if check := northStarFindCheck(t, workflow, monitormodels.NorthStarCheckStillRunning); check.Status != monitormodels.NorthStarCheckUnknown {
		t.Errorf("expected still_running unknown, got %+v", check)
	}
	if result.Kept != 0 {
		t.Errorf("expected kept 0, got %d", result.Kept)
	}
}

// T34 (R06, E18): the window uses absolute time, so a deployed_at in another time zone gives the same answer.
func TestMeasureNorthStarAgeWindowIgnoresTheTimeZoneOfDeployedAt(t *testing.T) {
	testCases := []struct {
		name           string
		zone           *time.Location
		offsetFromEdge time.Duration // added to "exactly 14 days ago"
		expectedYoung  bool
	}{
		{name: "plus 5:30 exactly 14 days", zone: time.FixedZone("IST", 5*3600+1800), offsetFromEdge: 0, expectedYoung: false},
		{name: "minus 8 one minute short", zone: time.FixedZone("PST", -8*3600), offsetFromEdge: time.Minute, expectedYoung: true},
		{name: "plus 14 one minute over", zone: time.FixedZone("LINT", 14*3600), offsetFromEdge: -time.Minute, expectedYoung: false},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newNorthStarKeptFixture(t, "/work/zone")
			deployedAt := testutil.FixedTime.Add(-northStarKeepWindow).Add(testCase.offsetFromEdge).In(testCase.zone)
			fixture.setDeployment(t, deploymodels.DeploymentStatusLive, northStarSpecHash, deployedAt)

			workflow := northStarMeasureOne(t, fixture)

			isYoung := workflow.Status == monitormodels.NorthStarStatusTooYoung
			if isYoung != testCase.expectedYoung {
				t.Fatalf("expected too young %v, got status %q", testCase.expectedYoung, workflow.Status)
			}
			if isYoung && !workflow.EligibleAt.Equal(deployedAt.Add(northStarKeepWindow)) {
				t.Errorf("expected eligible_at %v, got %v", deployedAt.Add(northStarKeepWindow), workflow.EligibleAt)
			}
		})
	}
}

// T35 (R09, E23): short or empty hashes never panic, and two empty hashes never count as a match.
func TestDeployedSpecMatchesWithShortOrEmptyHashesDoesNotPanicOrMatchEmpty(t *testing.T) {
	testCases := []struct {
		name           string
		reportHash     string
		deploymentHash string
		expectedStatus string
	}{
		{name: "both empty", reportHash: "", deploymentHash: "", expectedStatus: monitormodels.NorthStarCheckFail},
		{name: "report empty", reportHash: "", deploymentHash: northStarSpecHash, expectedStatus: monitormodels.NorthStarCheckFail},
		{name: "deployment empty", reportHash: northStarSpecHash, deploymentHash: "", expectedStatus: monitormodels.NorthStarCheckFail},
		{name: "short equal", reportHash: "abc", deploymentHash: "abc", expectedStatus: monitormodels.NorthStarCheckPass},
		{name: "short different", reportHash: "abc", deploymentHash: "abd", expectedStatus: monitormodels.NorthStarCheckFail},
		{name: "same first 12 different tail", reportHash: northStarSpecHash, deploymentHash: northStarSpecHash[:12] + "0000", expectedStatus: monitormodels.NorthStarCheckFail},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newNorthStarKeptFixture(t, "/work/hashes")
			fixture.setReport(t, verifymodels.VerdictPass, testCase.reportHash)
			fixture.setDeployment(t, deploymodels.DeploymentStatusLive, testCase.deploymentHash, fixture.deployedAt)

			workflow := northStarMeasureOne(t, fixture)

			check := northStarFindCheck(t, workflow, monitormodels.NorthStarCheckDeployedSpecMatches)
			if check.Status != testCase.expectedStatus {
				t.Errorf("expected %s, got %+v", testCase.expectedStatus, check)
			}
		})
	}
}

// T36 (R11, E31): when several parts of still_running fail, one reason is given: the first failing part.
func TestStillRunningWithSeveralFailingPartsGivesTheLatestRunReasonOnly(t *testing.T) {
	fixture := newNorthStarKeptFixture(t, "/work/many-failures")
	runs := []deploymodels.RunIndexEntry{}
	for number := 1; number <= 6; number++ {
		startedAt := testutil.FixedTime.Add(-time.Duration(8-number) * 24 * time.Hour)
		runs = append(runs, northStarRunEntry("run-ok-"+string(rune('0'+number)), deploymodels.RunStatusSucceeded, startedAt))
	}
	runs = append(runs, northStarRunEntry("run-bad", deploymodels.RunStatusFailed, testutil.FixedTime.Add(-time.Hour)))
	fixture.setRuns(t, runs)

	workflow := northStarMeasureOne(t, fixture)

	check := northStarFindCheck(t, workflow, monitormodels.NorthStarCheckStillRunning)
	if check.Status != monitormodels.NorthStarCheckFail {
		t.Fatalf("expected fail, got %+v", check)
	}
	if check.Reason != "the latest finished run run-bad failed" {
		t.Errorf("expected only the latest-run reason, got %q", check.Reason)
	}
}
