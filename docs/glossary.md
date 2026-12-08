# Glossary

One meaning per term. If code or a doc uses a term differently, fix one of them.
The `domain-model` skill keeps this file up to date.

| Term | Meaning | Not to be confused with |
|---|---|---|
| **Forge project** | A folder that has a `.forge/` directory with `state.json`. Created by `forge init`. | a Git repo |
| **Phase** | intake → research → design → build → verify → simulate → deploy → monitor. Status is pending, running, passed, blocked or stale. | a Stage |
| **Intent Contract** | `intent.yaml`: what the user wants, signed off by the user. Every success criterion is testable. | the PRD of a Forge *feature* |
| **Workflow Spec** | `spec.yaml`: a typed DAG of nodes, the source of truth for building a workflow. | a feature *spec* (`docs/features/*/specs/`) |
| **Gate** | A point where work stops until a human approves or a check passes. Named gates: `intent_signed`, `gaps_acknowledged`, `variant_picked`, `build_compiled`, `verify_thresholds`, `simulation_accepted`, `canary_slo`. | Guard; Tool-call gate; Effect gate |
| **Guard** | A service method that enforces one business rule, such as `guardProjectDoesNotExist`. | input validation |
| **Feature** | A unit of work on *this* repo, documented in `docs/features/<NNN>-<slug>/`. | a Forge workflow |
| **Feature spec (Sxx)** | One buildable task of a feature, with requirements, contracts and a test plan. | Workflow Spec |
| **Stage** | One step of the feature lifecycle, owned by one skill (explain, workflow, spec, tdd …). | a Phase |
| **Reference example** | The existing code to copy for a kind of change. Today that is the `project` domain. | — |
| **Tier** | How much review a spec gets: `light`, `standard` or `deep`. | — |
| **Stale** | A phase that passed before an earlier phase was re-run. It must run again. | blocked |
| **Success criterion** | `SC1…` in the Intent Contract; a testable statement checked by a named check type. | a lint rule |
| **Claim** | `C1…` in `research/claims.jsonl`: one cited fact with its source quote. Only verified claims shape the reference workflow. | an assumption |
| **Reference workflow** | `research/reference.json`: the good-practice version of the process built from verified claims. | Workflow Spec |
| **Gap** | `G1…` in `research/gaps.json`: a difference between the reference workflow and the request. The user adopts, rejects or defers it. | a lint finding |
| **Variant** | One of 2–3 alternative Workflow Specs `a`, `b`, `c` under `variants/<id>/`, each from a forked session. | an A/B comparison of Forge binaries |
| **Autonomy level** | `L0` draft only · `L1` approve each send · `L2` approve the first N runs · `L3` automatic with monitors. Set in the Intent Contract. | Ladder layer; lint rule id |
| **Ladder layer** | One of the verification layers `L0` spec lint · `L1` node contract tests and LLM-node evals · `L2` edge/integration · `L3` simulation · `L4` intent conformance · `L5` production canary. | Autonomy level |
| **Lint rule** | One L0 check with id `L0-01…`, one file in `internal/services/lintrules/`. | Ladder layer L0 |
| **Traceability matrix** | `traceability.json`: every success criterion mapped to nodes and tests. | a test manifest |
| **Canary** | The first N production runs, at the contract's canary autonomy level, watched by monitors before the `canary_slo` gate. | Simulation |
| **Simulation** | A full run on a virtual clock where every `external_write` goes to the ledger. | Canary |
| **Ledger** | `sim/<run-id>/ledger.jsonl`: the writes a simulated run would have made, recorded instead of sent. | the audit log |
| **Effect gate** | Runtime code (`effect_gate.ts`) in front of every external write: live sends, simulate records to the ledger. | Tool-call gate |
| **Tool-call gate** | The Go service that allows or denies each agent tool call (`gate.decide_tool_call`). It fails closed. | Effect gate |
| **Fail closed** | Unknown, error or timeout counts as deny or not-passed, never as pass. | — |
| **Agent profile** | Tools, write allowlist, read denylist, mode and budget for one agent role (builder, judge …). | a recipe |
| **Recipe** | A versioned markdown package per domain or connector with checklists, known limits and fixtures. | Agent profile |
| **Sidecar** | A child process (`sidecars/typescript` or `sidecars/python`) that runs the agent core and speaks the sidecar protocol. | an adapter |
| **Capability** | A protocol method a sidecar announces in `sidecar.hello`, such as `agent.run` or `text.extract`. | a tool |
| **Adapter** | A Go interface in `internal/adapters` for something outside the process, with its implementations. | a sidecar |
| **Judge** | A model that grades output against a rubric, run by `JudgeAdapter` apart from builders. `fell_back: true` marks the Claude fallback. | the builder |
| **Wire-wave spec** | `wire-wave-N`, in wave N+1: the only spec that edits `app.go` and `root_command.go`, and adds wave N's e2e tests. | a feature spec |
| **Wave** | A set of specs built at the same time in separate worktrees; no shared files. | a Phase |
