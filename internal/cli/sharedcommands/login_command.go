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
	"harness_cli/internal/requests"
	"harness_cli/internal/services/shared"
)

// loginPrompt asks for the key. The key is read from standard input, never from a flag, so it does not end up
// in the shell history.
const loginPrompt = "OpenRouter API key (from https://openrouter.ai/settings/keys): "

// loginTakesNoArgumentsReason explains where the key goes instead.
const loginTakesNoArgumentsReason = "forge login takes no arguments: run it and paste the key when asked, or pipe it in"

// maxLoginLineBytes bounds the line read, so piping a large file in cannot use much memory.
const maxLoginLineBytes = 4096

// NewLoginCommand builds `forge login`: it asks for your OpenRouter API key, checks it with OpenRouter and saves it.
func NewLoginCommand(loginService shared.LoginService) *cobra.Command {
	return &cobra.Command{
		Use:   "login",
		Short: "Save your OpenRouter API key for this project, after checking it with OpenRouter",
		Long: "Asks for your OpenRouter API key, checks it with OpenRouter, and saves it in the project's forge folder\n" +
			"(readable by you only, ignored by git). Forge and the workflows it builds call models with this key.\n" +
			"You can also pipe the key in: forge login < key.txt",
		Args: refuseLoginArguments,
		RunE: func(command *cobra.Command, arguments []string) error {
			// 1. Read the key into a request.
			if _, err := fmt.Fprint(command.OutOrStdout(), loginPrompt); err != nil {
				return sharederrors.NewErrWritingPrompt(err)
			}
			apiKey, err := readAPIKeyLine(command.InOrStdin())
			if err != nil {
				return err
			}
			request := requests.LoginRequest{APIKey: apiKey}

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
			fmt.Fprintf(command.OutOrStdout(), "\nLogged in to %s with key %s.\n", loginDTO.Provider, loginDTO.MaskedKey)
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

// readAPIKeyLine reads one line and trims the spaces and line ending around it. Input that ends without a line
// ending still counts as a line; empty input gives "" and Validate reports it.
func readAPIKeyLine(input io.Reader) (string, error) {
	lineReader := bufio.NewReader(io.LimitReader(input, maxLoginLineBytes))
	line, err := lineReader.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", sharederrors.NewErrReadingPromptInput(err)
	}
	return strings.TrimSpace(line), nil
}
