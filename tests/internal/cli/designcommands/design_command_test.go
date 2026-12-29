package designcommands_test

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	designcommands "harness_cli/internal/cli/designcommands"
	"harness_cli/internal/types"

	"harness_cli/internal/adapters/prompteradapters"
	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/cli/clitest"
	"harness_cli/internal/cli/sharedcommands"
	"harness_cli/internal/dtos/designdtos"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
)

// designCommandExpectedTable is the §4.9 variant table of designCommandTestOutcome plus the flow story,
// framework note and checks line of S05.
const designCommandExpectedTable = "design · 3 variants · run run-20261128T090000-a1b2c3\n" +
	"Every hour → node a → node b → node c → node d → node e → node f → node g\n" +
	"Framework: typescript. Forge builds and runs the TypeScript workflow.\n" +
	"Checks: 17 of 17 passed. Your rule \"approve every email\" is kept.\n" +
	"  a simplest     score 0.81  $1.20/mo  ~15 approvals/wk  lint pass  review pass\n" +
	"  b cheapest     score 0.88  $2.10/mo  10 approvals then 0  lint pass  review fix (1 major)\n" +
	"  c careful      score 0.74  cost unknown  0 approvals  lint fail (2 errors)  review pass\n"

// designCommandPickQuestion is the §4.7 pick question the fake service asks.
var designCommandPickQuestion = sharedmodels.Question{
	ID:          "design.pick_variant",
	Slot:        "variant",
	Kind:        sharedmodels.QuestionKindSingleChoice,
	Text:        "Pick a design variant",
	Options:     []sharedmodels.QuestionOption{{Value: "a", Label: "a simplest"}, {Value: "b", Label: "b cheapest"}},
	Recommended: "b",
	Why:         "Highest weighted design score among variants that passed lint.",
}

// designCommandFakeService records every call and returns scripted results. With askPickQuestion set,
// RunDesign asks the pick question through the prompter it was given and sets Picked to the answer.
type designCommandFakeService struct {
	outcome         designmodels.DesignOutcome
	runError        error
	askPickQuestion bool
	pickError       error
	diff            designmodels.VariantDiff
	diffError       error
	counts          []int
	prompters       []types.Prompter
	pickedLetters   []string
	diffedLetters   [][2]string
}

// ProposeVariants is not called by the commands.
func (service *designCommandFakeService) ProposeVariants(ctx context.Context, count int) ([]designmodels.DesignVariant, error) {
	return service.outcome.Variants, service.runError
}

// RunDesign records the count and prompter, optionally asks the pick question, and returns the script.
func (service *designCommandFakeService) RunDesign(ctx context.Context, count int, prompter types.Prompter) (designmodels.DesignOutcome, error) {
	service.counts = append(service.counts, count)
	service.prompters = append(service.prompters, prompter)
	outcome := service.outcome
	if !service.askPickQuestion || prompter == nil {
		return outcome, service.runError
	}
	answer, err := prompter.Ask(designCommandPickQuestion)
	if err != nil {
		return outcome, err
	}
	outcome.Picked = answer.Values[0]
	return outcome, service.runError
}

// PickVariant records the letter and returns the scripted error.
func (service *designCommandFakeService) PickVariant(letter string) error {
	service.pickedLetters = append(service.pickedLetters, letter)
	return service.pickError
}

// DiffVariants records the letters and returns the script.
func (service *designCommandFakeService) DiffVariants(leftLetter string, rightLetter string) (designmodels.VariantDiff, error) {
	service.diffedLetters = append(service.diffedLetters, [2]string{leftLetter, rightLetter})
	return service.diff, service.diffError
}

func (service *designCommandFakeService) RepairSpec(context.Context, types.SpecRepairRequest, types.Prompter) (designmodels.SpecRepairOutcome, error) {
	return designmodels.SpecRepairOutcome{}, nil
}

