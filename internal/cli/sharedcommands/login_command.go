package sharedcommands

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/dtos/shareddtos"
	"harness_cli/internal/mappers/sharedmappers"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// LoginPrompt asks for the key. The key is read from standard input, never from a flag, so it does not end up
// in the shell history.
const LoginPrompt = "OpenRouter API key (from https://openrouter.ai/settings/keys): "

// ModelPromptFormat asks for the model the forge agent uses; Enter keeps the default shown in brackets.
const ModelPromptFormat = "Model for the forge agent (any OpenRouter model id) [%s]: "

// FrameworkPromptFormat asks for the framework Forge builds workflows with; Enter keeps typescript. Only the first
// login asks it: the answer is saved in .forge/config.json and is fixed for the project from then on.
const FrameworkPromptFormat = "Framework Forge builds your workflows with (%s) [%s]: "

// loginTakesNoArgumentsReason explains where the key goes instead.
const loginTakesNoArgumentsReason = "forge login takes no arguments: run it and paste the key when asked, or pipe it in"

// loginLineCount is how many lines `forge login` reads: the key, the model and, on the first login, the framework.
// The repair answer, when offered, is read after them with the same line reader.
const loginLineCount = 3

// loginLineLimit is the room for the login lines plus the optional repair answer.
const loginLineLimit = (loginLineCount + 1) * maxLoginLineBytes

// maxLoginLineBytes bounds the line read, so piping a large file in cannot use much memory.
const maxLoginLineBytes = 4096

// loginKeyPurposeLine explains what the saved OpenRouter key is for.
const loginKeyPurposeLine = "Forge uses this key for its own work and for the AI steps of your workflow."

// NewLoginCommand builds `forge login`: it asks for your OpenRouter API key, checks it with OpenRouter and saves it.
func NewLoginCommand(loginService types.LoginService, setupCheckService types.SetupCheckService) *cobra.Command {
	return &cobra.Command{
		Use:   "login",
		Short: "Save your OpenRouter API key for this project, after checking it with OpenRouter",
		Long: "Asks for your OpenRouter API key, the model the forge agent should use and the framework Forge builds your\n" +
			"workflows with (typescript, python, n8n, crewai, langgraph or agent-sdk), checks the key with OpenRouter, and\n" +
			"saves the key in credentials.json and the model and framework in .forge/config.json. Forge and the workflows\n" +
			"it builds call models with this key. Press Enter at the model or framework question to keep the default.\n" +
			"The framework is fixed for this project after the first login: a later login changes only the key and the\n" +
			"model. To change the framework, edit \"framework\" in .forge/config.json yourself.\n" +
			"You can also pipe them in, one per line (key, model, framework): forge login < login.txt",
		Args: refuseLoginArguments,
		RunE: func(command *cobra.Command, arguments []string) error {
			return runLogin(command, loginService, setupCheckService)
		},
	}
}

// loginInput is what the prompts read, with the framework facts that decide the summary line.
type loginInput struct {
	request          requests.LoginRequest
	frameworkFixed   bool
	settledAtSigning bool
}

// runLogin reads the login lines, checks and saves the key, then prints the result, a notice about the
// model when there is one, and the setup list.
func runLogin(command *cobra.Command, loginService types.LoginService, setupCheckService types.SetupCheckService) error {
	limitedInput := bufio.NewReader(io.LimitReader(command.InOrStdin(), loginLineLimit))
	lineReader := NewLineReader(func() (string, error) { return limitedInput.ReadString('\n') })
	input, err := readLoginInput(command, lineReader, loginService)
	if err != nil {
		return err
	}
	if err := input.request.Validate(); err != nil {
		return err
	}
	credentials, err := loginService.Login(command.Context(), input.request)
	if err != nil {
		return err
	}
	printLoginResult(command.OutOrStdout(), sharedmappers.ToLoginDTO(credentials), input)
	if notice := loginService.ModelNotice(credentials.Model); notice != "" {
		fmt.Fprintln(command.OutOrStdout(), notice)
	}
	return showSetupAfterLogin(command, lineReader, setupCheckService)
}

// readLoginInput reads the key, the model and, when the project has none yet, the framework into a request.
func readLoginInput(command *cobra.Command, lineReader *LineReader, loginService types.LoginService) (loginInput, error) {
	apiKey, err := askLoginLine(command, lineReader, LoginPrompt)
	if err != nil {
		return loginInput{}, err
	}
	model, err := askLoginLine(command, lineReader, fmt.Sprintf(ModelPromptFormat, sharedmodels.DefaultAgentModel))
	if err != nil {
		return loginInput{}, err
	}
	input := loginInput{request: requests.LoginRequest{APIKey: apiKey, Model: model}}
	_, input.frameworkFixed = loginService.FixedFramework()
	input.settledAtSigning = loginService.FrameworkSettledAtSigning()
	input.request.Framework, err = askLoginFrameworkIfOpen(command, lineReader, input.frameworkFixed || input.settledAtSigning)
	if err != nil {
		return loginInput{}, err
	}
	return input, nil
}

