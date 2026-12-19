package types

import (
	"context"
	"io"
	"log/slog"
	"time"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
)

// DisclosingDesignService is the S38 DesignService plus the data-handling calls.
type DisclosingDesignService interface {
	DesignService
	// RunDesignDisclosed runs the design phase and returns one data-handling summary per variant.
	RunDesignDisclosed(ctx context.Context, count int, prompter Prompter) (designmodels.DisclosedDesignOutcome, error)
	// PickVariantDisclosed records the data handling of a variant, then picks it.
	PickVariantDisclosed(letter string) (designmodels.DataHandlingRecord, error)
	// FindRecordedDataHandling returns the record of the picked spec.
	FindRecordedDataHandling() (designmodels.DataHandlingRecord, error)
}

// SpecDiffService compares two workflow specs and plans what to verify again.
//
// It is pure: no repository, no logger and no clock. The same inputs always give the same output,
// and the inputs are never changed.
type SpecDiffService interface {
	// Diff lists everything that changed from oldSpec to newSpec. A nil spec counts as an empty one.
	Diff(oldSpec, newSpec *designmodels.WorkflowSpec) designmodels.SpecDiff
	// Impact marks the nodes of spec that a diff touches and every node downstream of them.
	Impact(diff designmodels.SpecDiff, spec *designmodels.WorkflowSpec) designmodels.ImpactAnalysis
	// PlanReverify classifies every change and says which verify layers and extra checks run again.
	PlanReverify(diff designmodels.SpecDiff, impact designmodels.ImpactAnalysis) designmodels.ReverifyPlan
	// NextVersion applies a semver bump ("none", "patch", "minor", "major") to a vMAJOR.MINOR.PATCH version.
	NextVersion(currentVersion string, bump string) (string, error)
}

// SpecDiagramService draws a workflow spec as a Mermaid flowchart for review.
type SpecDiagramService interface {
	// RenderDiagram loads the picked spec or one variant, draws it and, when asked, writes the file.
	RenderDiagram(options SpecDiagramOptions) (SpecDiagramResult, error)
	// DrawSpec draws a spec that is already loaded. It reads and writes no file.
	DrawSpec(spec *designmodels.WorkflowSpec) (SpecDiagramResult, error)
}

// SpecService reads, checks and hashes the workflow spec (spec.yaml).
// For GetSpec, DescribeSpec, ValidateSpec and ValidateSpecFile an empty path means models.DefaultSpecPath.
type SpecService interface {
	// GetSpec loads the spec at path without validating it.
	GetSpec(path string) (*designmodels.WorkflowSpec, error)
	// DescribeSpec loads the spec at path and adds its location and content hash.
	DescribeSpec(path string) (designmodels.SpecDescription, error)
	// ValidateSpec loads the spec at path and checks every rule. Problems come with ErrSpecInvalid.
	ValidateSpec(path string) ([]designmodels.SpecValidationProblem, error)
	// ValidateSpecFile reads the spec at path once, checks every rule and hashes that same spec.
	// Problems come with ErrSpecInvalid. It is the `forge spec validate` feature.
	ValidateSpecFile(path string) (designmodels.SpecCheck, error)
	// CheckSpec runs every rule on a spec that is already in memory.
	CheckSpec(spec *designmodels.WorkflowSpec) []designmodels.SpecValidationProblem
	// SpecHash returns the SHA-256 of the spec's canonical JSON as 64 lowercase hex characters.
	SpecHash(spec *designmodels.WorkflowSpec) (string, error)
	// SchemaJSON returns the published JSON Schema of spec.yaml.
	SchemaJSON() []byte
}

// SpecReviewService asks an isolated reviewer to check one workflow spec and returns its tagged record.
type SpecReviewService interface {
	// ReviewSpec reviews the spec at specPath and returns the record. S38 saves it; this service writes nothing.
	ReviewSpec(ctx context.Context, specPath string) (designmodels.SpecReview, error)
}

// SpecLintService runs the L0 lint rules on a workflow spec (`forge lint`).
type SpecLintService interface {
	// LintSpec lints the spec at specPath (relative to the .forge folder). When some finding is an error,
	// it returns the full report together with ErrLintFailed.
	LintSpec(specPath string) (designmodels.LintReport, error)
}

