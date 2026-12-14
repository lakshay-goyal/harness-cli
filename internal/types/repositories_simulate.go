package types

import (
	"harness_cli/internal/models/verifymodels"
)

// SimulationOutputReader is the one Go reader of S35's harness files (summary.json, ledger.jsonl,
// transcript.jsonl) and of S44's result.json / latest.json. S48 and S49 reuse it; nobody else decodes these files.
type SimulationOutputReader interface {
	// FindOutputs reads the three harness files of a run. A missing summary is fs.ErrNotExist; a missing
	// ledger or transcript is empty; bad JSON or a wrong version is *apperrors.ErrSimulationOutputUnreadable.
	FindOutputs(runID string) (*verifymodels.SimulationOutputs, error)
	// FindRun reads sim/<run-id>/result.json; a missing file is fs.ErrNotExist.
	FindRun(runID string) (*verifymodels.SimulationRun, error)
	// FindLatestRun reads the run sim/latest.json points at; no latest.json is fs.ErrNotExist.
	FindLatestRun() (*verifymodels.SimulationRun, error)
}

// SimulationRepository is the reader plus the writes only S44 makes.
type SimulationRepository interface {
	SimulationOutputReader
	// CompiledEntryExists reports whether the project store has src/main.ts.
	CompiledEntryExists() (bool, error)
	// SaveFaultPlan writes sim/fault-plans/<run-id>.json and returns that .forge-relative path.
	SaveFaultPlan(runID string, plan verifymodels.FaultPlan) (string, error)
	// SaveRun writes sim/<run-id>/result.json, then sim/latest.json.
	SaveRun(run *verifymodels.SimulationRun) error
}

// SimulationNodeInputReader reads the node inputs the TS runtime recorded during a simulation (S79 §4.3).
type SimulationNodeInputReader interface {
	// FindNodeInputs reads judge/sim-inputs/<simulationRunID>/<fireRunID>/inputs.jsonl. Missing file → empty, nil.
	// Bad line → *apperrors.ErrSimulationOutputUnreadable{File, Line, Reason}. Callers validate the ids; an id that
	// would leave its folder is still refused here as a path error (the same check S44 uses).
	FindNodeInputs(simulationRunID string, fireRunID string) ([]verifymodels.NodeInputRecord, error)
}