// printLoginResult prints the saved key summary, the fixed-framework note and the key purpose line.
func printLoginResult(output io.Writer, loginDTO shareddtos.LoginDTO, input loginInput) {
	if input.settledAtSigning {
		fmt.Fprintf(output, "\nLogged in to %s with key %s. The forge agent uses %s. %s\n",
			loginDTO.Provider, loginDTO.MaskedKey, loginDTO.Model, shared.FrameworkSettledAtSigningLine)
	} else {
		fmt.Fprintf(output, "\nLogged in to %s with key %s. The forge agent uses %s. New workflows are built with %s.\n",
			loginDTO.Provider, loginDTO.MaskedKey, loginDTO.Model, loginDTO.Framework)
		if input.frameworkFixed {
			fmt.Fprintln(output, sharederrors.FrameworkFixedMessage(loginDTO.Framework, intakemodels.FrameworkOptions()))
		}
	}
	fmt.Fprintln(output, loginKeyPurposeLine)
}

// showSetupAfterLogin shows the setup list at the end of login, offers the helper repair in a terminal and keeps the
// login saved whatever the check says.
func showSetupAfterLogin(command *cobra.Command, lineReader *LineReader, setupCheckService types.SetupCheckService) error {
	if setupCheckService == nil {
		return nil
	}
	output := command.OutOrStdout()
	items := setupCheckService.Check(command.Context())
	fmt.Fprintln(output, FormatSetupCheck(items))
	if !SetupCheckNeedsHelperRepair(items) || !setupCheckService.CanRepairHelper() {
		return nil
	}
	fmt.Fprint(output, SetupCheckRepairPrompt)
	answer, err := lineReader.ReadLine(command.Context())
	if err != nil && !errors.Is(err, io.EOF) {
		return WrapInputError(err)
	}
	if !isLoginRepairYes(answer) {
		return nil
	}
	repairErr := setupCheckService.RepairHelper(command.Context())
	items = setupCheckService.Check(command.Context())
	if repairErr != nil {
		fmt.Fprintln(output, "Installing it failed: "+repairErr.Error())
	}
	if shared.SetupCheckIsReady(items) {
		fmt.Fprintln(output, SetupCheckReadyLine(items))
		return nil
	}
	fmt.Fprintln(output, FormatSetupCheck(items))
	return nil
}

// isLoginRepairYes says whether the typed repair answer is yes.
func isLoginRepairYes(answer string) bool {
	trimmed := strings.ToLower(strings.TrimSpace(answer))
	return trimmed == sharedmodels.ConfirmAnswerYes || trimmed == "y"
}

// askLoginFrameworkIfOpen asks the framework question only when the project has no framework and no contract that
// settles it at signing (D89); otherwise it asks nothing and returns "".
func askLoginFrameworkIfOpen(command *cobra.Command, lineReader *LineReader, isSettled bool) (string, error) {
	if isSettled {
		return "", nil
	}
	return askLoginFramework(command, lineReader)
}

// refuseLoginArguments rejects any argument without repeating it: a user who typed their key as an argument must
// not see it printed again (and logged by whatever records the terminal).
func refuseLoginArguments(command *cobra.Command, arguments []string) error {
	if len(arguments) == 0 {
		return nil
	}
	return sharederrors.NewErrInvalidInput("arguments", loginTakesNoArgumentsReason)
}

// askLoginFramework says that the choice is fixed afterwards, then asks for the framework.
func askLoginFramework(command *cobra.Command, lineReader *LineReader) (string, error) {
	prompt := shared.FrameworkBecomesFixedLine + "\n" +
		fmt.Sprintf(FrameworkPromptFormat, strings.Join(intakemodels.FrameworkOptions(), ", "), intakemodels.FrameworkTypeScript)
	framework, err := askLoginLine(command, lineReader, prompt)
	return strings.ToLower(framework), err
}

// askLoginLine prints the prompt and reads one line, trimmed. Ctrl-C ends the wait. Input that ends without a line
// ending still counts as a line; no input gives "" (a blank key is refused by Validate, a blank model means the default).
func askLoginLine(command *cobra.Command, lineReader *LineReader, prompt string) (string, error) {
	if _, err := fmt.Fprint(command.OutOrStdout(), prompt); err != nil {
		return "", sharederrors.NewErrWritingPrompt(err)
	}
	line, err := lineReader.ReadLine(command.Context())
	if err != nil && !errors.Is(err, io.EOF) {
		return "", WrapInputError(err)
	}
	if len(line) > maxLoginLineBytes {
		return "", sharederrors.NewErrInvalidInput("input", "a line is longer than 4096 characters")
	}
	return strings.TrimSpace(line), nil
}
