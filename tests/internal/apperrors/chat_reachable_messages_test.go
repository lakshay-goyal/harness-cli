package apperrors_test

import (
	"regexp"
	"strings"
	"testing"

	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/apperrors/deployerrors"
	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/apperrors/intakeerrors"
	"harness_cli/internal/apperrors/monitorerrors"
	"harness_cli/internal/apperrors/researcherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/apperrors/simulateerrors"
	"harness_cli/internal/apperrors/verifyerrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/buildrepositories"
	"harness_cli/internal/services/adopt"
	"harness_cli/internal/services/shared"
)

// internalCommandPattern finds "forge <subcommand>" for a command a person cannot run: since D1697 only bare forge,
// forge -p and forge login are registered for them.
var internalCommandPattern = regexp.MustCompile(`\bforge (init|status|version|intake|intent|research|gaps|design|spec|build|` +
	`simulate|verify|accept|deploy|undeploy|update|rollback|monitor|report|resume|recipes|bench|adopt|exec|new|runs|logs|` +
	`approvals|approve|claims|compile|eval|history|labels|metrics|probe|run|start|lint|diagram|pick|decide|sign|validate)\b`)

// handEditPattern finds advice to delete, remove, put back or set something in a .forge file by hand.
var handEditPattern = regexp.MustCompile(`(?i)\b(delete|remove|put|set)\b[^.;]*\.forge/`)

// allowedHandEdit is the one .forge hand edit a person may make; it is taken out before handEditPattern looks.
const allowedHandEdit = `set "framework" in .forge/config.json`

// chatReachableMessage is one text the forge chat session can show and the chat route it must name.
type chatReachableMessage struct {
	name              string
	text              string
	expectedRoute     string // a tool name in parentheses, or the plain words that say the chat cannot do it
	allowsLockFileFix bool   // the only fix is deleting a stale lock file, which nothing in the chat can do
}

