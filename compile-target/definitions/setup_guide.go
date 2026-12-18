package definitions

import (
	"fmt"
	"strings"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
)

// SetupGuideFile is the setup guide written into every finished product folder.
const SetupGuideFile = "SETUP.md"

// setupAccountsFixedOrder is the order accounts are listed: the order S02 names them (Gmail, OpenRouter, n8n).
var setupAccountsFixedOrder = []string{"Gmail", "OpenRouter", "n8n"}

// SetupGuideFor writes SETUP.md from the workflow's blocks, never from a model (S02 step 8). It names the accounts
// to connect in order, how to switch the workflow on in this framework's folder, and the local-computer note for
// every framework except n8n.
func SetupGuideFor(spec *designmodels.WorkflowSpec, framework string) (string, error) {
	if spec == nil {
		return "", sharederrors.NewErrInvalidInput("spec", "there is no spec to write SETUP.md from")
	}
	folder, startCommand, switchOn, err := setupDeliveryFor(framework)
	if err != nil {
		return "", err
	}
	accounts, reasons := setupAccountsOf(spec, framework)
	var guide strings.Builder
	guide.WriteString("# Setup: " + spec.ID + " (" + framework + ")\n\n")
	guide.WriteString("Forge wrote this guide from the workflow blocks. It holds no secret values.\n\n")
	guide.WriteString("## Folder\n\n")
	guide.WriteString(folder + "\n\n")
	guide.WriteString("## 1. Connect these accounts, in this order\n\n")
	if len(accounts) == 0 {
		guide.WriteString("This workflow needs no external account. Connect nothing before you switch it on.\n\n")
	}
	for index, account := range accounts {
		fmt.Fprintf(&guide, "%d. **%s** — %s\n", index+1, account, reasons[account])
	}
	if len(accounts) > 0 {
		guide.WriteString("\nForge never asks for keys or passwords and never stores them in this folder. Connect the accounts as described by your framework and keep credentials in the framework's own credential store or local environment.\n\n")
	}
	guide.WriteString("## 2. Switch the workflow on\n\n")
	guide.WriteString(switchOn + "\n\n")
	guide.WriteString("Start command: `" + startCommand + "`.\n\n")
	if framework != intakemodels.FrameworkN8n {
		guide.WriteString("Everything except n8n runs on your computer, so it works only while the computer is on. To run it on a schedule, schedule this command with your system scheduler (cron, launchd or Task Scheduler).\n\n")
	}
	guide.WriteString("## What only you can do\n")
	guide.WriteString("- Connect the accounts above.\n")
	guide.WriteString("- Switch the workflow on.\n")
	return guide.String(), nil
}

// setupDeliveryFor returns the folder sentence, start command and switch-on steps of one framework (S02 step 8).
func setupDeliveryFor(framework string) (string, string, string, error) {
	switch framework {
	case intakemodels.FrameworkTypeScript:
		return "The product is in the project root (`.`).", "npm start",
			"In the project root run `npm start`. It runs once, so use your system scheduler to run it on the schedule.", nil
	case intakemodels.FrameworkPython, intakemodels.FrameworkCrewAI, intakemodels.FrameworkLangGraph:
		folder := "exports/" + framework
		return "The product is in `" + folder + "/`.", "main.py --run-once",
			"In the `" + folder + "/` folder, activate the local environment and run `main.py --run-once` (for example `.venv/bin/python main.py --run-once`). To run it on a schedule, schedule that command with your system scheduler.", nil
	case intakemodels.FrameworkN8n:
		return "The product is in `exports/n8n/`.", "import workflow.json",
			"Open your n8n account, import `workflow.json` from `exports/n8n/`, then open the workflow and turn it on with the Active toggle (activate it).", nil
	case intakemodels.FrameworkAgentSDK:
		return "The product is in `exports/agent-sdk/`.", "npm start",
			"In the `exports/agent-sdk/` folder run `npm start`. It runs once, so use your system scheduler to run it on the schedule.", nil
	}
	return "", "", "", sharederrors.NewErrInvalidInput("framework", "unknown framework "+framework)
}

// setupAccountsOf returns the accounts a workflow needs, in fixed order, with the block-based reason for each.
func setupAccountsOf(spec *designmodels.WorkflowSpec, framework string) ([]string, map[string]string) {
	used := map[string][]string{}
	for _, node := range spec.Nodes {
		addSetupNodeAccounts(used, node, framework)
	}
	if framework == intakemodels.FrameworkN8n {
		used["n8n"] = append(used["n8n"], "n8n")
	}
	return setupAccountsFromUsed(used)
}

func addSetupNodeAccounts(used map[string][]string, node designmodels.SpecNode, framework string) {
	switch node.Block {
	case "email.send":
		addSetupAccountUse(used, "Gmail", node)
	case "approval.ask":
		addApprovalAccountUse(used, node, framework)
	case "text.write", blockAgentTask:
		addSetupAccountUse(used, "OpenRouter", node)
	default:
		addDefaultSetupNodeAccounts(used, node)
	}
}

func addApprovalAccountUse(used map[string][]string, node designmodels.SpecNode, framework string) {
	channel, _ := node.Settings["channel"].(string)
	if channel == "" || strings.HasPrefix(strings.ToLower(strings.TrimSpace(channel)), "email:") || framework == intakemodels.FrameworkN8n {
		addSetupAccountUse(used, "Gmail", node)
	}
}

func addDefaultSetupNodeAccounts(used map[string][]string, node designmodels.SpecNode) {
	if node.Kind == designmodels.NodeKindLLM || node.Kind == designmodels.NodeKindAgent {
		addSetupAccountUse(used, "OpenRouter", node)
	}
	uses := strings.ToLower(node.Uses)
	if strings.Contains(uses, "email") || strings.Contains(uses, "gmail") {
		addSetupAccountUse(used, "Gmail", node)
	}
}

func addSetupAccountUse(used map[string][]string, account string, node designmodels.SpecNode) {
	label := node.Block
	if label == "" {
		label = node.Kind
	}
	if !containsString(used[account], label) {
		used[account] = append(used[account], label)
	}
}

func setupAccountsFromUsed(used map[string][]string) ([]string, map[string]string) {
	reasons := map[string]string{}
	accounts := []string{}
	for _, account := range setupAccountsFixedOrder {
		if len(used[account]) == 0 {
			continue
		}
		accounts = append(accounts, account)
		reasons[account] = setupAccountReason(account, used[account])
	}
	return accounts, reasons
}

func setupAccountReason(account string, labels []string) string {
	switch account {
	case "Gmail":
		return "connect the Gmail account used by the email steps (" + strings.Join(labels, ", ") + ")."
	case "OpenRouter":
		return "connect the OpenRouter account used by the model steps (" + strings.Join(labels, ", ") + ")."
	case "n8n":
		return "create or sign in to your n8n account (cloud or your own instance) where workflow.json runs."
	}
	return ""
}
