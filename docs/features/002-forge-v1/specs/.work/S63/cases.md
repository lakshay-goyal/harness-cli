# S63 cases (full tables in ../../S63-update-flow.md §2, §6, §7)
Flow: guards → record preparing → baseline+candidate workspaces (copies of live) → architect (new session, structured proposal, 1 repair)
→ S52 diff (caller sets AutonomyChange from intent? no: spec has no autonomy → nil; ChangedClaims from request) → impact → plan
→ build candidate → forge.lock connector findings → regression nodes forced into L1 scope → scoped verify (candidate)
→ regression check → shadow (baseline vs candidate simulation, same clock+seed) → re-accept per plan.Reaccept → simulate gate in candidate
→ install: undeploy → mirror candidate into live → RecordVersion → Deploy (canary) → record canary.
--check: monitors tripped → abort canary (restore baseline, redeploy) → rolled_back exit 6; deployment canary → progress exit 0;
deployment live → Promote(evidence) → promoted; refused → restore baseline → rolled_back exit 6.
--abort: canary/installing → restore; earlier → discard.
Edge hits: blank/huge/NUL change; unknown trigger kind; update in progress; no deployment; deployment canary/undeployed; live spec.yaml hash ≠ deployed;
no live version / meta hash ≠ deployed; architect stop reason ≠ completed; no structured output; >1 MiB; unknown field; spec id changed;
CheckSpec problems twice; no change (NoChanges); bump none with changes; build error; verify fail/blocked/infra/cancel; regression fixture
with blank failed node; failed node removed from spec; shadow baseline infra; candidate layer fail; unexpected ledger difference; payload-only
difference ignored; re-accept declined / prompter error; undeploy fails; install fails mid-way → restore; restore fails → recovery error
(live undeployed); RecordVersion fails; Deploy fails; ctx cancelled at a stage boundary; ctx cancelled during install (recovery uses
WithoutCancel); --check with deployment hash changed by hand; monitor unknown; corrupt update.json; schema_version 2; disk full on record save.
Open questions → defaults: Q01 no repository in Owns → workspace + record store in services (S51 precedent ProjectFileStore); Q02 no
live-read runtime mode → shadow = paired simulation; Q03 regression test = failing node re-verified in L1 (S55 D01); Q04 redeploy re-enters
canary (S51 Deploy always canary); Q05 --check is run by the user (no hook in S51 scheduler); Q06 monitor unknown neither trips nor blocks;
Q07 no DTO/mapper owned → output structs in the command file (S56 Q03 precedent); Q08 if_limit_tightened → always ask; Q09 one update at a time.