// chatReachableMessages builds every rewritten message the agent can show; each names a route that works in the chat.
func chatReachableMessages() []chatReachableMessage {
	signedTarget := &sharedmodels.ProductTarget{Framework: "n8n", Hosting: "n8n_self_hosted"}
	otherTarget := &sharedmodels.ProductTarget{Framework: "crewai", Hosting: "this_computer"}
	problems := []sharederrors.FrameworkProblem{{Stage: "build", Expected: "crewai", Found: "python", Source: "exports/crewai"}}
	return []chatReachableMessage{
		{name: "project not found", text: sharederrors.NewErrProjectNotFound("/work").Error(), expectedRoute: "(start_project)"},
		{name: "intent not found", text: intakeerrors.NewErrIntentNotFound("/work/.forge/intent.yaml").Error(), expectedRoute: "(start_project)"},
		{name: "intent invalid", text: intakeerrors.NewErrIntentInvalid(2).Error(), expectedRoute: "(sign_intent)"},
		{name: "recipe not found", text: intakeerrors.NewErrRecipeNotFound("a/b").Error(), expectedRoute: `no recipe is named "a/b"`},
		{name: "research intent not signed", text: researcherrors.NewErrResearchIntentNotSigned("no intent").Error(), expectedRoute: "(sign_intent)"},
		{name: "facets of another intent", text: researcherrors.NewErrFacetProgressForOtherIntent("0123456789", "9f2c4a7e00").Error(),
			expectedRoute: "(run_research with from_scratch)"},
		{name: "research artifact not found", text: researcherrors.NewErrResearchArtifactNotFound("research/gaps.json").Error(), expectedRoute: "(run_research)"},
		{name: "must gap rejected", text: researcherrors.NewErrMustGapRejected([]string{"G1"}).Error(), expectedRoute: "(decide_gaps)"},
		{name: "gaps already decided", text: researcherrors.NewErrGapsAlreadyDecided().Error(), expectedRoute: "(run_research with from_scratch)"},
		{name: "spec not found", text: designerrors.NewErrSpecNotFound(".forge/spec.yaml").Error(), expectedRoute: "(run_design)"},
		{name: "variant not found", text: designerrors.NewErrVariantNotFound("B", "variants/B/spec.yaml").Error(), expectedRoute: "(run_design)"},
		{name: "variant file corrupt", text: designerrors.NewErrVariantFileCorrupt("variants/B/spec.yaml", "bad yaml", nil).Error(), expectedRoute: "(run_design)"},
		{name: "variant changed", text: designerrors.NewErrVariantChanged("B", "variants/B/spec.yaml").Error(), expectedRoute: "(run_design)"},
		{name: "no pickable variant", text: designerrors.NewErrNoPickableVariant([]string{"A", "B"}, []string{"L0-07 x: no verify block"}).Error(), expectedRoute: "(run_design)"},
		{name: "simulation not built", text: simulateerrors.NewErrSimulationNotBuilt("/work/src/main.ts").Error(), expectedRoute: "(run_build)"},
		{name: "simulation not found", text: simulateerrors.NewErrSimulationNotFound().Error(), expectedRoute: "(run_simulation)"},
		{name: "no simulation run to accept", text: verifyerrors.NewErrNoSimulationRun().Error(), expectedRoute: "(run_verify)"},
		{name: "acceptance run incomplete", text: verifyerrors.NewErrAcceptanceRunIncomplete("sim-1", "failed", "bad").Error(), expectedRoute: "(run_simulation)"},
		{name: "simulation rejected", text: verifyerrors.NewErrSimulationRejected("sim-1", 1, 4).Error(), expectedRoute: "(run_simulation)"},
		{name: "verify input missing", text: verifyerrors.NewErrVerifyInputMissing("intent.yaml").Error(), expectedRoute: "(start_project)"},
		{name: "simulation output not found", text: verifyerrors.NewErrSimulationOutputNotFound("sim-1", "sim/sim-1/summary.json").Error(),
			expectedRoute: "(run_simulation)"},
		{name: "report not found", text: monitorerrors.NewErrReportNotFound(".forge/reports").Error(), expectedRoute: "(run_verify)"},
		{name: "deployed workflow immutable", text: deployerrors.NewErrDeployedWorkflowImmutable("the build", "x-posts", "live").Error(),
			expectedRoute: "not available from the chat yet"},
		{name: "event log corrupt", text: sharederrors.NewErrEventLogCorrupt("runs/run-1/events.jsonl", 3, "not valid JSON", nil).Error(),
			expectedRoute: "ask Forge in the chat to continue"},
		{name: "python install not allowed", text: builderrors.NewErrPythonInstallNotAllowed("crewai", "exports/crewai/.venv", "python_environment.crewai",
			"Ask Forge in the chat to build again (run_build) and answer yes when it asks").Error(),
			expectedRoute: "(run_build)"},
		{name: "built not run", text: builderrors.NewErrBuiltNotRun("crewai", "exports/crewai/.venv", "python_environment.crewai", "its packages are not installed").Error(),
			expectedRoute: "(run_build)"},
		{name: "built not run for the agent sdk", text: builderrors.NewErrBuiltNotRun("agent-sdk", "exports/agent-sdk", "agent_sdk_install", "npm ci never ran").Error(),
			expectedRoute: "(run_build)"},
		{name: "python environment not made by forge", text: builderrors.NewErrPythonEnvironmentNotForges("crewai", "exports/crewai/.venv").Error(),
			expectedRoute: "(run_build)"},
		{name: "python environment is a link", text: builderrors.NewErrPythonEnvironmentIsLink("crewai", "exports/crewai/.venv", "exports/crewai/.venv", "the install never finished").Error(),
			expectedRoute: "(run_build)"},
		{name: "python environment under a link", text: builderrors.NewErrPythonEnvironmentIsLink("crewai", "exports/crewai/.venv", "exports", "the install never finished").Error(),
			expectedRoute: "(run_build)"},
		{name: "python install lock left", text: builderrors.NewErrPythonInstallLockLeft("crewai", 4242, "/work/.forge/python-install.lock.takeover").Error(),
			expectedRoute: "(run_build)", allowsLockFileFix: true},
		{name: "python packages not added", text: builderrors.NewErrPythonPackagesNotAdded("crewai", "exports/crewai/.venv", "no wheel", nil).Error(),
			expectedRoute: "(run_build)"},
		{name: "deployed framework mismatch", text: sharederrors.NewErrDeployedFrameworkMismatch("crewai", "n8n").Error(), expectedRoute: "(sign_intent)"},
		{name: "signed target missing", text: sharederrors.NewErrSignedTargetMissing("n8n").Error(), expectedRoute: "(sign_intent)"},
		{name: "spec names no target", text: sharederrors.NewErrSpecTargetMismatch(nil, signedTarget).Error(), expectedRoute: "(run_design)"},
		{name: "spec names another target", text: sharederrors.NewErrSpecTargetMismatch(otherTarget, signedTarget).Error(), expectedRoute: "(run_design)"},
		{name: "framework evidence mismatch", text: sharederrors.NewErrFrameworkEvidenceMismatch(problems).Error(), expectedRoute: "(run_build)"},
		{name: "framework not proven", text: sharederrors.NewErrFrameworkNotProven(problems).Error(), expectedRoute: "(run_design, run_build, run_simulation or run_verify)"},
		{name: "data handling undeclared", text: designerrors.NewErrDataHandlingUndeclared("a", []string{"send"}).Error(), expectedRoute: "(run_design)"},
		{name: "data handling not recorded", text: designerrors.NewErrDataHandlingNotRecorded().Error(), expectedRoute: "(run_design)"},
		{name: "data handling stale", text: designerrors.NewErrDataHandlingStale("0123456789", "9f2c4a7e00").Error(), expectedRoute: "(run_design)"},
		{name: "data handling file corrupt", text: designerrors.NewErrDataHandlingFileCorrupt("data_handling.json", "not JSON", nil).Error(), expectedRoute: "(run_design)"},
		{name: "nothing deployed", text: deployerrors.NewErrDeploymentNotFound(".forge/deployment.json").Error(), expectedRoute: "not available from the chat yet"},
		{name: "already deployed", text: deployerrors.NewErrAlreadyDeployed("x-posts", "live").Error(), expectedRoute: "not available from the chat yet"},
		{name: "compiled workflow not found", text: deployerrors.NewErrCompiledWorkflowNotFound("/work").Error(), expectedRoute: "(run_build)"},
		{name: "framework export not found", text: deployerrors.NewErrFrameworkExportNotFound("crewai", "exports/crewai/main.py").Error(), expectedRoute: "(run_build)"},
		{name: "deployed spec changed", text: deployerrors.NewErrDeployedSpecChanged("0123456789", "9f2c4a7e00").Error(), expectedRoute: "not available from the chat yet"},
		{name: "default failure notice", text: shared.DefaultFailureNotify, expectedRoute: "the workflow's own run records"},
		{name: "default failure notice of an adopted workflow", text: adopt.AdoptDefaultFailureNotify, expectedRoute: "the workflow's own run records"},
		{name: ".env.example header", text: buildrepositories.EnvExampleHeader, expectedRoute: "(check_secrets)"},
		{name: ".env header", text: buildrepositories.EnvFileHeader, expectedRoute: "(check_secrets)"},
	}
}

