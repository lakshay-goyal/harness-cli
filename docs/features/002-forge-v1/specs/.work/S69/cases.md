# S69 cases (condensed; the spec §2/§6/§7/§9 are the full versions)
EARS themes: input guards (goal, stop-after, prompter, sink); init-if-needed and already-started conflict; the six steps in
order with what each calls; sign gate question; post-step phase check (passed → next; blocked → 7; else paused 5); errors pass
through unchanged; cancellation between steps (10); stop-after; finish without deploy; resume = first phase not passed;
forge research = reset facets + facets + verify + gaps(refresh) + decide; progress events + cost lines; event sink failures.
Edge checklist: blank/long/unicode goal; project folder name with spaces/unicode → slug; init twice / project started → 4;
missing project on resume → 3; every phase passed → resume prints done, exit 0; stale phase resumes there; crash mid-phase
(running) → same phase re-entered; draft intent unsigned → ask sign without re-interview; signed intent with intake not passed
→ SignIntent repair, no question; sink Emit error → warn and continue; cost NaN impossible (S03 guards); fixed clock.
Open questions (defaults): project name from folder slug ("workflow" fallback); simulate re-runs on resume; claims verified =
all claims with status "" or unverified; sign question default no; variants 3; faults on, seed 1, window 7d; events to both
sinks; forge research asks gaps decide too.
Test order: pure helpers (slug, next phase, cost line) → guards → RunNew happy path with fakes → pauses/blocks/errors →
resume table → research → events/cost → commands.
