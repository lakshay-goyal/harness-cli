package commands

// clearCommand starts a new conversation, first reflecting on the old one when a reflection is due.
func newClearCommand() Command {
	return Command{
		Name:      "/clear",
		HelpLines: []string{"  /clear             start a new conversation (offers to save what it learned first)"},
		Run: func(host Host, _ string) Result {
			if host.ReflectionIsDue() {
				return Result{Action: ActionReflection, ReflectionNext: ReflectionClear}
			}
			host.ClearConversation()
			return Result{}
		},
	}
}