// Every message the chat can show names a route that works in the chat, and never an internal command or a hand edit
// of a .forge file.
func TestChatReachableMessagesNameOnlyChatRoutes(t *testing.T) {
	for _, testCase := range chatReachableMessages() {
		t.Run(testCase.name, func(t *testing.T) {
			text := testCase.text

			internalCommand := internalCommandPattern.FindString(text)
			handEdit := handEditPattern.FindString(strings.ReplaceAll(text, allowedHandEdit, ""))
			isLockFileFix := testCase.allowsLockFileFix && strings.Contains(handEdit, "delete")

			if internalCommand != "" {
				t.Errorf("message names the internal command %q: %s", internalCommand, text)
			}
			if handEdit != "" && !isLockFileFix {
				t.Errorf("message asks for a hand edit of a .forge file (%q): %s", handEdit, text)
			}
			if !strings.Contains(text, testCase.expectedRoute) {
				t.Errorf("message does not name the chat route %q: %s", testCase.expectedRoute, text)
			}
		})
	}
}

// The pattern itself catches the old texts, so the test above cannot pass by accident.
func TestChatRoutePatternsCatchTheOldTexts(t *testing.T) {
	oldTexts := []string{
		"no forge project found in /work (run `forge init <name>` first)",
		`must gap G1 was rejected without an override; the build stays blocked (run "forge gaps decide" to change it)`,
		"Set the target in .forge/spec.yaml back, or run the design again",
		"Put the target back in .forge/intent.yaml, or run forge and sign again",
		"forge status",
		"no data-handling record for the picked spec; run forge design pick first",
		"spec.yaml changed since deploy (01234567… → 9f2c4a7e…); the live version is immutable: use forge update or deploy again",
	}

	for _, oldText := range oldTexts {
		isCaught := internalCommandPattern.MatchString(oldText) || handEditPattern.MatchString(oldText)

		if !isCaught {
			t.Errorf("the patterns miss the old text %q", oldText)
		}
	}
}
