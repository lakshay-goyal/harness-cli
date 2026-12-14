package commands

import (
	"strings"

	"harness_cli/internal/requests"
)

// compactLosslessArgument makes /compact run only the steps that lose nothing.
const compactLosslessArgument = "lossless"

// compactCommand shrinks the conversation on demand: lossless steps first, then a summary.
func newCompactCommand() Command {
	return Command{
		Name: "/compact",
		HelpLines: []string{
			"  /compact [focus]   shrink the conversation: lossless steps, then a summary (focus: what to keep in detail)",
			"  /compact lossless  only the lossless steps: no model call, nothing lost",
		},
		Run: func(host Host, arguments string) Result {
			request := requests.CompactConversationRequest{Focus: arguments}
			if strings.EqualFold(arguments, compactLosslessArgument) {
				request = requests.CompactConversationRequest{LosslessOnly: true}
			}
			if err := request.Validate(); err != nil {
				host.PrintError(err.Error())
				return Result{}
			}
			if !request.LosslessOnly && !host.IsLoggedIn() {
				host.PrintError("Not logged in. Type /login, or use /compact lossless (no model call).")
				return Result{}
			}
			return Result{Action: ActionCompaction, Compaction: request}
		},
	}
}
