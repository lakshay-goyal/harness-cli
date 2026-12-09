package cli

import (
	"strings"
	"testing"

	"harness_cli/internal/apperrors"
	"harness_cli/internal/models"
	"harness_cli/internal/services"
)

// reportCommandFakeService returns a fixed result and error and remembers every options value it got.
type reportCommandFakeService struct {
	result          services.RenderedReportFile
	err             error
	receivedOptions []services.ReportRenderOptions
}

// RenderHTML is not used by the command.
func (service *reportCommandFakeService) RenderHTML(report *models.VerifyReport) ([]byte, error) {
	return nil, apperrors.NewErrInvalidInput("report", "RenderHTML must not be called by forge report")
}

// RenderReportFile remembers the options and returns the fixed result and error.
func (service *reportCommandFakeService) RenderReportFile(options services.ReportRenderOptions) (services.RenderedReportFile, error) {
	service.receivedOptions = append(service.receivedOptions, options)
	return service.result, service.err
}

// T23 (R22): the command prints where the page was written, and passes the flags through.
func TestReportCommandPrintsWhereThePageWasWritten(t *testing.T) {
	fakeService := &reportCommandFakeService{result: services.RenderedReportFile{
		OutputPath: ".forge/reports/verify-2026-11-28T09-00.html", DisplayPath: "/work/.forge/reports/verify-2026-11-28T09-00.html", Verdict: "pass",
	}}

	result := runCommandForTest(t, newReportCommand(fakeService), "", "--file", "r/a.json", "--out", "p/a.html")

	if result.ExitCode != apperrors.ExitCodeSuccess {
		t.Fatalf("exit code = %d, stderr = %q", result.ExitCode, result.Stderr)
	}
	if result.Stdout != "Report written to /work/.forge/reports/verify-2026-11-28T09-00.html (verdict: pass).\n" {
		t.Errorf("stdout = %q", result.Stdout)
	}
	want := services.ReportRenderOptions{ReportFile: "r/a.json", ReportFileGiven: true, OutputFile: "p/a.html", OutputFileGiven: true}
	if len(fakeService.receivedOptions) != 1 || fakeService.receivedOptions[0] != want {
		t.Errorf("options = %+v, want one call with %+v", fakeService.receivedOptions, want)
	}
}

// T23 (R22): without flags nothing is marked as given.
func TestReportCommandWithoutFlagsPassesNothingGiven(t *testing.T) {
	fakeService := &reportCommandFakeService{result: services.RenderedReportFile{DisplayPath: "x.html", Verdict: "pass"}}

	result := runCommandForTest(t, newReportCommand(fakeService), "")

	if result.ExitCode != apperrors.ExitCodeSuccess || len(fakeService.receivedOptions) != 1 {
		t.Fatalf("exit code = %d, calls = %d", result.ExitCode, len(fakeService.receivedOptions))
	}
	if fakeService.receivedOptions[0] != (services.ReportRenderOptions{}) {
		t.Errorf("options = %+v, want none given", fakeService.receivedOptions[0])
	}
}

// T24 (R22, R19, E14, E-E07): an empty --file still reaches the service as given, and the error is printed once.
func TestReportCommandWithEmptyFileFlagExitsWithInvalidInput(t *testing.T) {
	fakeService := &reportCommandFakeService{err: apperrors.NewErrInvalidInput("file", "must not be blank")}

	result := runCommandForTest(t, newReportCommand(fakeService), "", "--file", "")

	if result.ExitCode != apperrors.ExitCodeInvalidInput {
		t.Errorf("exit code = %d, want 2", result.ExitCode)
	}
	if len(fakeService.receivedOptions) != 1 || !fakeService.receivedOptions[0].ReportFileGiven || fakeService.receivedOptions[0].OutputFileGiven {
		t.Errorf("options = %+v", fakeService.receivedOptions)
	}
	if strings.Count(result.Stderr, "invalid file") != 1 || result.Stdout != "" {
		t.Errorf("the error must be printed once and nothing on stdout: stdout=%q stderr=%q", result.Stdout, result.Stderr)
	}

	outService := &reportCommandFakeService{err: apperrors.NewErrInvalidInput("out", "must not be blank")}
	runCommandForTest(t, newReportCommand(outService), "", "--out", "")
	if len(outService.receivedOptions) != 1 || !outService.receivedOptions[0].OutputFileGiven {
		t.Errorf("an empty --out must count as given: %+v", outService.receivedOptions)
	}
}

// T25 (R22, R16): no report is exit 3.
func TestReportCommandWithoutReportsExitsNotFound(t *testing.T) {
	fakeService := &reportCommandFakeService{err: apperrors.NewErrReportNotFound("reports")}

	result := runCommandForTest(t, newReportCommand(fakeService), "")

	if result.ExitCode != apperrors.ExitCodeNotFound || !strings.Contains(result.Stderr, "reports") {
		t.Errorf("exit code = %d, stderr = %q", result.ExitCode, result.Stderr)
	}
}

// T26 (R22, E-E08): arguments and unknown flags are Cobra errors and the service is not called.
func TestReportCommandRejectsArguments(t *testing.T) {
	cases := map[string][]string{
		"positional argument": {"x"},
		"unknown flag":        {"--nope"},
		"file without value":  {"--file"},
	}
	for name, arguments := range cases {
		t.Run(name, func(t *testing.T) {
			fakeService := &reportCommandFakeService{}

			result := runCommandForTest(t, newReportCommand(fakeService), "", arguments...)

			if result.ExitCode == apperrors.ExitCodeSuccess || result.Stderr == "" {
				t.Errorf("want an error, got exit %d stderr %q", result.ExitCode, result.Stderr)
			}
			if len(fakeService.receivedOptions) != 0 {
				t.Errorf("the service must not be called")
			}
		})
	}
}
