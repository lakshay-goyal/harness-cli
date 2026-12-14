package sharedcommands

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/mappers/sharedmappers"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/requests"
	"harness_cli/internal/types"
)

// LoginPrompt asks for the key. The key is read from standard input, never from a flag, so it does not end up
// in the shell history.
const LoginPrompt = "OpenRouter API key (from https://openrouter.ai/settings/keys): "

// ModelPromptFormat asks for the model the forge agent uses; Enter keeps the default shown in brackets.
const ModelPromptFormat = "Model for the forge agent (any OpenRouter model id) [%s]: "

// FrameworkPromptFormat asks for the framework Forge builds workflows with; Enter keeps typescript. The answer is
// saved in .forge/config.json together with the model, so intake reads it before asking and skips the question.
const FrameworkPromptFormat = "Framework Forge builds your workflows with (%s) [%s]: "

// loginTakesNoArgumentsReason explains where the key goes instead.
const loginTakesNoArgumentsReason = "forge login takes no arguments: run it and paste the key when asked, or pipe it in"

// loginLineCount is how many lines `forge login` reads: the key, the model and the framework.
const loginLineCount = 3

// maxLoginLineBytes bounds the line read, so piping a large file in cannot use much memory.
const maxLoginLineBytes = 4096

// NewLoginCommand builds `forge login`: it asks for your OpenRouter API key, checks it with OpenRouter and saves it.
func NewLoginCommand(loginService types.LoginService) *cobra.Command {
	return &cobra.Command{
		Use:   "login",
		Short: "Save your OpenRouter API key for this project, after checking it with OpenRouter",
		Long: "Asks for your OpenRouter API key, the model the forge agent should use and the framework Forge builds your\n" +
			"workflows with (typescript, python, n8n, crewai, langgraph or agent-sdk), checks the key with OpenRouter, and\n" +
			"saves the key in credentials.json and the model and framework in .forge/config.json. Forge and the workflows\n" +
			"it builds call models with this key, and intake reads the framework from the config so it does not ask which\n" +
			"framework or service to build with again (change it in .forge/config.json or with start_project). Press Enter\n" +
			"at the model or framework question to keep the default.\n" +
			"You can also pipe them in, one per line (key, model, framework): forge login < login.txt",
		Args: refuseLoginArguments,
		RunE: func(command *cobra.Command, arguments []string) error {
			// 1. Read the key, the model and the framework into a request.
			lineReader := bufio.NewReader(io.LimitReader(command.InOrStdin(), loginLineCount*maxLoginLineBytes))
			apiKey, err := askLoginLine(command.OutOrStdout(), lineReader, LoginPrompt)
			if err != nil {
				return err
			}
			model, err := askLoginLine(command.OutOrStdout(), lineReader, fmt.Sprintf(ModelPromptFormat, sharedmodels.DefaultAgentModel))
			if err != nil {
				return err
			}
			frameworkPrompt := fmt.Sprintf(FrameworkPromptFormat, strings.Join(intakemodels.FrameworkOptions(), ", "), intakemodels.FrameworkTypeScript)
			framework, err := askLoginLine(command.OutOrStdout(), lineReader, frameworkPrompt)
			if err != nil {
				return err
			}
			request := requests.LoginRequest{APIKey: apiKey, Model: model, Framework: strings.ToLower(framework)}

			// 2. Check the shape of the input.
			if err := request.Validate(); err != nil {
				return err
			}

			// 3. Call the service.
			credentials, err := loginService.Login(command.Context(), request)
			if err != nil {
				return err
			}

			// 4. Map to a DTO and print.
			loginDTO := sharedmappers.ToLoginDTO(credentials)
			fmt.Fprintf(command.OutOrStdout(), "\nLogged in to %s with key %s. The forge agent uses %s. New workflows are built with %s.\n",
				loginDTO.Provider, loginDTO.MaskedKey, loginDTO.Model, loginDTO.Framework)
			return nil
		},
	}
}

// refuseLoginArguments rejects any argument without repeating it: a user who typed their key as an argument must
// not see it printed again (and logged by whatever records the terminal).
func refuseLoginArguments(command *cobra.Command, arguments []string) error {
	if len(arguments) == 0 {
		return nil
	}
	return sharederrors.NewErrInvalidInput("arguments", loginTakesNoArgumentsReason)
}

// askLoginLine prints the prompt and reads one line, trimmed. Input that ends without a line ending still counts
// as a line; no input gives "" (a blank key is refused by Validate, a blank model means the default).
func askLoginLine(output io.Writer, lineReader *bufio.Reader, prompt string) (string, error) {
	if _, err := fmt.Fprint(output, prompt); err != nil {
		return "", sharederrors.NewErrWritingPrompt(err)
	}
	line, err := lineReader.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", sharederrors.NewErrReadingPromptInput(err)
	}
	if len(line) > maxLoginLineBytes {
		return "", sharederrors.NewErrInvalidInput("input", "a line is longer than 4096 characters")
	}
	return strings.TrimSpace(line), nil
}
