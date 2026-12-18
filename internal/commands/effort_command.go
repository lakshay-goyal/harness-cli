package commands

import "strings"

// allowedEfforts are the reasoning levels /effort accepts.
var allowedEfforts = []string{"low", "medium", "high", "off"}

// effortCommand shows or sets how hard the model thinks.
func newEffortCommand() Command {
	return Command{
		Name:      "/effort",
		HelpLines: []string{"  /effort [level]    show or change how hard the model thinks: low, medium, high or off"},
		Run: func(host Host, arguments string) Result {
			session := host.SessionState()
			level, _, _ := strings.Cut(arguments, " ")
			if level == "" {
				host.PrintNotice("Effort: " + EffortLabel(session.ReasoningEffort))
				return Result{}
			}
			for _, allowed := range allowedEfforts {
				if level != allowed {
					continue
				}
				session.ReasoningEffort = level
				session.ReasoningEffortSetByUser = true
				if level == "off" {
					session.ReasoningEffort = ""
				}
				host.PrintNotice("Effort set to " + level)
				return Result{}
			}
			host.PrintError("Effort must be one of: " + strings.Join(allowedEfforts, ", "))
			return Result{}
		},
	}
}

// EffortLabel shows "off" for an empty effort.
func EffortLabel(effort string) string {
	if effort == "" {
		return "off"
	}
	return effort
}
