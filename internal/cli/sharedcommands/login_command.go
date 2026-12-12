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
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/shared"
)

// loginPrompt asks for the key. The key is read from standard input, never from a flag, so it does not end up
// in the shell history.
const loginPrompt = "OpenRouter API key (from https://openrouter.ai/settings/keys): "

// modelPromptFormat asks for the model the forge agent uses; Enter keeps the default shown in brackets.
const modelPromptFormat = "Model for the forge agent (any OpenRouter model id) [%s]: "

// loginTakesNoArgumentsReason explains where the key goes instead.
const loginTakesNoArgumentsReason = "forge login takes no arguments: run it and paste the key when asked, or pipe it in"

// maxLoginLineBytes bounds the line read, so piping a large file in cannot use much memory.
const maxLoginLineBytes = 4096

// NewLoginCommand builds `forge login`: it asks for your OpenRouter API key, checks it with OpenRouter and saves it.
func NewLoginCommand(loginService shared.LoginService) *cobra.Command {
	return &cobra.Command{
		Use:   "login",
		Short: "Save your OpenRouter API key for this project, after checking it with OpenRouter",
		Long: "Asks for your OpenRouter API key and the model the forge agent should use, checks the key with\n" +
			"OpenRouter, and saves both in the project's forge folder (readable by you only, ignored by git). Forge and\n" +
			"the workflows it builds call models with this key. Press Enter at the model question to keep the default.\n" +
			"You can also pipe them in, the key on the first line and the model on the second: forge login < login.txt",
		Args: refuseLoginArguments,
		RunE: func(command *cobra.Command, arguments []string) error {
			// 1. Read the key, then the model, into a request.
			lineReader := bufio.NewReader(io.LimitReader(command.InOrStdin(), 2*maxLoginLineBytes))
			apiKey, err := askLoginLine(command.OutOrStdout(), lineReader, loginPrompt)
			if err != nil {
				return err
			}
			model, err := askLoginLine(command.OutOrStdout(), lineReader, fmt.Sprintf(modelPromptFormat, sharedmodels.DefaultAgentModel))
			if err != nil {
				return err
			}
			request := requests.LoginRequest{APIKey: apiKey, Model: model}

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
			fmt.Fprintf(command.OutOrStdout(), "\nLogged in to %s with key %s. The forge agent uses %s.\n", loginDTO.Provider, loginDTO.MaskedKey, loginDTO.Model)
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
