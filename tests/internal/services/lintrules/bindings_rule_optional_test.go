package lintrules_test

import (
	"testing"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/services/lintrules"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// T10 (slice 14a): L0-02 knows the optional binding "<node>.out.<field>?". The checks stay as strict as for a normal
// binding, except that an optional field gives no "does not require" warning, because the step expects it may be null.

// optionalBindingSpec returns the linear spec with publish's input "text" bound to the given binding.
func optionalBindingSpec(binding string) *designmodels.WorkflowSpec {
	spec := testutil.LintLinearSpec()
	spec.Nodes[2].In = map[string]string{"text": binding}
	return spec
}

// optionalBindingFindings runs L0-02 on the spec.
func optionalBindingFindings(t *testing.T, spec *designmodels.WorkflowSpec) []designmodels.LintFinding {
	t.Helper()

	return lintCheckWithoutPanic(t, lintrules.NewBindingsRule(), types.LintInput{Spec: spec})
}

// A field the schema does not require gives a warning as a normal binding and nothing as an optional one.
func TestBindingsRuleAcceptsAnOptionalBindingToAFieldTheSchemaDoesNotRequire(t *testing.T) {
	normal := optionalBindingFindings(t, optionalBindingSpec("draft.out.link"))
	optional := optionalBindingFindings(t, optionalBindingSpec("draft.out.link?"))

	if len(normal) != 1 || normal[0].Severity != designmodels.LintSeverityWarning {
		t.Fatalf("sanity: an old spec's normal binding to an optional field must give one warning, got %+v", normal)
	}
	if len(optional) != 0 {
		t.Errorf("an optional binding must give no finding, got %+v", optional)
	}
}

// A required field with ? is fine too.
func TestBindingsRuleAcceptsAnOptionalBindingToARequiredField(t *testing.T) {
	findings := optionalBindingFindings(t, optionalBindingSpec("draft.out.text?"))

	if len(findings) != 0 {
		t.Errorf("expected no finding, got %+v", findings)
	}
}

// ? does not hide a field the schema does not have, an unknown node or a node that is not upstream.
func TestBindingsRuleStillRefusesAnOptionalBindingThatIsWrong(t *testing.T) {
	for _, binding := range []string{"draft.out.nope?", "missing.out.text?", "publish.out.text?"} {
		t.Run(binding, func(t *testing.T) {
			findings := optionalBindingFindings(t, optionalBindingSpec(binding))

			if len(findings) != 1 || findings[0].Severity != designmodels.LintSeverityError {
				t.Errorf("expected one error, got %+v", findings)
			}
		})
	}
}

// ? belongs after a field: on a whole output it is not a binding.
func TestBindingsRuleRefusesAQuestionMarkOnAWholeOutput(t *testing.T) {
	findings := optionalBindingFindings(t, optionalBindingSpec("draft.out?"))

	if len(findings) != 1 || findings[0].Severity != designmodels.LintSeverityError {
		t.Errorf("expected one error, got %+v", findings)
	}
}
