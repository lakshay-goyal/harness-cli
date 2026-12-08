# S17 cases (the full EARS list, edge cases and test plan are in the spec §2, §6, §7)
Design choices made here:
- Handlers fixed at sidecar.Start → adapter starts the sidecar itself, lazily, through a SidecarStarter (first param), so the
  adapter's own methods are the handlers. Lazy start keeps `forge status` working without node (app.go builds services once).
- Two mutexes: startMutex (start/close; never held by handlers) and stateMutex (active runs + every sink call for a run
  inside a handler). Run never holds a mutex during client.Call. ADR 0005 must list both (Q).
- Phase is not in AgentRunRequest → phaseForProfile switch; no profile maps to deploy (fail closed for external writes).
- Go emits run_started, exactly one usage, run_finished, gate_decision. From the host it forwards only assistant_text,
  tool_call, tool_result, error; host usage is read for the budget backstop and dropped; other types become an `error`
  event with code sidecar_event_rejected.
- Stop without a result (cancel, budget backstop, crash, sink failure, upstream): run_finished with session id
  ResumeSessionID or `sidecar-failed-<run id>` so cost is kept (S07 §4.4 precedent; research #2).
- Outcome table: see spec §4.5.
Edge cases: checklist walk → empty/blank ids, unknown profile, duplicate run id, cancelled before start, start failure,
missing capability, crash mid-run, malformed notification, wrong run id, forbidden event type, non-object data, sink failure
in handler / in final emit, gate for unknown run, profile/phase mismatch, tool not in request list, decider nil, capture+allow,
bad wire result (session id, stop reason, negative usage, NaN cost, missing structured output), abort failure, close twice,
use after close, fork blank / same id.
Open questions: Q01 phase field; Q02 num_turns on wire; Q03 interpreter commands; Q04 restart after crash; Q05 06-contracts
signature update; Q06 cost of failed run under placeholder id.
