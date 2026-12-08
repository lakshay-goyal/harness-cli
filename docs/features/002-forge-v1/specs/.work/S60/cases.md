# S60 cases

Design (sources: PRD §9.3, §6; S14 Q03 read-only library; research #1–#3):
- "Run" = one Forge project's research (a project dir with .forge/state.json). Evidence = current project + `--from` dirs.
- Claim counts when status verified and not stale; signature = sha256 hex of normalized text (lowercase, runs of non
  letter/digit → one space, trimmed). Recurs when seen in ≥ min-runs distinct projects (default 3).
- Attribution: project must pin exactly one recipe in forge.lock; else skipped with reason.
- Target: facet platform|failure_modes → known_limits; else checklist. Skip if already present (normalized equal).
- One pending proposal per recipe; rejected signatures never re-proposed; approved-not-shipped holds back the recipe.
- Version: next minor after max(library version, every proposal target of the recipe).
- Review: each pending proposal → single_choice approve|reject|later, default later (answer file missing → later).
  reject → free_text reason, default "rejected by reviewer". Approve → write RECIPE.md v<target> under the proposal folder,
  then mark approved. Library base hash changed → proposal marked stale before review.
Edge cases: no projects with pins; zero recurring claims; claim text > 500 chars or with newline; duplicate --from;
--from not a project (3); --min-runs < 2 or > 1000 (2); corrupt claims (1); corrupt proposal (1); save fails (1);
prompter EOF (10, earlier decisions kept); ctx cancelled; recipe no longer in library (proposal stale); 20+ additions cap.
Open: Q01 runs meaning; Q02 min runs 3; Q03 target section by facet; Q04 where approved recipes go; Q05 multi-pin skip;
Q06 dtos/mappers outside Owns.
