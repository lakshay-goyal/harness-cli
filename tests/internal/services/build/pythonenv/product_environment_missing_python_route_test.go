package pythonenv_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/designmodels"
)

// A missing Python that uv could download, without a yes, names the chat route of the step that asked: research
// says to run the research again, the build of a product without packages says to build again. Running the research
// again from the build would make design and build stale, so the build never names it.
func TestAMissingPythonNamesTheRouteOfTheStepThatAsked(t *testing.T) {
	testCases := []struct {
		name          string
		check         func(fixture *environmentFixture) error
		expectedRoute string
		wrongRoute    string
	}{
		{name: "research", expectedRoute: "run the research again (run_research)", wrongRoute: "(run_build)",
			check: func(fixture *environmentFixture) error {
				return fixture.service().GuardPythonCanBeUsed(context.Background(), "crewai", nil)
			}},
		{name: "build of a product without packages", expectedRoute: "build again (run_build)", wrongRoute: "(run_research)",
			check: func(fixture *environmentFixture) error {
				// A plain Python product whose only step is code needs no packages, only a Python.
				codeOnlySpec := &designmodels.WorkflowSpec{Nodes: []designmodels.SpecNode{{ID: "save", Kind: designmodels.NodeKindTransform}}}
				_, err := fixture.serviceFor(codeOnlySpec).PrepareProductEnvironment(context.Background(), "python", nil)
				return err
			}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newEnvironmentFixture()
			fixture.finder.Err = sharederrors.NewErrFrameworkRuntimeMissing("python", "no Python fits", "uv python install 3.12")

			err := testCase.check(fixture)

			var missingError *sharederrors.ErrFrameworkRuntimeMissing
			if !errors.As(err, &missingError) {
				t.Fatalf("err = %v, want ErrFrameworkRuntimeMissing", err)
			}
			if !strings.Contains(err.Error(), testCase.expectedRoute) || strings.Contains(err.Error(), testCase.wrongRoute) {
				t.Errorf("err = %q, want the route %q and not %q", err.Error(), testCase.expectedRoute, testCase.wrongRoute)
			}
			if !strings.Contains(err.Error(), "uv python install 3.12") {
				t.Errorf("err = %q, want the install command too", err.Error())
			}
			fixture.requireNothingChanged(t)
		})
	}
}
