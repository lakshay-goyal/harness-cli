package benchmodels

// Ablation names (PRD §11.3).
const (
	AblationNoResearch = "no-research"
	AblationL1Only     = "l1-only"
)

// Ablation is one named part of Forge that a bench arm can switch off.
type Ablation struct {
	Name        string
	Description string
}

// Ablations is the closed list, in the order the PRD names them. Never changed at run time.
var Ablations = []Ablation{
	{Name: AblationNoResearch, Description: "no research facets or claims; research passes with zero gaps, recorded as ablated"},
	{Name: AblationL1Only, Description: "verify runs layers L0 and L1 only; the verify gate decides on L0 and L1, recorded as ablated"},
}

// AblationMixed labels a scorecard whose tasks ran with different ablations.
const AblationMixed = "mixed"

// ABCandidateLabelPrefix starts the S67 run label of an ablated candidate arm: "ab-candidate-<name>".
const ABCandidateLabelPrefix = "ab-candidate-"

// AuditKindAblationApplied is the audit.jsonl kind written when an ablation relaxes a gate.
const AuditKindAblationApplied = "ablation_applied"

// Notes and labels that mark a relaxed check (never "pass").
const (
	AblationNotePrefix            = "ablated (" // + "<name>): …"
	VerifiedBasisFullLadder       = "full_ladder"
	VerifiedBasisAblatedMandatory = "ablated_mandatory_layers"
)
