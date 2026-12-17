package compiletarget

import "harness_cli/internal/models/intakemodels"

// ExportsFolder is the project folder that holds one export per framework: exports/<framework>/.
const ExportsFolder = "exports"

// FrameworkNeedsExport says whether a framework gets its own export folder; only typescript does not.
func FrameworkNeedsExport(framework string) bool {
	return framework != intakemodels.FrameworkTypeScript
}

// ExportDirectoryOf is "exports/<framework>", relative to the project folder.
func ExportDirectoryOf(framework string) string {
	return ExportsFolder + "/" + framework
}

// PackageInstallDirectoryOf is where a framework product installs its own packages: exports/<framework> for the
// Agent SDK's node_modules, else the Python environment folder exports/<framework>/.venv.
func PackageInstallDirectoryOf(framework string) string {
	if framework == "agent-sdk" {
		return ExportDirectoryOf(framework)
	}
	return PythonEnvironmentDirectoryOf(framework)
}
