package types

import (
	"harness_cli/internal/models/verifymodels"
)

// AcceptanceRepository reads and appends acceptance labels. Nothing else (simulation files are read by
// SimulationOutputReader).
type AcceptanceRepository interface {
	// FindAcceptanceLabels reads every label in file order. A missing file gives an empty list;
	// a bad line gives *AcceptanceDecodeError.
	FindAcceptanceLabels() ([]verifymodels.AcceptanceLabel, error)
	// AppendAcceptanceLabels adds all labels in one AppendFile call. An empty list makes no call.
	AppendAcceptanceLabels(labels []verifymodels.AcceptanceLabel) error
}

// HolisticJudgeRepository saves holistic judge records. Simulation files are read with S44's SimulationOutputReader.
type HolisticJudgeRepository interface {
	// SaveVerdictRecord writes the record bytes to judge/holistic/<id>.json and returns a raw store error unchanged.
	SaveVerdictRecord(simulationRunID string, record []byte) error
}

// BlockedReportRepository saves fix-loop blocked reports.
type BlockedReportRepository interface {
	// SaveBlockedReport writes reports/blocked-<CreatedAt UTC yyyy-mm-ddThh-mm>.json atomically and returns the
	// FORGE_DIR-relative path. A taken name gets -2 … -99; past -99 it returns an error.
	SaveBlockedReport(report *verifymodels.BlockedReport) (string, error)
}

// EvalRepository loads and saves eval sets, scratch case files and eval results. Nothing else.
type EvalRepository interface {
	// FindEvalCases reads a JSONL eval set in the project folder: fs.ErrNotExist when missing,
	// *EvalDecodeError for the first line that is not an EvalCase object. Blank lines are skipped.
	FindEvalCases(projectRelativePath string) ([]verifymodels.EvalCase, error)
	// SaveEvalCases writes the whole eval set at once, one compact JSON object per line.
	SaveEvalCases(projectRelativePath string, cases []verifymodels.EvalCase) error
	// EvalCasesExist reports whether the eval set file is there.
	EvalCasesExist(projectRelativePath string) (bool, error)
	// FindHeldOutCases reads judge/<id>/held_out.jsonl in the Forge folder; a missing file is an empty list.
	FindHeldOutCases(nodeID string) ([]verifymodels.EvalCase, error)
	// SaveHeldOutCases writes judge/<id>/held_out.jsonl in the Forge folder at once.
	SaveHeldOutCases(nodeID string, cases []verifymodels.EvalCase) error
	// WriteCaseFile writes judge/<id>/run/<case-id>.json ({"node_id","case_id","inputs"}) and returns its path.
	WriteCaseFile(nodeID string, evalCase verifymodels.EvalCase) (forgeRelativePath string, err error)
	// DeleteCaseFile removes a case file; a missing file is not an error.
	DeleteCaseFile(forgeRelativePath string) error
	// FindProjectText reads a text file in the project folder (a rubric); fs.ErrNotExist when missing.
	FindProjectText(projectRelativePath string) ([]byte, error)
	// SaveEvalResults writes evals/<id>/results.json in the Forge folder as indented JSON.
	SaveEvalResults(results *verifymodels.EvalResults) error
	// FindEvalResults reads evals/<id>/results.json; fs.ErrNotExist when missing.
	FindEvalResults(nodeID string) (*verifymodels.EvalResults, error)
}

// ReportRepository saves verification reports and finds them again.
type ReportRepository interface {
	// SaveReport writes the report under its UTC minute stamp and returns the relative path it used.
	SaveReport(report *verifymodels.VerifyReport) (path string, err error)
	// FindLatestReport loads the newest report in reports/, or returns an fs.ErrNotExist error.
	FindLatestReport() (*verifymodels.VerifyReport, error)
	// FindLatestReportPath returns the forge-folder path of the newest report in reports/, or an fs.ErrNotExist error.
	FindLatestReportPath() (string, error)
	// FindReport loads the report at a path relative to the forge folder.
	FindReport(relativePath string) (*verifymodels.VerifyReport, error)
}

// RunProofRepository saves and loads the S06 proof sheet at runs/<run-id>/proof.json.
type RunProofRepository interface {
	SaveProofSheet(runID string, sheet *verifymodels.ProofSheet) error
	FindProofSheet(runID string) (*verifymodels.ProofSheet, error)
}
