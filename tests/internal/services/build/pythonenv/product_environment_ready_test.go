package pythonenv_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/services/build"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// readyProduct is one kind of Python product of the table: its framework and the packages of its requirements.txt.
type readyProduct struct {
	name      string
	framework string
	packages  string // one pinned package per line; "" = the product needs no package
}

// readyInstall is one state of exports/<framework>/.venv.
type readyInstall struct {
	name         string
	hasMark      bool
	startProblem string // what the short start says; "" = every package loads
	wantReason   string // part of the reason; "" = the install is fine
}

// readyForcedPython is one value of FORGE_PYTHON_COMMAND.
type readyForcedPython struct {
	name    string
	command string
	version string
	fits    bool
}

var readyProducts = []readyProduct{
	{name: "framework", framework: "crewai", packages: "crewai==1.15.52\nmcp==1.30.0\n"},
	{name: "plain with packages", framework: "python", packages: "mcp==1.30.0\n"},
	{name: "plain without packages", framework: "python"},
}

var readyInstalls = []readyInstall{
	{name: "finished", hasMark: true},
	{name: "killed", wantReason: "never finished"},
	{name: "package missing", hasMark: true, startProblem: "pydantic is not installed", wantReason: "pydantic is not installed"},
	{name: "package folder deleted", hasMark: true, startProblem: "mcp cannot be imported: ModuleNotFoundError: No module named 'mcp'", wantReason: "mcp cannot be imported"},
	{name: "wrong version", hasMark: true, startProblem: "mcp is installed as 1.0.0, not 1.30.0", wantReason: "not 1.30.0"},
}

var readyForcedPythons = []readyForcedPython{
	{name: "forced right", command: "/opt/right/python", version: "3.12.4", fits: true},
	{name: "forced wrong", command: "/opt/wrong/python", version: "3.9.1"},
	{name: "not forced", fits: true},
}

