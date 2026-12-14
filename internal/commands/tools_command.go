package commands

import "strings"

// toolsCommand lists the tools the agent can call.
func newToolsCommand() Command {
	return Command{
		Name:      "/tools",
		HelpLines: []string{"  /tools             list the tools the agent can call"},
		Run: func(host Host, _ string) Result {
			host.PrintNotice("Tools: " + strings.Join(host.ToolNames(), ", "))
			return Result{}
		},
	}
}