func (service *designCommandFakeService) ConfirmHandEditedSpec(context.Context, types.Prompter) (designmodels.SpecEditOutcome, error) {
	return designmodels.SpecEditOutcome{}, nil
}

// callCount is how many service calls the commands made.
func (service *designCommandFakeService) callCount() int {
	return len(service.counts) + len(service.pickedLetters) + len(service.diffedLetters)
}

// designCommandTestVariant builds one variant with the given score, cost, approvals, lint and review.
func designCommandTestVariant(letter string, style string, total float64, nodeCount int) designmodels.DesignVariant {
	nodes := []designmodels.SpecNode{}
	for index := 0; index < nodeCount; index++ {
		nodes = append(nodes, designmodels.SpecNode{ID: "node_" + string(rune('a'+index)), Kind: "transform"})
	}
	return designmodels.DesignVariant{
		Record: designmodels.VariantRecord{SchemaVersion: designmodels.CurrentVariantRecordSchemaVersion, Letter: letter, Style: style, Title: "Variant " + letter},
		Spec: &designmodels.WorkflowSpec{
			Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Every: "1h"},
			Nodes:   nodes,
		},
		Lint: designmodels.VariantLint{
			SchemaVersion: designmodels.CurrentVariantLintSchemaVersion,
			Passed:        true,
			Report:        designmodels.LintReport{RulesRun: 17, Passed: true, Findings: []designmodels.LintFinding{}},
		},
		Review: designmodels.SpecReview{Verdict: designmodels.SpecReviewVerdictPass, Findings: []designmodels.SpecReviewFinding{}},
		Score:  designmodels.DesignScore{Total: total, CostKnown: true, ApprovalsKnown: true},
	}
}

// designCommandTestOutcome is the §4.9 example: a, b and c, b recommended, nothing picked yet.
func designCommandTestOutcome() designmodels.DesignOutcome {
	variantA := designCommandTestVariant("a", designmodels.VariantStyleSimplest, 0.81, 6)
	variantA.Score.MonthlyCostUSD = 1.2
	variantA.Score.ApprovalsPerWeek = 15
	variantB := designCommandTestVariant("b", designmodels.VariantStyleCheapest, 0.88, 7)
	variantB.Score.MonthlyCostUSD = 2.1
	variantB.Score.OneTimeApprovals = 10
	variantB.Review = designmodels.SpecReview{Verdict: designmodels.SpecReviewVerdictFix, Findings: []designmodels.SpecReviewFinding{{Severity: designmodels.SpecReviewSeverityMajor}}}
	variantC := designCommandTestVariant("c", designmodels.VariantStyleCareful, 0.74, 5)
	variantC.Score.CostKnown = false
	variantC.Lint = designmodels.VariantLint{SchemaVersion: designmodels.CurrentVariantLintSchemaVersion, Passed: false, ErrorCount: 2, Report: designmodels.LintReport{RulesRun: 17, Passed: false, Findings: []designmodels.LintFinding{}}}
	return designmodels.DesignOutcome{
		DesignRunID:  "run-20261128T090000-a1b2c3",
		Variants:     []designmodels.DesignVariant{variantA, variantB, variantC},
		Recommended:  "b",
		Framework:    "typescript",
		ApprovalRule: "approve every email",
	}
}

// designCommandPickedOutcome is the §4.9 example after b was picked.
func designCommandPickedOutcome() designmodels.DesignOutcome {
	outcome := designCommandTestOutcome()
	outcome.Picked = "b"
	return outcome
}

// designCommandDecodeResult decodes stdout strictly as one DesignResultDTO document.
func designCommandDecodeResult(t *testing.T, standardOutput string) designdtos.DesignResultDTO {
	t.Helper()

	decoder := json.NewDecoder(strings.NewReader(standardOutput))
	decoder.DisallowUnknownFields()
	var result designdtos.DesignResultDTO
	if err := decoder.Decode(&result); err != nil {
		t.Fatalf("expected stdout to be a DesignResultDTO, got %q: %v", standardOutput, err)
	}
	if decoder.More() {
		t.Fatalf("expected one JSON document on stdout, got %q", standardOutput)
	}
	return result
}

