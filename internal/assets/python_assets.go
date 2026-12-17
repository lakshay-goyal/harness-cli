package assets

import "embed"

// Folders inside PythonProjectFiles. Every python-family export copies the common folder, then its own folder
// (python, crewai or langgraph), which holds that framework's orchestrator.py. requirements.txt is generated from
// FrameworkVersionsJSON.
const (
	PythonProjectDirectory       = "python/project"
	PythonCommonProjectDirectory = "python/project/common"
)

// PythonProjectFiles holds the files of the python, crewai and langgraph exports: main.py, the forge_runtime
// package and one orchestrator per framework. "all:" keeps the __init__.py files, which embed would otherwise
// skip because their names start with "_".
//
//go:embed all:python/project
var PythonProjectFiles embed.FS

// PythonNodeBodyStubTemplate is the template of nodes/<id>_body.py, the file the builder later fills in by porting
// the verified TypeScript body. It uses the <% %> delimiters of every Forge template.
//
//go:embed python/node_body_stub.py.tmpl
var PythonNodeBodyStubTemplate string

// PythonNodeContextAPI is the Python body API (imports, signatures, the context fields) the port prompt shows the
// builder, so a port uses context.node_id and synchronous calls, not the TypeScript names (D1673).
//
//go:embed python/node_context_api.txt
var PythonNodeContextAPI string

// PythonEnvironmentStart is the short real start of a product's Python. It imports the framework and the product's
// packages, calls nothing, and opens no network connection.
//
//go:embed python/environment_start.py
var PythonEnvironmentStart string