// SpecDiagramOptions are the optional flags of `forge diagram`.
type SpecDiagramOptions struct {
	Variant         string // "" or a, b, c
	VariantGiven    bool   // --variant was on the command line (even empty)
	OutputFile      string // project-store path, must end in .mmd
	OutputFileGiven bool   // --out was on the command line (even empty)
}

// DataHandlingSummaryService builds and records data-handling summaries.
type DataHandlingSummaryService interface {
	// SummarizeSpec says which nodes send data off the machine. It is pure (R07).
	SummarizeSpec(spec *designmodels.WorkflowSpec) designmodels.DataHandlingSummary
	// DescribeVariant builds the record of one saved variant. It writes nothing (R08, R09).
	DescribeVariant(letter string) (designmodels.DataHandlingRecord, error)
	// SaveRecord writes data_handling.json.
	SaveRecord(record designmodels.DataHandlingRecord) error
	// FindRecorded returns the record when it matches the current spec.yaml (R17).
	FindRecorded() (designmodels.DataHandlingRecord, error)
	// FindPreviousRecord returns the record on disk before a new pick. A missing or corrupt file is "no previous record".
	FindPreviousRecord() (previous designmodels.DataHandlingRecord, existed bool, err error)
	// RestorePreviousRecord puts the previous record back, or deletes data_handling.json when there was none.
	RestorePreviousRecord(previous designmodels.DataHandlingRecord, existed bool) error
}

// DisclosingDesignServiceDependencies lists everything the decorator needs.
type DisclosingDesignServiceDependencies struct {
	Inner        DesignService
	DataHandling DataHandlingSummaryService
	Logger       *slog.Logger
}

// SpecDiagramResult is the diagram and the facts a person needs to review it.
type SpecDiagramResult struct {
	SpecID      string
	SpecPath    string // store path that was read; "" for DrawSpec
	SpecHash    string // "" for DrawSpec
	Source      string // the Mermaid text
	Nodes       []SpecDiagramNode
	Connections []SpecDiagramConnection
	OutputPath  string // store-relative; "" when nothing was written
	DisplayPath string // filepath.Join(projectFileStore.RootDirectory(), OutputPath)
}

// TraceabilityService builds, scores and saves the L4 traceability matrix (PRD §10.4).
type TraceabilityService interface {
	// BuildMatrix builds the matrix from the intent and the spec with no evidence (all unknown) and saves it.
	BuildMatrix(ctx context.Context) (*designmodels.TraceabilityMatrix, error)
	// ScoreMatrix rebuilds the matrix, scores it from the evidence, re-checks adopted gaps, saves it and returns the result.
	ScoreMatrix(ctx context.Context, evidence TraceabilityEvidence) (TraceabilityOutcome, error)
}

// DesignScoringService scores a spec variant on the weighted design rubric (PRD §8 phase 2).
type DesignScoringService interface {
	ScoreVariant(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract, claims []researchmodels.Claim, cost *sharedmodels.CostProjection) designmodels.DesignScore
}

// SpecDiagramNode is one drawn spec node, in spec order.
type SpecDiagramNode struct {
	SpecID    string // the real node id, redacted and cleaned (no Mermaid entities)
	Kind      string // redacted and cleaned the same way
	Effects   string // "none" when empty; redacted and cleaned the same way
	HumanGate bool
}

// DataHandlingSummaryServiceDependencies lists everything the summary service needs.
type DataHandlingSummaryServiceDependencies struct {
	SpecRepository         SpecRepository
	SpecService            SpecService
	VariantRepository      VariantRepository
	DataHandlingRepository DataHandlingRepository
	Logger                 *slog.Logger
	Clock                  func() time.Time
}

// SpecDiagramConnection is one drawn edge. From is "(trigger)" for the synthetic first edges.
type SpecDiagramConnection struct{ From, To string }

// TraceabilityEvidence is what the lower layers and the holistic judge found. A nil layer was not run.
type TraceabilityEvidence struct {
	NodeTests  *verifymodels.LayerResult // L1 (S42): Nodes
	Simulation *verifymodels.LayerResult // L3 (S44)
	Judge      *verifymodels.LayerResult // holistic judge (S48): Criteria
	// SimulationTestsNodes is true for a framework without an L1 layer (n8n): its L3 proof runs every node of the
	// workflow in the pinned container, so that proof is each node's test.
	SimulationTestsNodes bool
}