// T40 (R24, §4.9): forge design prints the exact variant table and pick line, and passes --variants through.
func TestDesignCommandPrintsTheVariantTableAndThePick(t *testing.T) {
	testCases := []struct {
		name          string
		outcome       designmodels.DesignOutcome
		arguments     []string
		expectedCount int
		expectedText  string
	}{
		{name: "picked", outcome: designCommandPickedOutcome(), arguments: []string{"--variants", "3"}, expectedCount: 3,
			expectedText: designCommandExpectedTable + "recommended: b\npicked: b → .forge/spec.yaml\n"},
		{name: "default count is one", outcome: designCommandTestOutcome(), arguments: []string{"--no-pick"}, expectedCount: 1,
			expectedText: designCommandExpectedTable + "recommended: b\npick one with: forge design pick <letter>\n"},
		{name: "not picked with two variants", outcome: designCommandTestOutcome(), arguments: []string{"--variants", "2", "--no-pick"}, expectedCount: 2,
			expectedText: designCommandExpectedTable + "recommended: b\npick one with: forge design pick <letter>\n"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			designService := &designCommandFakeService{outcome: testCase.outcome}

			result := clitest.RunCommand(t, designcommands.NewDesignCommand(designService), "", testCase.arguments...)

			if result.ExitCode != sharederrors.ExitCodeSuccess {
				t.Fatalf("expected success, got exit %d and stderr %q", result.ExitCode, result.Stderr)
			}
			if result.Stdout != testCase.expectedText {
				t.Errorf("unexpected output:\n%s\nwant:\n%s", result.Stdout, testCase.expectedText)
			}
			if len(designService.counts) != 1 || designService.counts[0] != testCase.expectedCount || designService.callCount() != 1 {
				t.Errorf("expected one RunDesign call with count %d, got %v", testCase.expectedCount, designService.counts)
			}
		})
	}
}

// T4: a failed lint shows the failure count in the checks line.
func TestDesignCommandShowsTheFailureCountWhenLintFailed(t *testing.T) {
	outcome := designCommandTestOutcome()
	outcome.Recommended = ""
	outcome.Variants = outcome.Variants[:1]
	outcome.Variants[0].Lint.Passed = false
	outcome.Variants[0].Lint.ErrorCount = 2

	result := clitest.RunCommand(t, designcommands.NewDesignCommand(&designCommandFakeService{outcome: outcome}), "", "--no-pick")

	if result.ExitCode != sharederrors.ExitCodeSuccess {
		t.Fatalf("expected success, got exit %d and stderr %q", result.ExitCode, result.Stderr)
	}
	if !strings.Contains(result.Stdout, "Checks: 15 of 17 passed. 2 checks failed.\n") {
		t.Errorf("expected the failure count in the checks line, got:\n%s", result.Stdout)
	}
}

// PQ-4: every warning of the outcome is a line of its own above the variant table.
func TestDesignCommandPrintsEachWarningAsANote(t *testing.T) {
	outcome := designCommandTestOutcome()
	outcome.Warnings = []string{"Step \"draft\" needs test cases.", "Step \"check\" needs test cases."}

	result := clitest.RunCommand(t, designcommands.NewDesignCommand(&designCommandFakeService{outcome: outcome}), "", "--no-pick")

	if !strings.Contains(result.Stdout, "\nNote: Step \"draft\" needs test cases.\nNote: Step \"check\" needs test cases.\n  a ") {
		t.Errorf("expected one note line for each warning above the table, got:\n%s", result.Stdout)
	}
}