// newReadyFixture puts one product in the state of a table row. The real finder runs, so FORGE_PYTHON_COMMAND counts.
func newReadyFixture(t *testing.T, product readyProduct, install readyInstall, recordedAnswer string, forced readyForcedPython) (*environmentFixture, types.ProductEnvironmentService) {
	t.Helper()

	fixture := newEnvironmentFixture()
	fixture.startProblem = install.startProblem
	exportDirectory := "exports/" + product.framework + "/"
	files := map[string]string{
		exportDirectory + "requirements.txt": "# Written by Forge.\n" + product.packages,
		exportDirectory + ".venv/bin/python": "#!python\n",
		exportDirectory + ".venv/pyvenv.cfg": "home = /usr/bin\nversion = 3.12.4\n",
	}
	if install.hasMark {
		files[exportDirectory+".venv/forge-ready.txt"] = product.packages
	}
	if product.packages != "" {
		files[exportDirectory+".venv/forge-made.txt"] = "made by Forge\n" // an install leaves it, also one that was killed
	}
	for path, content := range files {
		if err := fixture.projectStore.WriteFile(path, []byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	packagesPrefix := exportDirectory + ".venv/packages"
	writeInstalledPackageFiles(fixture.projectStore, packagesPrefix, packageLinesOf(product.packages))
	switch install.name {
	case "package missing":
		removePackageFile(t, fixture.projectStore, packagesPrefix+"/pydantic-2.0.0.dist-info/METADATA")
		removePackageFile(t, fixture.projectStore, packagesPrefix+"/pydantic-2.0.0.dist-info/RECORD")
		removePackageFile(t, fixture.projectStore, packagesPrefix+"/pydantic/__init__.py")
	case "package folder deleted":
		removePackageFile(t, fixture.projectStore, packagesPrefix+"/mcp/__init__.py")
		removePackageFile(t, fixture.projectStore, packagesPrefix+"/mcp/client/__init__.py")
		removePackageFile(t, fixture.projectStore, packagesPrefix+"/mcp/client/stdio.py")
	case "wrong version":
		removePackageFile(t, fixture.projectStore, packagesPrefix+"/mcp-1.30.0.dist-info/METADATA")
		removePackageFile(t, fixture.projectStore, packagesPrefix+"/mcp-1.30.0.dist-info/RECORD")
		if err := fixture.projectStore.WriteFile(packagesPrefix+"/mcp-1.0.0.dist-info/METADATA", []byte("Metadata-Version: 2.1\nName: mcp\nVersion: 1.0.0\n")); err != nil {
			t.Fatal(err)
		}
		if err := fixture.projectStore.WriteFile(packagesPrefix+"/mcp-1.0.0.dist-info/RECORD", []byte("METADATA,,\n")); err != nil {
			t.Fatal(err)
		}
	}
	configService := shared.NewProjectConfigService(sharedrepositories.NewProjectConfigRepository(fixture.forgeStore), testutil.DiscardLogger(), testutil.FixedClock())
	if recordedAnswer != "" {
		decision := sharedmodels.ConfigDecision{ID: "python_environment." + product.framework, Question: "Install?", Values: []string{recordedAnswer}}
		if err := configService.RecordDecision(decision); err != nil {
			t.Fatal(err)
		}
	}
	fixture.runner.Paths["python3.12"] = "/usr/bin/python3.12"
	// The root of a store in memory is no real path, so the fake computer must know this python by its path.
	environmentPython := filepath.Join(fixture.projectStore.RootDirectory(), filepath.FromSlash(exportDirectory+".venv/bin/python"))
	fixture.runner.Paths[environmentPython] = environmentPython
	fixture.runner.Handler = func(request types.ProcessRequest) *testutil.FakeAnswer {
		if len(request.Command) == 2 && request.Command[1] == "--version" {
			version := "3.12.4"
			if request.Command[0] == forced.command {
				version = forced.version
			}
			return &testutil.FakeAnswer{Result: types.ProcessResult{Stdout: []byte("Python " + version + "\n")}}
		}
		return fixture.answer(request)
	}
	finder := build.NewPythonFinder(types.PythonFinderDependencies{ProcessRunner: fixture.runner, ProjectStore: fixture.projectStore, ForcedCommand: forced.command})
	return fixture, build.NewProductEnvironmentService(types.ProductEnvironmentDependencies{
		PythonFinder: finder, ProcessRunner: fixture.runner, ProjectStore: fixture.projectStore, Config: configService,
	})
}

// D85, D86, V02 to V05, V08: one function gives one of three answers, for every product, recorded answer, state of the
// install and FORGE_PYTHON_COMMAND. It never installs.
func TestCheckProductEnvironmentGivesOneAnswerForEveryState(t *testing.T) {
	for _, product := range readyProducts {
		for _, recordedAnswer := range []string{"yes", "no", ""} {
			for _, install := range readyInstalls {
				for _, forced := range readyForcedPythons {
					name := fmt.Sprintf("%s/answer %q/%s/%s", product.name, recordedAnswer, install.name, forced.name)
					t.Run(name, func(t *testing.T) {
						fixture, service := newReadyFixture(t, product, install, recordedAnswer, forced)

						environment, err := service.CheckProductEnvironment(context.Background(), types.ProductEnvironmentRequest{Framework: product.framework})

						fixture.requireNothingChanged(t)
						if product.framework == "crewai" {
							for _, request := range fixture.runner.Requests {
								command := strings.Join(request.Command, " ")
								if !strings.HasSuffix(command, " --version") {
									t.Errorf("ran %q, want no Python started for a CrewAI readiness check", command)
								}
							}
						}
						requireReadyAnswer(t, product, install, recordedAnswer, forced, environment, err)
					})
				}
			}
		}
	}
}

// requireReadyAnswer compares the answer of one row with the rule of D85 and D86.
func requireReadyAnswer(t *testing.T, product readyProduct, install readyInstall, recordedAnswer string, forced readyForcedPython, environment types.ProductEnvironment, err error) {
	t.Helper()

	if !forced.fits {
		var missingError *sharederrors.ErrFrameworkRuntimeMissing
		if !errors.As(err, &missingError) || !strings.Contains(err.Error(), "FORGE_PYTHON_COMMAND") {
			t.Errorf("environment = %+v, err = %v; want the error about FORGE_PYTHON_COMMAND", environment, err)
		}
		return
	}
	wantStatus := types.ProductEnvironmentReady
	isBroken := product.packages != "" && install.wantReason != ""
	if isBroken {
		wantStatus = types.ProductEnvironmentNotAllowed
		if recordedAnswer == "yes" {
			wantStatus = types.ProductEnvironmentNotReady
		}
	}
	if err != nil || environment.Status != wantStatus {
		t.Fatalf("environment = %+v, err = %v; want %s", environment, err, wantStatus)
	}
	if isBroken && (!strings.Contains(environment.Reason, install.wantReason) || environment.PythonPath != "") {
		t.Errorf("environment = %+v, want the reason %q and no Python to start", environment, install.wantReason)
	}
	if !isBroken && (environment.Reason != "" || environment.PythonPath == "") {
		t.Errorf("environment = %+v, want a Python and no reason", environment)
	}
}

// V01, D76: a deployed product keeps its own Python. FORGE_PYTHON_COMMAND and the finder are not asked, and a Python
// outside the project only has to load the packages, in whatever version the person installed.
func TestCheckProductEnvironmentChecksTheDeployedPython(t *testing.T) {
	product := readyProducts[0]
	fixture, service := newReadyFixture(t, product, readyInstalls[0], "", readyForcedPythons[1])

	environment, err := service.CheckProductEnvironment(context.Background(), types.ProductEnvironmentRequest{Framework: "crewai", DeployedPython: "/home/me/own/bin/python"})

	if err != nil || environment.Status != types.ProductEnvironmentReady || environment.PythonPath != "/home/me/own/bin/python" {
		t.Errorf("environment = %+v, err = %v; want the deployed Python ready", environment, err)
	}
	if len(fixture.runner.Requests) != 1 {
		t.Fatalf("ran %q, want only the short start", fixture.runner.CommandLines())
	}
	command := fixture.runner.Requests[0].Command
	if packages := strings.Join(command[4:], " "); command[0] != "/home/me/own/bin/python" || packages != "crewai:crewai mcp:mcp.client.stdio --late=openai" {
		t.Errorf("started %s with %q, want the packages without a version", command[0], packages)
	}
}

// D101: the CrewAI readiness check reads the installed package files and never starts Python on a run or deploy.
func TestCheckProductEnvironmentDoesNotStartTheCrewAIPython(t *testing.T) {
	fixture, service := newReadyFixture(t, readyProducts[0], readyInstalls[0], "yes", readyForcedPythons[2])
	service = build.NewProductEnvironmentService(types.ProductEnvironmentDependencies{
		PythonFinder: fixture.finder, ProcessRunner: fixture.runner, ProjectStore: fixture.projectStore,
		Config:      shared.NewProjectConfigService(sharedrepositories.NewProjectConfigRepository(fixture.forgeStore), testutil.DiscardLogger(), testutil.FixedClock()),
		Environment: []string{"HOME=/home/me", "PYTHONPATH=/elsewhere"},
	})

	environment, err := service.CheckProductEnvironment(context.Background(), types.ProductEnvironmentRequest{Framework: "crewai"})

	if err != nil || environment.Status != types.ProductEnvironmentReady {
		t.Fatalf("environment = %+v, err = %v; want ready", environment, err)
	}
	if len(fixture.runner.Requests) != 0 {
		t.Errorf("ran %q, want no Python started for a ready CrewAI environment", fixture.runner.CommandLines())
	}
}

// D86: a FORGE_PYTHON_COMMAND that does not fit stops the build too, also when an environment is ready.
func TestPrepareProductEnvironmentStopsForAForcedPythonThatDoesNotFit(t *testing.T) {
	fixture, service := newReadyFixture(t, readyProducts[0], readyInstalls[0], "yes", readyForcedPythons[1])

	_, err := service.PrepareProductEnvironment(context.Background(), "crewai", yesPrompter())

	if err == nil || !strings.Contains(err.Error(), "FORGE_PYTHON_COMMAND is /opt/wrong/python") {
		t.Errorf("err = %v, want the error research gives too", err)
	}
	fixture.requireNothingChanged(t)
}

// V08: a deleted package folder with a recorded yes is installed again without a question.
func TestPrepareProductEnvironmentRepairsADeletedPackageWithoutAsking(t *testing.T) {
	fixture, service := newReadyFixture(t, readyProducts[0], readyInstalls[3], "yes", readyForcedPythons[2])
	startedOnce := fixture.runner.Handler
	fixture.runner.Handler = func(request types.ProcessRequest) *testutil.FakeAnswer {
		if installsPackages(request.Command) {
			fixture.startProblem = ""
		}
		return startedOnce(request)
	}

	environment, err := service.PrepareProductEnvironment(context.Background(), "crewai", nil)

	if err != nil || environment.Status != types.ProductEnvironmentReady || environment.Reused || len(fixture.installCommands()) != 1 {
		t.Errorf("environment = %+v, err = %v, installs = %d; want one new install", environment, err, len(fixture.installCommands()))
	}
}

// V06: before an update the yes is asked for or must be recorded, and nothing is installed yet.
func TestAllowInstallAsksOnceAndInstallsNothing(t *testing.T) {
	for _, testCase := range []struct {
		name           string
		recordedAnswer string
		prompter       types.Prompter
		isAllowed      bool
	}{
		{name: "recorded yes", recordedAnswer: "yes", isAllowed: true},
		{name: "yes in the terminal", prompter: yesPrompter(), isAllowed: true},
		{name: "nobody to ask"},
		{name: "recorded no, nobody to ask", recordedAnswer: "no"},
		{name: "closed input", prompter: closedPrompter{}},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			fixture, service := newReadyFixture(t, readyProducts[0], readyInstalls[1], testCase.recordedAnswer, readyForcedPythons[2])

			err := service.AllowInstall(context.Background(), "crewai", testCase.prompter)

			fixture.requireNothingChanged(t)
			var notAllowedError *builderrors.ErrPythonInstallNotAllowed
			if errors.As(err, &notAllowedError) == testCase.isAllowed || (err == nil) != testCase.isAllowed {
				t.Fatalf("err = %v, want allowed = %v", err, testCase.isAllowed)
			}
			if err != nil && (sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeBlocked || !strings.Contains(err.Error(), `{"id":"python_environment.crewai","values":["yes"]}`)) {
				t.Errorf("err = %v, want exit 7 and the exact text to record", err)
			}
		})
	}
}

