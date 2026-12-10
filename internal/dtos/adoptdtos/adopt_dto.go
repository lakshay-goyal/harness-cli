package adoptdtos

// AdoptOutcomeDTO is what `forge adopt` prints; `--json` prints it with these snake_case keys.
type AdoptOutcomeDTO struct {
	SourcePath    string               `json:"source_path"`
	Kind          string               `json:"kind"`
	SourceName    string               `json:"source_name"`
	SpecID        string               `json:"spec_id"`
	NodeCount     int                  `json:"node_count"`
	EdgeCount     int                  `json:"edge_count"`
	Assumptions   []AdoptAssumptionDTO `json:"assumptions"`
	NotImported   []AdoptFindingDTO    `json:"not_imported"`
	WrittenFiles  []string             `json:"written_files"`
	VerifyVerdict string               `json:"verify_verdict"`
	ReportPath    string               `json:"report_path"`
}

// AdoptAssumptionDTO is one value adopt assumed for a slot.
type AdoptAssumptionDTO struct {
	Slot    string `json:"slot"`
	Value   string `json:"value"`
	Assumed bool   `json:"assumed"`
}

// AdoptFindingDTO is one part of the source that was not imported, with the reason.
type AdoptFindingDTO struct {
	Part   string `json:"part"`
	Reason string `json:"reason"`
}
