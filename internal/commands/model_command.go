package commands

import "strings"

// modelCommand shows the model, or switches the session to another one.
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
			session.Model = modelID
			host.PrintNotice("Model set to " + modelID)
			return Result{}
		},
	}
}