// V07, D87: research goes on when uv can download the Python and the person says yes. Without a yes it says both ways.
func TestGuardPythonCanBeUsedLetsAYesDownloadPythonLater(t *testing.T) {
	fixture := newEnvironmentFixture()
	fixture.finder.Err = sharederrors.NewErrFrameworkRuntimeMissing("crewai", "no Python fits", "uv python install 3.12")

	errorWithoutYes := fixture.service().GuardPythonCanBeUsed(context.Background(), "crewai", nil)
	if errorWithoutYes == nil || !strings.Contains(errorWithoutYes.Error(), "uv python install 3.12") || !strings.Contains(errorWithoutYes.Error(), "python_environment.crewai") {
		t.Errorf("err = %v, want the command and the way to say yes", errorWithoutYes)
	}

	prompter := yesPrompter()
	if err := fixture.service().GuardPythonCanBeUsed(context.Background(), "crewai", prompter); err != nil {
		t.Errorf("err = %v, want research to go on after a yes", err)
	}
	if len(prompter.Questions) != 1 || !strings.Contains(prompter.Questions[0].Text, "uv downloads Python 3.12 into its own folder") {
		t.Errorf("questions = %+v, want one that tells about the download", prompter.Questions)
	}
	fixture.requireNothingChanged(t)
}

