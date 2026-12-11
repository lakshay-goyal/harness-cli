package assets

import _ "embed"

// ForgeIndexHeaderTemplate is the user part of the FORGE.md that forge init writes (11 lines, three tokens).
//
//go:embed forgeindex/forge_md_header.md
var ForgeIndexHeaderTemplate string
