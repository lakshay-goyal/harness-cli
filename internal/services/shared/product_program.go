package shared

import (
	"path/filepath"
	"runtime"
	"strings"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
)

// Runtime families of a product (S01 step 4, ADR 0011).
const (
	RuntimeNode   = "node"
	RuntimePython = "python"
	RuntimeN8n    = "n8n"
)

// Schedulers that run a finished product regularly.
const (
	SchedulerLocal = "local"
	SchedulerN8n   = "n8n"
)

// What a finished product's test state can say (S01-087).
const (
	TestStatusTested    = "tested"
	TestStatusConverted = "converted, not tested"
)

// ProductProgram says how a finished product is tested and run (S01 step 6).
type ProductProgram struct {
	Framework    string
	Runtime      string // RuntimeNode, RuntimePython or RuntimeN8n
	Directory    string // folder relative to the project root; "" for typescript
	Entry        string // entry file relative to Directory
	TestedFolder string // folder whose product is tested
	Status       string // TestStatusTested or TestStatusConverted
	Scheduler    string // SchedulerLocal or SchedulerN8n
}

// ProductProgramFor returns the one program of a framework. A blank framework is an old contract and means
// typescript. An unknown framework is ErrUnknownFramework.
func ProductProgramFor(target *sharedmodels.ProductTarget) (ProductProgram, error) {
	framework := intakemodels.FrameworkTypeScript
	if target != nil && strings.TrimSpace(target.Framework) != "" {
		framework = strings.ToLower(strings.TrimSpace(target.Framework))
	}
	switch framework {
	case intakemodels.FrameworkTypeScript:
		return ProductProgram{Framework: framework, Runtime: RuntimeNode, Entry: "src/main.ts", TestedFolder: "src", Status: TestStatusTested, Scheduler: SchedulerLocal}, nil
	case intakemodels.FrameworkPython:
		return ProductProgram{Framework: framework, Runtime: RuntimePython, Directory: "exports/python", Entry: "main.py", TestedFolder: "exports/python", Status: TestStatusTested, Scheduler: SchedulerLocal}, nil
	case intakemodels.FrameworkAgentSDK:
		return ProductProgram{Framework: framework, Runtime: RuntimeNode, Directory: "exports/agent-sdk", Entry: "src/main.ts", TestedFolder: "exports/agent-sdk", Status: TestStatusConverted, Scheduler: SchedulerLocal}, nil
	case intakemodels.FrameworkCrewAI:
		return ProductProgram{Framework: framework, Runtime: RuntimePython, Directory: "exports/crewai", Entry: "main.py", TestedFolder: "exports/crewai", Status: TestStatusConverted, Scheduler: SchedulerLocal}, nil
	case intakemodels.FrameworkLangGraph:
		return ProductProgram{Framework: framework, Runtime: RuntimePython, Directory: "exports/langgraph", Entry: "main.py", TestedFolder: "exports/langgraph", Status: TestStatusConverted, Scheduler: SchedulerLocal}, nil
	case intakemodels.FrameworkN8n:
		return ProductProgram{Framework: framework, Runtime: RuntimeN8n, Directory: "exports/n8n", Entry: "workflow.json", TestedFolder: "exports/n8n", Status: TestStatusConverted, Scheduler: SchedulerN8n}, nil
	}
	return ProductProgram{}, sharederrors.NewErrUnknownFramework(framework, intakemodels.FrameworkOptions())
}

// TestArguments are the arguments of a test run with one shared case: --proof <case>.
func (program ProductProgram) TestArguments(caseFile string) []string {
	return append([]string{program.Entry, "--proof", caseFile}, nil...)
}

// EvalNodeArguments are the arguments of an LLM node evaluation run.
func (program ProductProgram) EvalNodeArguments(nodeID string, caseFile string) []string {
	return []string{program.Entry, "--eval-node", nodeID, "--case", caseFile}
}

// SimulateArguments are the arguments of a simulation run, with the mode arguments after the entry file.
func (program ProductProgram) SimulateArguments(modeArguments []string) []string {
	return append([]string{program.Entry}, modeArguments...)
}

// RunArguments are the arguments of one regular live run.
func (program ProductProgram) RunArguments(runID string) []string {
	return []string{program.Entry, "--run-once", "--run-id", runID}
}

// DirectoryIn returns the absolute product folder under projectDirectory.
func (program ProductProgram) DirectoryIn(projectDirectory string) string {
	if program.Directory == "" {
		return projectDirectory
	}
	return filepath.Join(projectDirectory, filepath.FromSlash(program.Directory))
}

// EntryPath returns the entry file's path relative to the project root, with "/" separators.
func (program ProductProgram) EntryPath() string {
	if program.Directory == "" {
		return program.Entry
	}
	return program.Directory + "/" + program.Entry
}

// EnvironmentProgramIn returns the Python environment's program under projectDirectory.
func (program ProductProgram) EnvironmentProgramIn(projectDirectory string) string {
	programPath := "bin/python"
	if runtime.GOOS == "windows" {
		programPath = "Scripts/python.exe"
	}
	return filepath.Join(program.DirectoryIn(projectDirectory), ".venv", filepath.FromSlash(programPath))
}

// ProductProgramForResultFolder returns the tested folder of a framework, or "" for an unknown one.
func ProductProgramForResultFolder(framework string) string {
	program, err := ProductProgramFor(&sharedmodels.ProductTarget{Framework: framework})
	if err != nil {
		return ""
	}
	return program.TestedFolder
}
