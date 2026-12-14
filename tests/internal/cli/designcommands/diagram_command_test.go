package designcommands_test

import (
	"strings"
	"testing"

	designcommands "harness_cli/internal/cli/designcommands"

	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/cli/clitest"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/services/design"
)

// diagramCommandFakeService returns a fixed result and error and remembers every options value it got.
type diagramCommandFakeService struct {
	result          design.SpecDiagramResult
	err             error
	receivedOptions []design.SpecDiagramOptions
}

// RenderDiagram remembers the options and returns the fixed result and error.
func (service *diagramCommandFakeService) RenderDiagram(options design.SpecDiagramOptions) (design.SpecDiagramResult, error) {
	service.receivedOptions = append(service.receivedOptions, options)
	return service.result, service.err
}

// DrawSpec is not used by the command.
func (service *diagramCommandFakeService) DrawSpec(spec *designmodels.WorkflowSpec) (design.SpecDiagramResult, error) {
	return design.SpecDiagramResult{}, sharederrors.NewErrInvalidInput("spec", "DrawSpec must not be called by forge diagram")
}

// diagramCommandSource is a small Mermaid source for the fake service.
const diagramCommandSource = "flowchart TD\n    trigger([\"Trigger: manual\"])\n    n1[\"a: action, none\"]\n    trigger --> n1\n"

// T31 (R23, R17): without --out the command prints only the source and exits 0.
func TestDiagramCommandPrintsOnlyTheMermaidSource(t *testing.T) {
	fakeService := &diagramCommandFakeService{result: design.SpecDiagramResult{Source: diagramCommandSource, SpecHash: strings.Repeat("a", 64)}}

	result := clitest.RunCommand(t, designcommands.NewDiagramCommand(fakeService), "")

	if result.ExitCode != sharederrors.ExitCodeSuccess || result.Stderr != "" {
		t.Fatalf("exit code = %d, stderr = %q", result.ExitCode, result.Stderr)
	}
	if result.Stdout != diagramCommandSource {
		t.Errorf("stdout = %q, want exactly the source", result.Stdout)
	}
	if len(fakeService.receivedOptions) != 1 || fakeService.receivedOptions[0] != (design.SpecDiagramOptions{}) {
		t.Errorf("options = %+v, want one call with nothing given", fakeService.receivedOptions)
	}
}

// T32 (R23, R17): with --out the command prints where it wrote and the first 12 hash characters, and no source.
func TestDiagramCommandWithOutPrintsWhereItWrote(t *testing.T) {
	fakeService := &diagramCommandFakeService{result: design.SpecDiagramResult{
		Source: diagramCommandSource, SpecHash: "0123456789abcdef" + strings.Repeat("0", 48), OutputPath: "d.mmd", DisplayPath: "/work/d.mmd",
	}}

	result := clitest.RunCommand(t, designcommands.NewDiagramCommand(fakeService), "", "--variant", "b", "--out", "d.mmd")

	if result.ExitCode != sharederrors.ExitCodeSuccess {
		t.Fatalf("exit code = %d, stderr = %q", result.ExitCode, result.Stderr)
	}
	if result.Stdout != "Diagram written to /work/d.mmd (spec hash 0123456789ab).\n" {
		t.Errorf("stdout = %q", result.Stdout)
	}
	want := design.SpecDiagramOptions{Variant: "b", VariantGiven: true, OutputFile: "d.mmd", OutputFileGiven: true}
	if len(fakeService.receivedOptions) != 1 || fakeService.receivedOptions[0] != want {
		t.Errorf("options = %+v, want one call with %+v", fakeService.receivedOptions, want)
	}
}

// T33 (R23, R12, R15): an empty --variant or --out reaches the service as given, and the error is printed once.
func TestDiagramCommandWithEmptyFlagsReachesTheServiceAsGiven(t *testing.T) {
	variantService := &diagramCommandFakeService{err: sharederrors.NewErrInvalidInput("variant", "must be a, b or c")}
	outService := &diagramCommandFakeService{err: sharederrors.NewErrInvalidInput("out", "must not be blank")}

	variantResult := clitest.RunCommand(t, designcommands.NewDiagramCommand(variantService), "", "--variant", "")
	outResult := clitest.RunCommand(t, designcommands.NewDiagramCommand(outService), "", "--out", "")

	if variantResult.ExitCode != sharederrors.ExitCodeInvalidInput || outResult.ExitCode != sharederrors.ExitCodeInvalidInput {
		t.Errorf("exit codes = %d and %d, want 2", variantResult.ExitCode, outResult.ExitCode)
	}
	if len(variantService.receivedOptions) != 1 || !variantService.receivedOptions[0].VariantGiven || variantService.receivedOptions[0].OutputFileGiven {
		t.Errorf("variant options = %+v", variantService.receivedOptions)
	}
	if len(outService.receivedOptions) != 1 || !outService.receivedOptions[0].OutputFileGiven || outService.receivedOptions[0].VariantGiven {
		t.Errorf("out options = %+v", outService.receivedOptions)
	}
	if strings.Count(variantResult.Stderr, "invalid variant") != 1 || variantResult.Stdout != "" {
		t.Errorf("the error must be printed once and nothing on stdout: stdout=%q stderr=%q", variantResult.Stdout, variantResult.Stderr)
	}
}

// T34 (R23, R13): no spec is exit 3.
func TestDiagramCommandWithoutASpecExitsNotFound(t *testing.T) {
	fakeService := &diagramCommandFakeService{err: designerrors.NewErrSpecNotFound("spec.yaml")}

	result := clitest.RunCommand(t, designcommands.NewDiagramCommand(fakeService), "")

	if result.ExitCode != sharederrors.ExitCodeNotFound || !strings.Contains(result.Stderr, "spec.yaml") {
		t.Errorf("exit code = %d, stderr = %q", result.ExitCode, result.Stderr)
	}
}

// T35 (R23): arguments and unknown flags are Cobra errors and the service is not called.
func TestDiagramCommandRejectsArguments(t *testing.T) {
	cases := []struct {
		name      string
		arguments []string
	}{
		{"positional argument", []string{"x"}},
		{"unknown flag", []string{"--nope"}},
		{"variant no value", []string{"--variant"}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			fakeService := &diagramCommandFakeService{}

			result := clitest.RunCommand(t, designcommands.NewDiagramCommand(fakeService), "", testCase.arguments...)

			if result.ExitCode == sharederrors.ExitCodeSuccess || result.Stderr == "" {
				t.Errorf("want an error, got exit %d stderr %q", result.ExitCode, result.Stderr)
			}
			if len(fakeService.receivedOptions) != 0 {
				t.Errorf("the service must not be called")
			}
		})
	}
}

// T41 (R17, E36): a hash shorter than 12 characters, or blank, never panics when printed.
func TestDiagramCommandWithOutHandlesShortHashes(t *testing.T) {
	for _, hash := range []string{"abc", ""} {
		t.Run("hash "+hash, func(t *testing.T) {
			fakeService := &diagramCommandFakeService{result: design.SpecDiagramResult{SpecHash: hash, OutputPath: "d.mmd", DisplayPath: "/work/d.mmd"}}

			result := clitest.RunCommand(t, designcommands.NewDiagramCommand(fakeService), "", "--out", "d.mmd")

			if result.ExitCode != sharederrors.ExitCodeSuccess || !strings.HasPrefix(result.Stdout, "Diagram written to /work/d.mmd (spec hash "+hash) {
				t.Errorf("exit code = %d, stdout = %q, stderr = %q", result.ExitCode, result.Stdout, result.Stderr)
			}
		})
	}
}
