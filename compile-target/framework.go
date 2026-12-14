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