// GapCheck is the L4 re-check of one adopted or pending research gap.
type GapCheck struct {
	GapID   string
	Status  sharedmodels.CheckStatus
	NodeIDs []string // implementing nodes, spec order; empty when none
	Note    string   // empty when Status is pass
}

// TraceabilityOutcome is the scored matrix, the gap checks and the L4 traceability layer part.
type TraceabilityOutcome struct {
	Matrix    *designmodels.TraceabilityMatrix
	GapChecks []GapCheck
	Layer     verifymodels.LayerResult // Status, Criteria, Notes only
}

// DesignService runs the design phase: propose variants, let the user pick one, compare two.
type DesignService interface {
	// ProposeVariants proposes, checks and saves 1 to 3 spec variants. The design phase stays running.
	ProposeVariants(ctx context.Context, count int) ([]designmodels.DesignVariant, error)
	// RunDesign proposes the variants and, when prompter is not nil, asks which one to pick and picks it.
	RunDesign(ctx context.Context, count int, prompter Prompter) (designmodels.DesignOutcome, error)
	// PickVariant makes one checked variant the project's spec.yaml and passes the design phase.
	PickVariant(letter string) error
	// DiffVariants compares two saved variants without changing anything.
	DiffVariants(leftLetter string, rightLetter string) (designmodels.VariantDiff, error)
	// RepairSpec applies a small patch to the saved design after checks, a shown difference and a person's yes.
	RepairSpec(ctx context.Context, request SpecRepairRequest, prompter Prompter) (designmodels.SpecRepairOutcome, error)
	// ConfirmHandEditedSpec checks a hand-edited spec.yaml, shows the difference, runs the checks and asks once.
	ConfirmHandEditedSpec(ctx context.Context, prompter Prompter) (designmodels.SpecEditOutcome, error)
}

// SpecRepairRequest is the chat repair_spec input: a reason and the step-5 patch JSON. It has no path.
type SpecRepairRequest struct {
	Reason    string
	PatchJSON []byte
}

// FieldValue is one compared field of a node or a spec: its contract path and its JSON text ("" when absent).
type FieldValue struct {
	Path string
	Text string
}

// DesignServiceDependencies lists everything the design service needs.
type DesignServiceDependencies struct {
	PhaseService         PhaseService
	IntentService        IntentService
	ResearchRepository   ResearchRepository
	SpecService          SpecService
	SpecRepository       SpecRepository
	VariantRepository    VariantRepository
	ProfileService       ProfileService
	CoreAdapter          CoreAdapter
	EventSink            EventSink
	SpecLintService      SpecLintService
	LintRules            []Rule           // the same rules the lint service runs; used for the prompt list
	SpecBuildChecker     SpecBuildChecker // L0-17 check used when a patch is rechecked
	SpecReviewService    SpecReviewService
	CostService          CostService
	DesignScoringService DesignScoringService
	WorkingDirectory     string // absolute project folder (S02 Config.ProjectDirectory)
	Logger               *slog.Logger
	Clock                func() time.Time
	RandomSource         io.Reader // crypto/rand.Reader in production
	// FrameworkChangeService refuses a pick when config.json names another framework than the signed contract; nil
	// skips the check.
	FrameworkChangeService FrameworkChangeService
	// DeploymentRepository refuses repair_spec while a live deployment uses the design; nil skips the check.
	DeploymentRepository DeploymentRepository
	// SpecDiffService shows the difference of a repair or hand edit; nil builds the default service.
	SpecDiffService SpecDiffService
}

// DesignInputs are the files the architect reads. A nil reference or gap list means "none recorded".
type DesignInputs struct {
	Intent    *intakemodels.IntentContract
	Claims    []researchmodels.Claim
	Reference *researchmodels.ReferenceWorkflow
	Gaps      *researchmodels.GapList
	Template  *researchmodels.TemplateMatch // strong template match from research (S04 step 1, S05-001)
}

// SemanticVersionParts are the three numbers of a vMAJOR.MINOR.PATCH version.
type SemanticVersionParts struct {
	Major int
	Minor int
	Patch int
}