// 012 slice 8 review F07 (D64): the schema rename line stays in the pick question. The table prints it, on its own line
// under the variant, only when no question was asked, so a design with a pick never shows it twice.
func TestDesignCommandPrintsTheSchemaRenameLineOnlyWhenNoQuestionWasAsked(t *testing.T) {
	renameLine := "Schema names corrected: digest is now Digest."
	noQuestionOutcome := designCommandTestOutcome()
	noQuestionOutcome.Variants[1].SchemaNote = renameLine
	pickedOutcome := designCommandPickedOutcome()
	pickedOutcome.Variants[1].SchemaNote = renameLine

	noQuestion := clitest.RunCommand(t, designcommands.NewDesignCommand(&designCommandFakeService{outcome: noQuestionOutcome}), "", "--no-pick")
	picked := clitest.RunCommand(t, designcommands.NewDesignCommand(&designCommandFakeService{outcome: pickedOutcome}), "")

	if strings.Count(noQuestion.Stdout, renameLine) != 1 || !strings.Contains(noQuestion.Stdout, "review fix (1 major)\n    "+renameLine+"\n  c careful") {
		t.Errorf("expected the line once on its own line under variant b, got:\n%s", noQuestion.Stdout)
	}
	if strings.Contains(picked.Stdout, renameLine) || strings.Contains(picked.Stdout, "review fix (1 major)  ") {
		t.Errorf("expected the table not to repeat the line the question showed, got:\n%s", picked.Stdout)
	}
}

// 012 slice 8 review 2, R03: --answers picks without showing the question, so the table must show the line then.
func TestDesignCommandPrintsTheSchemaRenameLineWhenAnAnswerFilePicked(t *testing.T) {
	renameLine := "Schema names corrected: digest is now Digest."
	pickedOutcome := designCommandPickedOutcome()
	pickedOutcome.Variants[1].SchemaNote = renameLine
	answerFilePath := writeIntakeAnswerFile(t, "answers.json", `{"schema_version": 1, "answers": {"variant": "b"}}`)

	result := clitest.RunCommand(t, designcommands.NewDesignCommand(&designCommandFakeService{outcome: pickedOutcome}), "", "--answers", answerFilePath)

	if strings.Count(result.Stdout, renameLine) != 1 {
		t.Errorf("expected the line once, got:\n%s", result.Stdout)
	}
}

// T41 (R24, §4.9, E42, edge case E-55): --no-pick gives no prompter, --answers the answer file one, otherwise the terminal one.
func TestDesignCommandChoosesThePrompterFromFlags(t *testing.T) {
	t.Run("no pick", func(t *testing.T) {
		designService := &designCommandFakeService{outcome: designCommandTestOutcome(), askPickQuestion: true}

		result := clitest.RunCommand(t, designcommands.NewDesignCommand(designService), "", "--no-pick")

		if result.ExitCode != sharederrors.ExitCodeSuccess || len(designService.prompters) != 1 || designService.prompters[0] != nil {
			t.Errorf("expected success with a nil prompter, got exit %d and %v", result.ExitCode, designService.prompters)
		}
	})

	t.Run("answer file", func(t *testing.T) {
		designService := &designCommandFakeService{outcome: designCommandTestOutcome(), askPickQuestion: true}
		answerFilePath := writeIntakeAnswerFile(t, "answers.json", `{"schema_version": 1, "answers": {"variant": "b"}}`)

		result := clitest.RunCommand(t, designcommands.NewDesignCommand(designService), "", "--answers", answerFilePath)

		if result.ExitCode != sharederrors.ExitCodeSuccess {
			t.Fatalf("expected success, got exit %d and stderr %q", result.ExitCode, result.Stderr)
		}
		if _, isAnswerFile := designService.prompters[0].(*prompteradapters.AnswerFilePrompter); !isAnswerFile {
			t.Errorf("expected the answer file prompter, got %T", designService.prompters[0])
		}
		if !strings.HasSuffix(result.Stdout, "picked: b → .forge/spec.yaml\n") {
			t.Errorf("expected the pick line for b, got %q", result.Stdout)
		}
	})

	t.Run("terminal", func(t *testing.T) {
		designService := &designCommandFakeService{outcome: designCommandTestOutcome(), askPickQuestion: true}

		result := clitest.RunCommand(t, designcommands.NewDesignCommand(designService), "b\n")

		if result.ExitCode != sharederrors.ExitCodeSuccess {
			t.Fatalf("expected success, got exit %d and stderr %q", result.ExitCode, result.Stderr)
		}
		if _, isTerminal := designService.prompters[0].(*sharedcommands.TerminalPrompter); !isTerminal {
			t.Errorf("expected the terminal prompter, got %T", designService.prompters[0])
		}
		if !strings.Contains(result.Stdout, "Pick a design variant") || !strings.HasSuffix(result.Stdout, "picked: b → .forge/spec.yaml\n") {
			t.Errorf("expected the question on stdout and the pick line for b, got %q", result.Stdout)
		}
	})

	t.Run("no pick with answers", func(t *testing.T) {
		designService := &designCommandFakeService{outcome: designCommandTestOutcome()}

		result := clitest.RunCommand(t, designcommands.NewDesignCommand(designService), "", "--no-pick", "--answers", "f.json")

		if result.ExitCode != sharederrors.ExitCodeInvalidInput || designService.callCount() != 0 {
			t.Errorf("expected exit 2 with no service call, got exit %d and %d calls", result.ExitCode, designService.callCount())
		}
		if !strings.Contains(result.Stderr, "answers") || result.Stdout != "" {
			t.Errorf("expected an error naming answers and no stdout, got %q and %q", result.Stderr, result.Stdout)
		}
	})
}

