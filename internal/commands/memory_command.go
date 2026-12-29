package commands

import (
	"fmt"
	"strings"

	"harness_cli/internal/requests"
	"harness_cli/internal/services/agent"
	"harness_cli/internal/types"
)

// The /memory sub-commands and their usage lines.
const (
	memorySubcommandRemember = "remember"
	memorySubcommandForget   = "forget"
	memorySubcommandReflect  = "reflect"
	memorySubcommandShow     = "show"
	RememberUsage            = "Usage: /memory remember <global|project> <fact|procedure> <name>: <description>"
	ForgetUsage              = "Usage: /memory forget <global|project> <fact|procedure> <name>"
	MemoryOffNotice          = "Memory is off in this session."
	// memoryAddressFieldCount is how many words come before the name: the sub-command, the scope and the kind.
	memoryAddressFieldCount = 3
)

// memoryCommand shows and changes what Forge remembers, and can run reflection now.
func newMemoryCommand() Command {
	return Command{
		Name: "/memory",
		HelpLines: []string{
			"  /memory            show what Forge remembers (global and this project)",
			"  /memory remember <global|project> <fact|procedure> <name>: <description>",
			"  /memory forget <global|project> <fact|procedure> <name>",
			"  /memory reflect    propose memory changes from this conversation now",
		},
		Run: runMemoryCommand,
	}
}

// runMemoryCommand runs /memory and its sub-commands. arguments is everything after "/memory".
func runMemoryCommand(host Host, arguments string) Result {
	memoryService := host.MemoryService()
	if memoryService == nil {
		host.PrintNotice(MemoryOffNotice)
		return Result{}
	}
	subcommand, _, _ := strings.Cut(arguments, " ")
	switch subcommand {
	case "", memorySubcommandShow:
		host.PrintNotice(renderMemoryOverview(memoryService.MemoryOverview()))
	case memorySubcommandRemember:
		rememberFromCommand(host, memoryService, arguments)
	case memorySubcommandForget:
		forgetFromCommand(host, memoryService, arguments)
	case memorySubcommandReflect:
		return reflectNow(host)
	default:
		host.PrintError("Unknown /memory command " + subcommand + ". Type /help for the list.")
	}
	return Result{}
}

// rememberFromCommand saves "/memory remember <scope> <kind> <name>: <description>" and tells the running
// conversation about it.
func rememberFromCommand(host Host, memoryService types.MemoryService, arguments string) {
	scope, kind, rest, found := splitMemoryAddress(arguments)
	name, description, hasDescription := strings.Cut(rest, ":")
	if !found || !hasDescription {
		host.PrintError(RememberUsage)
		return
	}
	request := requests.RememberMemoryRequest{Scope: scope, Kind: kind, Name: strings.TrimSpace(name), Description: strings.TrimSpace(description)}
	replaced, err := memoryService.Remember(request)
	if err != nil {
		host.PrintError(err.Error())
		return
	}
	verb := "Saved"
	if replaced {
		verb = "Updated"
	}
	agent.AddMemoryChangeNote(host.SessionState(), fmt.Sprintf("The person saved the %s %s %q: %s. Follow it from now on.",
		scope, kind, request.Name, request.Description))
	host.PrintNotice(verb + " " + scope + " " + kind + " " + request.Name + ". This conversation and new sessions use it.")
}

// forgetFromCommand deletes "/memory forget <scope> <kind> <name>" and tells the running conversation about it.
func forgetFromCommand(host Host, memoryService types.MemoryService, arguments string) {
	scope, kind, name, found := splitMemoryAddress(arguments)
	if !found || strings.TrimSpace(name) == "" {
		host.PrintError(ForgetUsage)
		return
	}
	if err := memoryService.Forget(requests.ForgetMemoryRequest{Scope: scope, Kind: kind, Name: strings.TrimSpace(name)}); err != nil {
		host.PrintError(err.Error())
		return
	}
	agent.AddMemoryChangeNote(host.SessionState(), fmt.Sprintf("The person deleted the %s %s %q. Do not follow it any more.",
		scope, kind, strings.TrimSpace(name)))
	host.PrintNotice("Forgot " + scope + " " + kind + " " + strings.TrimSpace(name) + ".")
}

// reflectNow runs the reflection on demand, whether or not reflection on exit is on.
func reflectNow(host Host) Result {
	if !host.IsLoggedIn() {
		host.PrintError("Not logged in. Type /login to save your OpenRouter API key.")
		return Result{}
	}
	session := host.SessionState()
	if session.TurnCount <= session.ReflectedTurnCount {
		host.PrintNotice("Nothing new to save to memory.")
		return Result{}
	}
	return Result{Action: ActionReflection, ReflectionNext: ReflectionNothing}
}

// splitMemoryAddress reads "<sub-command> <scope> <kind> <rest…>" and returns scope, kind and the rest as typed.
func splitMemoryAddress(arguments string) (string, string, string, bool) {
	fields := strings.SplitN(strings.TrimSpace(arguments), " ", memoryAddressFieldCount+1)
	if len(fields) <= memoryAddressFieldCount {
		return "", "", "", false
	}
	return fields[1], fields[2], fields[3], true
}

// renderMemoryOverview draws every memory file with its entries, the folders and the newest episodes.
func renderMemoryOverview(overview types.MemoryOverview) string {
	var text strings.Builder
	text.WriteString("Memory")
	if overview.GlobalFolder != "" {
		text.WriteString("\n  global:  " + overview.GlobalFolder)
	}
	text.WriteString("\n  project: " + overview.ProjectFolder + "\n")
	text.WriteString(agent.RenderMemoryNotes(overview))
	fmt.Fprintf(&text, "\n## Recent sessions (%d saved in episodes.jsonl)\n", overview.EpisodeCount)
	if len(overview.RecentEpisodes) == 0 {
		text.WriteString("- (no earlier sessions)\n")
	}
	for _, episode := range overview.RecentEpisodes {
		text.WriteString(episode + "\n")
	}
	text.WriteString("\nEdit the files by hand, or use /memory remember and /memory forget.")
	return text.String()
}

// ReflectionSummary says in one line what the reflection changed.
func ReflectionSummary(outcome types.ReflectionOutcome) string {
	if outcome.Skipped {
		return "Nothing new to save to memory."
	}
	changed := outcome.Saved + outcome.Updated + outcome.Forgotten
	if changed == 0 && outcome.Declined == 0 {
		return "Memory unchanged: nothing in this conversation needed remembering."
	}
	summary := fmt.Sprintf("Memory: %d saved, %d updated, %d forgotten", outcome.Saved, outcome.Updated, outcome.Forgotten)
	if outcome.Declined > 0 {
		summary += fmt.Sprintf(", %d declined", outcome.Declined)
	}
	return summary + ". See /memory."
}
