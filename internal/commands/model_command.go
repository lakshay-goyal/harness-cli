package commands

import (
	"strings"

	"harness_cli/internal/requests"
)

// modelCommand shows the model, or switches the session to another one. An id OpenRouter cannot use for chat
// (such as a ":batch" variant) is refused and the session keeps its model.
func newModelCommand() Command {
	return Command{
		Name:      "/model",
		HelpLines: []string{"  /model [id]        show or change the model (for example anthropic/claude-sonnet-5.5)"},
		Run: func(host Host, arguments string) Result {
			session := host.SessionState()
			modelID, _, _ := strings.Cut(arguments, " ")
			if modelID == "" {
				host.PrintNotice("Model: " + session.Model)
				return Result{}
			}
			if err := (requests.ChangeModelRequest{Model: modelID}).Validate(); err != nil {
				host.PrintError(err.Error())
				return Result{}
			}
			session.Model = modelID
			host.PrintNotice("Model set to " + modelID)
			return Result{}
		},
	}
}