// T42 (R24, E43, edge case E-57): with --json the terminal question goes to stderr and stdout is one DesignResultDTO.
func TestDesignCommandWithJsonWritesQuestionsToStderr(t *testing.T) {
	designService := &designCommandFakeService{outcome: designCommandTestOutcome(), askPickQuestion: true}

	result := clitest.RunCommand(t, designcommands.NewDesignCommand(designService), "b\n", "--json")

	if result.ExitCode != sharederrors.ExitCodeSuccess {
		t.Fatalf("expected success, got exit %d and stderr %q", result.ExitCode, result.Stderr)
	}
	if !strings.Contains(result.Stderr, "Pick a design variant") {
		t.Errorf("expected the question on stderr, got %q", result.Stderr)
	}
	designResult := designCommandDecodeResult(t, result.Stdout)
	if designResult.Picked != "b" || designResult.SpecPath != ".forge/spec.yaml" || len(designResult.Variants) != 3 || designResult.Variants[2].CostText != "cost unknown" {
		t.Errorf("unexpected JSON result %+v", designResult)
	}
}

// T43 (R19, R24, edge case E-57): the partial outcome is printed before the error; exit 6 and 10 come through unchanged.
func TestDesignCommandPrintsThePartialOutcomeBeforeTheError(t *testing.T) {
	noPickableOutcome := designCommandTestOutcome()
	noPickableOutcome.Recommended = ""
	sixNodeTable := strings.Replace(designCommandExpectedTable, " → node f → node g", " → node f", 1)
	testCases := []struct {
		name              string
		outcome           designmodels.DesignOutcome
		runError          error
		exitCode          int
		expectRecommended bool
		expectedPrefix    string
		expectedEnding    string
	}{
		// Nothing is pickable, so there is no recommended line and no pick hint: the table is the whole output.
		{name: "no pickable variant", outcome: noPickableOutcome, runError: &designerrors.ErrNoPickableVariant{Letters: []string{"a", "b", "c"}}, exitCode: sharederrors.ExitCodeCheckFailed,
			expectedPrefix: sixNodeTable, expectedEnding: sixNodeTable},
		{name: "input closed", outcome: designCommandTestOutcome(), runError: sharederrors.NewErrPromptInputClosed("design.pick_variant"), exitCode: sharederrors.ExitCodeCancelled, expectRecommended: true,
			expectedPrefix: designCommandExpectedTable, expectedEnding: "recommended: b\npick one with: forge design pick <letter>\n"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			designService := &designCommandFakeService{outcome: testCase.outcome, runError: testCase.runError}

			result := clitest.RunCommand(t, designcommands.NewDesignCommand(designService), "")

			if result.ExitCode != testCase.exitCode {
				t.Errorf("expected exit %d, got %d (stderr %q)", testCase.exitCode, result.ExitCode, result.Stderr)
			}
			if !strings.HasPrefix(result.Stdout, testCase.expectedPrefix) {
				t.Errorf("expected the variant table before the error, got %q", result.Stdout)
			}
			if !strings.HasSuffix(result.Stdout, testCase.expectedEnding) {
				t.Errorf("expected the output to end with %q, got %q", testCase.expectedEnding, result.Stdout)
			}
			if strings.Contains(result.Stdout, "recommended: b\n") != testCase.expectRecommended {
				t.Errorf("expected the recommended line only when a variant is pickable, got %q", result.Stdout)
			}
			if strings.Contains(result.Stdout, "picked:") || !strings.HasPrefix(result.Stderr, "Error: ") {
				t.Errorf("expected no pick line and one error line, got %q and %q", result.Stdout, result.Stderr)
			}
		})
	}

	t.Run("json", func(t *testing.T) {
		designService := &designCommandFakeService{outcome: noPickableOutcome, runError: &designerrors.ErrNoPickableVariant{Letters: []string{"a", "b", "c"}}}

		result := clitest.RunCommand(t, designcommands.NewDesignCommand(designService), "", "--json", "--no-pick")

		if result.ExitCode != sharederrors.ExitCodeCheckFailed {
			t.Errorf("expected exit 6, got %d", result.ExitCode)
		}
		designResult := designCommandDecodeResult(t, result.Stdout)
		if len(designResult.Variants) != 3 || designResult.Recommended != "" || designResult.Picked != "" {
			t.Errorf("unexpected partial JSON result %+v", designResult)
		}
	})
}

