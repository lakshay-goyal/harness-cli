package agent

import (
	"context"
	"encoding/json"
	"fmt"

	"harness_cli/internal/requests"
	"harness_cli/internal/services/shared"
)

// Descriptions and schemas of the memory tools.
const (
	rememberDescription = "Save one short memory that later sessions start with, or update the memory with the same name. " +
		"scope global = true for the person in every project (their preferences, how they like to work, facts about them); " +
		"scope project = only this project (its conventions, decisions, accounts, constraints). " +
		"kind fact = a preference, decision or fact; kind procedure = how to do something here that worked. " +
		"Save when the person says remember, always, never or prefer, when they correct you, and when a non-obvious way of doing something worked. " +
		"Never save secrets, things the project files already say, or details that only matter in this turn. " +
		"Reuse an existing name from your memory to update it instead of adding a near-duplicate."
	forgetMemoryDescription = "Delete one saved memory by scope, kind and name, when the person asks you to forget it or it is no longer true."
	rememberSchema          = `{"type":"object","properties":{"scope":{"type":"string","enum":["global","project"]},"kind":{"type":"string","enum":["fact","procedure"]},"name":{"type":"string","description":"short label, for example prefers-typescript; reuse an existing name to update it"},"description":{"type":"string","description":"one short line, at most 300 characters, for example: wants every workflow written in TypeScript, never Python"}},"required":["scope","kind","name","description"],"additionalProperties":false}`
	forgetMemorySchema      = `{"type":"object","properties":{"scope":{"type":"string","enum":["global","project"]},"kind":{"type":"string","enum":["fact","procedure"]},"name":{"type":"string"}},"required":["scope","kind","name"],"additionalProperties":false}`
)

// rememberArguments are the arguments of remember.
type rememberArguments struct {
	Scope       string `json:"scope"`
	Kind        string `json:"kind"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

// remember saves one memory entry and says whether it was new or replaced an older one.
func (toolbox *Toolbox) remember(_ context.Context, arguments json.RawMessage, _ shared.Prompter) (any, error) {
	var input rememberArguments
	if err := decodeToolArguments("remember", arguments, &input); err != nil {
		return nil, err
	}
	request := requests.RememberMemoryRequest{Scope: input.Scope, Kind: input.Kind, Name: input.Name, Description: input.Description}
	replaced, err := toolbox.memoryService().Remember(request)
	if err != nil {
		return nil, err
	}
	if replaced {
		return fmt.Sprintf("updated the %s %s memory %q", input.Scope, input.Kind, input.Name), nil
	}
	return fmt.Sprintf("saved the %s %s memory %q; later sessions start with it", input.Scope, input.Kind, input.Name), nil
}

// forgetMemoryArguments are the arguments of forget_memory.
type forgetMemoryArguments struct {
	Scope string `json:"scope"`
	Kind  string `json:"kind"`
	Name  string `json:"name"`
}

// forgetMemory deletes one memory entry.
func (toolbox *Toolbox) forgetMemory(_ context.Context, arguments json.RawMessage, _ shared.Prompter) (any, error) {
	var input forgetMemoryArguments
	if err := decodeToolArguments("forget_memory", arguments, &input); err != nil {
		return nil, err
	}
	request := requests.ForgetMemoryRequest{Scope: input.Scope, Kind: input.Kind, Name: input.Name}
	if err := toolbox.memoryService().Forget(request); err != nil {
		return nil, err
	}
	return fmt.Sprintf("forgot the %s %s memory %q", input.Scope, input.Kind, input.Name), nil
}

// memoryService returns the toolbox's memory, or one that saves nothing when the toolbox was built without one.
func (toolbox *Toolbox) memoryService() MemoryService {
	if toolbox.dependencies.MemoryService == nil {
		return noMemoryService{}
	}
	return toolbox.dependencies.MemoryService
}
