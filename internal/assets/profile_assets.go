package assets

import "embed"

// ProfileFiles holds the default agent profiles, their system prompts and the tool catalog, under profiles/.
//
//go:embed profiles/*.yaml profiles/*.md
var ProfileFiles embed.FS