// V01, V02: a repair installs the packages the product was built for, also while it is deployed, and asks first.
func TestRepairProductEnvironmentInstallsTheProductsOwnPackages(t *testing.T) {
	product := readyProduct{framework: "crewai", packages: "crewai==1.0.0\nmcp==1.30.0\n"}
	fixture, service := newReadyFixture(t, product, readyInstalls[1], "", readyForcedPythons[2])

	_, errorWithoutYes := service.RepairProductEnvironment(context.Background(), "crewai", nil)
	var notAllowedError *builderrors.ErrPythonInstallNotAllowed
	if !errors.As(errorWithoutYes, &notAllowedError) {
		t.Errorf("err = %v, want ErrPythonInstallNotAllowed", errorWithoutYes)
	}
	environment, err := service.RepairProductEnvironment(context.Background(), "crewai", yesPrompter())

	if err != nil || environment.Status != types.ProductEnvironmentReady {
		t.Fatalf("environment = %+v, err = %v; want ready", environment, err)
	}
	installs := fixture.installCommands()
	if len(installs) != 1 || !strings.Contains(strings.Join(installs[0].Command, " "), "crewai==1.0.0") {
		t.Errorf("installs = %v, want the product's own crewai==1.0.0", installs)
	}
}

// waitingSink hands every notice to the test, so an install can wait for the lines it must cause.
type waitingSink struct{ texts chan string }

