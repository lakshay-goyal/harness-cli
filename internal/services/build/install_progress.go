package build

import (
	"context"
	"strconv"
	"time"

	compiletarget "harness_cli/compile-target"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/services/shared"
)

// InstallProgressInterval is how often a long install says that it still runs.
const InstallProgressInterval = 15 * time.Second

// What the person reads before and while an install runs.
const (
	installStillText  = "Still installing the Python packages of "
	downloadStartText = "Downloading Python 3.12 with uv into uv's own folder. Your system Python is not changed."
	downloadStillText = "Still downloading Python 3.12"
	addStartText      = "Adding the missing Python packages to "
	addStartEnd       = ". The folder is not emptied, so the deployed product goes on."
)

// installSizeOf is about how many megabytes the packages of a product take; 0 when nobody knows.
func installSizeOf(run productEnvironmentRun) (int, error) {
	megabytes := 0
	for _, packageLine := range run.packages {
		packageVersion, err := compiletarget.VersionOfPackage(packageLine)
		if err != nil {
			return 0, err
		}
		// The sizes are of whole environments, which share most of their packages: the biggest one counts.
		megabytes = max(megabytes, packageVersion.InstallMegabytes)
	}
	return megabytes, nil
}

// installStartText is the line before an install: what goes where, and how big it gets.
func installStartText(run productEnvironmentRun) (string, error) {
	if run.worksAlready {
		return addStartText + compiletarget.PythonEnvironmentDirectoryOf(run.framework) + addStartEnd, nil
	}
	megabytes, err := installSizeOf(run)
	if err != nil {
		return "", err
	}
	return "Installing the Python packages of " + run.framework + " into " + compiletarget.PythonEnvironmentDirectoryOf(run.framework) +
		": about " + strconv.Itoa(megabytes) + " MB. This can take a few minutes. Your system Python is not changed.", nil
}

// runWithProgress runs one long step. It says startText before it, and stillText every 15 seconds until it ends, so a
// long install never looks like a stopped one.
func (service *productEnvironmentService) runWithProgress(ctx context.Context, startText string, stillText string, step func(context.Context) error) error {
	// 1. Say what starts now.
	service.sayProgress(startText)
	// 2. Run the step, and next to it a watch that ends when the step does.
	stepIsDone, markStepDone := context.WithCancel(ctx)
	defer markStepDone()
	runStep := func(stepContext context.Context) error {
		defer markStepDone()
		return step(stepContext)
	}
	sayStillRunning := func(context.Context) error {
		service.sayUntilDone(stepIsDone, stillText)
		return nil
	}
	tasks := []func(context.Context) error{runStep, sayStillRunning}
	taskErrors := shared.RunBounded(ctx, tasks, len(tasks))
	// 3. Only the step itself can fail.
	return taskErrors[0]
}

// sayUntilDone repeats one line with the time that passed, until the step is done (ADR 0005, amendment 2026-12-17).
func (service *productEnvironmentService) sayUntilDone(stepIsDone context.Context, stillText string) {
	ticker := time.NewTicker(service.dependencies.ProgressInterval)
	defer ticker.Stop()
	passed := time.Duration(0)
	for {
		select {
		case <-stepIsDone.Done():
			return
		case <-ticker.C:
			passed += service.dependencies.ProgressInterval
			service.sayProgress(stillText + " (" + passed.String() + ")")
		}
	}
}

// sayProgress shows one line to the person. A line that cannot be shown never stops an install.
func (service *productEnvironmentService) sayProgress(text string) {
	if service.dependencies.EventSink == nil {
		return
	}
	now := service.dependencies.CurrentTime()
	runID, err := intake.NewIntakeRunID(now)
	if err == nil {
		err = shared.EmitNotice(service.dependencies.EventSink, runID, now, text)
	}
	if err != nil {
		service.dependencies.Logger.Warn("could not show the install progress", "error", err)
	}
}
