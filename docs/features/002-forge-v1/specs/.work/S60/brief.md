# S60 brief · recipe-promotion

Task row (08-workflow.md:85): S60 | recipe-promotion | REQ-F16 | depends S06, S14 | wave 7 | standard |
Owns: int/services/recipe_promotion_service*, int/models/recipe_proposal.go, int/repositories/proposal_repository*,
int/cli/recipes_promote_command*. Implicit (D16): int/apperrors/recipe_promotion_errors.go.

REQ-F16 (02-requirements.md:30, PRD §9.3 line 585, §15 F16 "Could"): Recipe promotion from recurring research
claims, with human review. Build: recurrence detection + proposal files + review gate. Keep working: proposal
tests; nothing promoted without approval.
PRD §6 (00-prd.md:157): recipes are versioned markdown packages; "Research output that proves useful can be
promoted into a recipe after human review."

SPEC-NOTES S60: detect verified claims recurring across runs (normalized signature), write
proposals/recipes/<id>.md with diff, `forge recipes promote` human approve/reject each, approval bumps recipe
version; nothing changes without approval.

Contracts:
- 06-contracts §1: `forge recipes promote [--answers file]` · S60 · human review gate.
- 06-contracts §2: `proposals/recipes/<id>.md` recipe update proposals · S60 · user.
- §3 exit codes 0–10. No env var for S60.
- S06 §4: Claim{ID, Facet, Claim, Level, Sources, Corroboration, Confidence, Status, AppliesTo, CheckedAt, Stale, SchemaVersion};
  ResearchRepository.FindClaims (missing claims.jsonl → empty); NewResearchRepository(fileStore).
- S14 §4: Recipe{SchemaVersion, ID, Version, Title, Description, Keywords, Slots, Checklist, KnownLimits, Body, ContentHash};
  RecipeService{ListRecipes, GetRecipe, MatchRecipe, PinRecipe}; LockRepository{LockExists, FindLock, SaveLock};
  NewLockRepository(projectFileStore); ForgeLock.Recipes []LockedItem{ID, Version, Hash}; embedded library is
  read-only (assets.RecipeFiles); S14 Q03: no project-local recipe overrides; version pattern ^v\d+\.\d+\.\d+$.
- S19 (wave earlier): services.Prompter.Ask(models.Question) (models.Answer, error); --answers → adapters.NewAnswerFilePrompter(path),
  else cli.NewTerminalPrompter(in, out) (S37 R27 pattern). Missing answer → default; no default → ErrAnswerMissing (2).