// Emit sends the text of a notice to the test.
func (sink waitingSink) Emit(event types.Event) error {
	var data types.AssistantTextData
	if err := json.Unmarshal(event.Data, &data); err != nil {
		return err
	}
	if data.Notice {
		sink.texts <- data.Text
	}
	return nil
}

// nextText waits for the next notice.
func (sink waitingSink) nextText(t *testing.T) string {
	t.Helper()

	select {
	case text := <-sink.texts:
		return text
	case <-time.After(10 * time.Second):
		t.Error("no notice came")
		return ""
	}
}

// V10: an install says its size before it starts, and then at every interval that it still runs. The interval is 15
// seconds; the test uses a short one.
func TestPrepareProductEnvironmentSaysThatALongInstallStillRuns(t *testing.T) {
	fixture := newEnvironmentFixture()
	sink := waitingSink{texts: make(chan string, 1000)}
	lines := []string{}
	fixture.runner.Handler = func(request types.ProcessRequest) *testutil.FakeAnswer {
		if installsPackages(request.Command) {
			for range 3 { // the install ends only after three lines
				lines = append(lines, sink.nextText(t))
			}
		}
		return fixture.answer(request)
	}
	fixture.noticeSink = sink
	fixture.progressInterval = 10 * time.Millisecond

	if _, err := fixture.service().PrepareProductEnvironment(context.Background(), "crewai", yesPrompter()); err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(lines[0], "about 570 MB") || !strings.Contains(lines[0], "exports/crewai/.venv") {
		t.Errorf("first line = %q, want the size and the folder", lines[0])
	}
	if !strings.Contains(lines[1], "Still installing") || !strings.Contains(lines[1], "(10ms)") || !strings.Contains(lines[2], "(20ms)") {
		t.Errorf("lines = %q, want that it still runs and for how long", lines[1:])
	}
	if build.InstallProgressInterval != 15*time.Second {
		t.Errorf("interval = %s, want 15 seconds", build.InstallProgressInterval)
	}
}

