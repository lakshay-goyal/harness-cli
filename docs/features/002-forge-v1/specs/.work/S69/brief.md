# S69 brief · pipeline-orchestrator
Task row (08-workflow.md:94): S69 | REQ-C09, REQ-NF01 | depends S03, S29, S30, S31, S37, S38, S44, S46, S49, S51, S54, S62 | wave 9 | deep |
Owns: int/services/{pipeline_service,pipeline_steps}*, int/models/pipeline.go, int/apperrors/pipeline_errors.go, int/cli/{new,resume,research}_command*.
SPEC-NOTES: forge new "<goal>": init if needed → intake S29 → research S30+S31 → gaps S37 → design S38 → build S46 → verify+fix
S54/S62 → simulate S44 → accept S49, pausing at user gates, stopping at blocked/refused with the right exit code; forge resume
from state.json (NF01); forge research re-runs facets + quote verify + gaps; live cost line per phase; no auto-deploy.
REQ-C09: forge new full pipeline pausing at each gate; single-phase re-runs mark downstream stale (S03 StartPhase does it).
REQ-NF01: every phase resumes after a crash from state.json.
06 §1: `forge new "<goal>"` · `forge resume` · `forge research` (S69); §5 PipelineService RunNew(ctx, goal, prompter, sink) error;
Resume(ctx, prompter, sink) error. S72 (wave 10) uses it with --answers/--persona/--stop-after.
Step services (each spec §4): IntakeService.RunIntake/SignIntent (S29), ResearchFacetService.RunFacets/ResetFacets (S30),
ResearchRepository.FindClaims (S06), QuoteVerifierService.VerifyClaims (S31), GapService.LoadOrAnalyzeGaps/DecideGaps (S37),
DesignService.RunDesign (S38), BuildService.Build (S46), FixLoopService.VerifyUntilGreen (S62 → S54), SimulationService.SimulatePhase
(S44), AcceptanceService.CollectAcceptance (S49), PhaseService (S03), ProjectService.InitProject (S02), IntentService.GetIntent (S04),
adapters.Event/EventSink (S07), Prompter/Question (S19), NewLiveRunID (S51).
