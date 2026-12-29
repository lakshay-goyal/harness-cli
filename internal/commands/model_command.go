package commands

import (
	"strings"

	"harness_cli/internal/requests"
)

// modelChangeScope says what /model does not change.
const modelChangeScope = "This changes only the chat. /models sets the models of design, build and review."

// modelNoticeHost is the optional screen capability that knows OpenRouter's model list. The session screen implements it.
type modelNoticeHost interface {
	ModelNotice(model string) string
}

// printModelNotice prints what may be wrong with the model, such as a misspelled id. It never refuses the model.
func printModelNotice(host Host, model string) {
	noticeHost, hasModelList := host.(modelNoticeHost)
	if !hasModelList {
		return
	}
	if notice := noticeHost.ModelNotice(model); notice != "" {
		host.PrintNotice(notice)
	}
}

// newModelCommand shows the model, or switches the chat to another one. An id OpenRouter cannot use for chat
// (such as a ":batch" variant) is refused and the session keeps its model.
func newModelCommand() Command {
	return Command{
		Name:      "/model",
		HelpLines: []string{"  /model [id]        show or change the model of the chat (for example anthropic/claude-sonnet-5.5)"},
		Run: func(host Host, arguments string) Result {
			session := host.SessionState()
			modelID, _, _ := strings.Cut(arguments, " ")
			if modelID == "" {
				host.PrintNotice("Model: " + session.Model)
				printModelNotice(host, session.Model)
				return Result{}
			}
			if err := (requests.ChangeModelRequest{Model: modelID}).Validate(); err != nil {
				host.PrintError(err.Error())
				return Result{}
			}
			session.Model = modelID
			host.PrintNotice("Model set to " + modelID + ". " + modelChangeScope)
			printModelNotice(host, modelID)
			return Result{}
		},
	}
}