// F2: deleting a module file of a required distribution while its metadata remains is not ready.
func TestACrewAIRequiredDependencyWithAMissingModuleFileIsNotReady(t *testing.T) {
	product := readyProducts[0]
	fixture, service := newReadyFixture(t, product, readyInstalls[0], "yes", readyForcedPythons[2])
	removePackageFile(t, fixture.projectStore, "exports/crewai/.venv/packages/pydantic/__init__.py")

	environment, err := service.CheckProductEnvironment(context.Background(), types.ProductEnvironmentRequest{Framework: "crewai"})

	if err != nil || environment.Status != types.ProductEnvironmentNotReady || !strings.Contains(environment.Reason, "pydantic") {
		t.Errorf("environment = %+v, err = %v; want not ready because pydantic is incomplete", environment, err)
	}
	if len(fixture.runner.Requests) != 0 {
		t.Errorf("ran %q, want no Python started for the file-only check", fixture.runner.CommandLines())
	}
}

// F2: deleting a module file inside crewai/ while its metadata and __init__.py remain is not ready.
func TestACrewAIWithAMissingPackageFileIsNotReady(t *testing.T) {
	product := readyProducts[0]
	fixture, service := newReadyFixture(t, product, readyInstalls[0], "yes", readyForcedPythons[2])
	removePackageFile(t, fixture.projectStore, "exports/crewai/.venv/packages/crewai/agent.py")

	environment, err := service.CheckProductEnvironment(context.Background(), types.ProductEnvironmentRequest{Framework: "crewai"})

	if err != nil || environment.Status != types.ProductEnvironmentNotReady || !strings.Contains(environment.Reason, "crewai") {
		t.Errorf("environment = %+v, err = %v; want not ready because crewai is incomplete", environment, err)
	}
	if len(fixture.runner.Requests) != 0 {
		t.Errorf("ran %q, want no Python started for the file-only check", fixture.runner.CommandLines())
	}
}

// F6: the file-only check reads the environment's Python version from pyvenv.cfg and reports it.
func TestACrewAIEnvironmentWithAWrongPythonVersionIsNotReadyWithoutStartingPython(t *testing.T) {
	for _, version := range []string{"3.10.9", "3.14.0"} {
		t.Run(version, func(t *testing.T) {
			fixture, service := newReadyFixture(t, readyProducts[0], readyInstalls[0], "yes", readyForcedPythons[2])
			if err := fixture.projectStore.WriteFile("exports/crewai/.venv/pyvenv.cfg", []byte("home = /usr/bin\nversion = "+version+"\n")); err != nil {
				t.Fatal(err)
			}

			environment, err := service.CheckProductEnvironment(context.Background(), types.ProductEnvironmentRequest{Framework: "crewai"})

			if err != nil || environment.Status != types.ProductEnvironmentNotReady {
				t.Fatalf("environment = %+v, err = %v; want not ready for Python %s", environment, err, version)
			}
			if !strings.Contains(environment.Reason, "Python "+version) || !strings.Contains(environment.Reason, "3.11 or newer, below 3.14") {
				t.Errorf("reason = %q, want the version and the supported range", environment.Reason)
			}
			if len(fixture.runner.Requests) != 0 {
				t.Errorf("ran %q, want no Python started for the file-only check", fixture.runner.CommandLines())
			}
		})
	}
}

// F6: a ready CrewAI environment reports its Python version.
func TestACrewAIEnvironmentReportsItsPythonVersion(t *testing.T) {
	fixture, service := newReadyFixture(t, readyProducts[0], readyInstalls[0], "yes", readyForcedPythons[2])

	environment, err := service.CheckProductEnvironment(context.Background(), types.ProductEnvironmentRequest{Framework: "crewai"})

	if err != nil || environment.Status != types.ProductEnvironmentReady || environment.PythonVersion != "3.12.4" {
		t.Errorf("environment = %+v, err = %v; want ready with Python 3.12.4", environment, err)
	}
	if len(fixture.runner.Requests) != 0 {
		t.Errorf("ran %q, want no Python started for the file-only check", fixture.runner.CommandLines())
	}
}