// T44 (R20, R24, §4.9): forge design pick prints the pick line, passes guard errors through, and prints JSON with --json.
func TestDesignPickCommandPrintsThePickLineAndReturnsGuardErrors(t *testing.T) {
	t.Run("text", func(t *testing.T) {
		designService := &designCommandFakeService{}

		result := clitest.RunCommand(t, designcommands.NewDesignCommand(designService), "", "pick", "b")

		if result.ExitCode != sharederrors.ExitCodeSuccess || result.Stdout != "picked variant b → .forge/spec.yaml (gate variant_picked approved)\n" {
			t.Errorf("unexpected result exit %d stdout %q stderr %q", result.ExitCode, result.Stdout, result.Stderr)
		}
		if strings.Join(designService.pickedLetters, ",") != "b" || designService.callCount() != 1 {
			t.Errorf("expected one PickVariant(b), got %v", designService.pickedLetters)
		}
	})

	t.Run("guard error", func(t *testing.T) {
		designService := &designCommandFakeService{pickError: &designerrors.ErrVariantNotPickable{Letter: "c", LintErrors: 2}}

		result := clitest.RunCommand(t, designcommands.NewDesignCommand(designService), "", "pick", "c")

		if result.ExitCode != sharederrors.ExitCodeCheckFailed || result.Stdout != "" || !strings.HasPrefix(result.Stderr, "Error: ") {
			t.Errorf("expected exit 6 with only an error line, got exit %d stdout %q stderr %q", result.ExitCode, result.Stdout, result.Stderr)
		}
	})

	t.Run("json", func(t *testing.T) {
		designService := &designCommandFakeService{}

		result := clitest.RunCommand(t, designcommands.NewDesignCommand(designService), "", "pick", "b", "--json")

		decoder := json.NewDecoder(bytes.NewReader([]byte(result.Stdout)))
		decoder.DisallowUnknownFields()
		var pickResult designdtos.PickResultDTO
		if err := decoder.Decode(&pickResult); err != nil {
			t.Fatalf("expected a PickResultDTO on stdout, got %q: %v", result.Stdout, err)
		}
		if pickResult != (designdtos.PickResultDTO{Picked: "b", SpecPath: ".forge/spec.yaml", Gate: "variant_picked"}) {
			t.Errorf("unexpected pick result %+v", pickResult)
		}
	})
}

