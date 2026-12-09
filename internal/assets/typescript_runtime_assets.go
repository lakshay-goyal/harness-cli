package assets

import "embed"

// TypeScriptRuntimeDirectory is the folder inside TypeScriptRuntimeFiles that holds the runtime modules.
const TypeScriptRuntimeDirectory = "typescript/runtime"

// TypeScriptRuntimeFiles holds the TypeScript runtime library that every generated project copies into src/runtime/.
//
//go:embed typescript/runtime
var TypeScriptRuntimeFiles embed.FS
