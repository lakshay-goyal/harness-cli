package executioncommands

import (
	"github.com/spf13/cobra"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/execution"
	"harness_cli/internal/services/shared"
)

// The flags of `forge exec` and the field named when its flags or arguments are wrong.
const (
	execJSONFlag         = "json"
	execAnswersFlag      = "answers"
	execPersonaFlag      = "persona"
	execOutputSchemaFlag = "output-schema"
	execStopAfterFlag    = "stop-after"
	execAblationFlag     = "ablation"
	execFlagErrorField   = "flags"
	execGoalField        = "goal"
)

// NewExecCommand builds `forge exec --json [flags] "<goal>"`.
func NewExecCommand(execService execution.ExecService) *cobra.Command {
	var printAsJSON bool
	var answersPath, personaPath, outputSchemaPath, stopAfter, ablation string

	execCommand := &cobra.Command{
		Use:   `exec --json [--answers <file> | --persona <file>] [--output-schema <file>] [--stop-after <phase>] [--ablation <name>] "<goal>"`,
		Short: "Run the whole pipeline without a person, printing JSON lines (for CI and ForgeBench)",
		Args:  requireOneExecGoal,
		RunE: func(command *cobra.Command, arguments []string) error {
			// 1. Read the goal and the flags into a request.
			request := requests.ExecRequest{
				Goal:             arguments[0],
				JSON:             printAsJSON,
				AnswersPath:      answersPath,
				PersonaPath:      personaPath,
				OutputSchemaPath: outputSchemaPath,
				StopAfter:        stopAfter,
				Ablation:         ablation,
			}

			// 2. Check the shape of the input. A bad input prints nothing on stdout (D11).
			if err := request.Validate(); err != nil {
				return err
			}

			// 3. Call the service: it writes every JSON line itself, the result last.
			_, err := execService.Exec(command.Context(), request, command.OutOrStdout())
			return err
		},
	}

	execCommand.Flags().BoolVar(&printAsJSON, execJSONFlag, false, "print JSON lines on stdout (required: it is the only output mode)")
	execCommand.Flags().StringVar(&answersPath, execAnswersFlag, "", "answer every question from a JSON answer file")
	execCommand.Flags().StringVar(&personaPath, execPersonaFlag, "", "answer every question as the persona in this YAML file")
	execCommand.Flags().StringVar(&outputSchemaPath, execOutputSchemaFlag, "", "check the result line against this JSON Schema file")
	execCommand.Flags().StringVar(&stopAfter, execStopAfterFlag, "", "stop after this phase (intake, research, design, build, verify, simulate)")
	execCommand.Flags().StringVar(&ablation, execAblationFlag, "", "switch off one part of Forge for this run: "+shared.AblationNameList())
	execCommand.SetFlagErrorFunc(execFlagError)
	return execCommand
}

// requireOneExecGoal needs exactly one goal, with exit 2 otherwise.
func requireOneExecGoal(command *cobra.Command, arguments []string) error {
	if len(arguments) == 1 {
		return nil
	}
	return sharederrors.NewErrInvalidInput(execGoalField, "forge "+command.Name()+" takes exactly one goal")
}

// execFlagError turns a flag Cobra cannot parse into ErrInvalidInput (exit 2).
func execFlagError(command *cobra.Command, err error) error {
	return sharederrors.NewErrInvalidInput(execFlagErrorField, err.Error())
}