// T60 (§4.9, edge cases E-01, E-59, E-60): wrong argument counts are ErrInvalidInput (exit 2); a non-numeric
// --variants fails; the service is never called.
func TestDesignAndDiffCommandsRejectBadArgumentsBeforeTheService(t *testing.T) {
	testCases := []struct {
		name      string
		diff      bool
		arguments []string
		exitCode  int
	}{
		{name: "design with an argument", arguments: []string{"extra"}, exitCode: sharederrors.ExitCodeInvalidInput},
		{name: "design pick without a letter", arguments: []string{"pick"}, exitCode: sharederrors.ExitCodeInvalidInput},
		{name: "design pick with two letters", arguments: []string{"pick", "a", "b"}, exitCode: sharederrors.ExitCodeInvalidInput},
		{name: "diff with one letter", diff: true, arguments: []string{"a"}, exitCode: sharederrors.ExitCodeInvalidInput},
		{name: "diff with three letters", diff: true, arguments: []string{"a", "b", "c"}, exitCode: sharederrors.ExitCodeInvalidInput},
		{name: "diff without letters", diff: true, arguments: []string{}, exitCode: sharederrors.ExitCodeInvalidInput},
		{name: "variants is not a number", arguments: []string{"--variants", "abc", "--no-pick"}, exitCode: -1},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			designService := &designCommandFakeService{outcome: designCommandTestOutcome()}
			command := designcommands.NewDesignCommand(designService)
			if testCase.diff {
				command = designcommands.NewDiffCommand(designService)
			}

			result := clitest.RunCommand(t, command, "", testCase.arguments...)

			if testCase.exitCode >= 0 && result.ExitCode != testCase.exitCode {
				t.Errorf("expected exit %d, got %d (stderr %q)", testCase.exitCode, result.ExitCode, result.Stderr)
			}
			if result.ExitCode == sharederrors.ExitCodeSuccess || result.Stdout != "" {
				t.Errorf("expected a failure with no stdout, got exit %d and %q", result.ExitCode, result.Stdout)
			}
			if designService.callCount() != 0 {
				t.Errorf("expected no service call, got %d", designService.callCount())
			}
		})
	}
}

// T68 (§4.9, edge case E-56): answer file errors keep their S19 exit codes.
func TestDesignCommandReturnsAnswerFileErrorsUnchanged(t *testing.T) {
	testCases := []struct {
		name            string
		content         string
		missing         bool
		exitCode        int
		serviceExpected bool
	}{
		{name: "missing file", missing: true, exitCode: sharederrors.ExitCodeNotFound},
		{name: "not JSON", content: "variant: [b", exitCode: sharederrors.ExitCodeInvalidInput},
		{name: "no variant answer", content: `{"schema_version": 1, "answers": {"goal": "x"}}`, exitCode: sharederrors.ExitCodeInvalidInput, serviceExpected: true},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			designService := &designCommandFakeService{outcome: designCommandTestOutcome(), askPickQuestion: true}
			answerFilePath := writeIntakeAnswerFile(t, "answers.json", testCase.content)
			if testCase.missing {
				answerFilePath += ".missing"
			}

			result := clitest.RunCommand(t, designcommands.NewDesignCommand(designService), "", "--answers", answerFilePath)

			if result.ExitCode != testCase.exitCode {
				t.Errorf("expected exit %d, got %d (stderr %q)", testCase.exitCode, result.ExitCode, result.Stderr)
			}
			if (designService.callCount() == 1) != testCase.serviceExpected {
				t.Errorf("expected service called = %v, got %d calls", testCase.serviceExpected, designService.callCount())
			}
		})
	}
}