// M4: a dependency without a RECORD is complete when its real module or top_level.txt module exists.
func TestACrewAIDependencyWithoutRecordUsesItsRealModuleName(t *testing.T) {
	prefix := "exports/crewai/.venv/packages"
	writeFile := func(t *testing.T, fixture *environmentFixture, path, content string) {
		t.Helper()
		if err := fixture.projectStore.WriteFile(path, []byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	writePackage := func(t *testing.T, fixture *environmentFixture, name, version, topLevel string, modulePaths ...string) {
		t.Helper()
		distDirectory := prefix + "/" + name + "-" + version + ".dist-info"
		writeFile(t, fixture, distDirectory+"/METADATA", "Metadata-Version: 2.1\nName: "+name+"\nVersion: "+version+"\n")
		if topLevel != "" {
			writeFile(t, fixture, distDirectory+"/top_level.txt", topLevel)
		}
		for _, modulePath := range modulePaths {
			writeFile(t, fixture, prefix+"/"+modulePath, "")
		}
	}
	newFixture := func(t *testing.T) (*environmentFixture, types.ProductEnvironmentService) {
		t.Helper()
		fixture, service := newReadyFixture(t, readyProducts[0], readyInstalls[0], "yes", readyForcedPythons[2])
		metadata := "Metadata-Version: 2.1\nName: crewai\nVersion: 1.15.52\n" +
			"Requires-Dist: pydantic>=2.0\nRequires-Dist: pyyaml\nRequires-Dist: Pillow\n" +
			"Requires-Dist: python-dateutil\nRequires-Dist: weird-pkg\n"
		writeFile(t, fixture, prefix+"/crewai-1.15.52.dist-info/METADATA", metadata)
		writePackage(t, fixture, "pyyaml", "6.0.2", "", "yaml/__init__.py")
		writePackage(t, fixture, "Pillow", "11.0.0", "", "PIL/__init__.py")
		writePackage(t, fixture, "python_dateutil", "2.9.0", "", "dateutil/__init__.py")
		writePackage(t, fixture, "weird_pkg", "1.0.0", "weirdmod\n", "weirdmod/__init__.py")
		return fixture, service
	}

	t.Run("known module names and top_level.txt", func(t *testing.T) {
		fixture, service := newFixture(t)

		environment, err := service.CheckProductEnvironment(context.Background(), types.ProductEnvironmentRequest{Framework: "crewai"})

		if err != nil || environment.Status != types.ProductEnvironmentReady {
			t.Fatalf("environment = %+v, err = %v; want ready", environment, err)
		}
		if len(fixture.runner.Requests) != 0 {
			t.Errorf("ran %q, want no Python started for the file-only check", fixture.runner.CommandLines())
		}
	})

	for _, testCase := range []struct{ name, missing, wantReason string }{
		{"pyyaml module missing", "yaml/__init__.py", "pyyaml is not complete"},
		{"Pillow module missing", "PIL/__init__.py", "pillow is not complete"},
		{"python-dateutil module missing", "dateutil/__init__.py", "python-dateutil is not complete"},
		{"top_level module missing", "weirdmod/__init__.py", "weird-pkg is not complete"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			fixture, service := newFixture(t)
			removePackageFile(t, fixture.projectStore, prefix+"/"+testCase.missing)

			environment, err := service.CheckProductEnvironment(context.Background(), types.ProductEnvironmentRequest{Framework: "crewai"})

			if err != nil || environment.Status != types.ProductEnvironmentNotReady || !strings.Contains(environment.Reason, testCase.wantReason) {
				t.Errorf("environment = %+v, err = %v; want not ready with %q", environment, err, testCase.wantReason)
			}
		})
	}
}
