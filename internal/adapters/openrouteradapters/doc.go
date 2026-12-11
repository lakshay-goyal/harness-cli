// Package openrouteradapters talks to OpenRouter, the only model provider Forge uses (ADR 0008): it checks a
// user's API key, names the variables that point the Claude Agent SDK at OpenRouter, and turns Forge model ids
// into OpenRouter model ids.
//
// Adapters speak only Forge types, return raw or classification errors, and never log.
package openrouteradapters
