# Glossary

One meaning per term. If code or a doc uses a term differently, fix one of them.
The `domain-model` skill keeps this file up to date.

| Term | Meaning | Not to be confused with |
|---|---|---|
| **Forge project** | A folder that has a `.forge/` directory with `state.json`. Created by `forge init`. | a Git repo |
| **Phase** | One step of the Forge pipeline: intake → research → design → build → verify → simulate → deploy. | a feature-lifecycle stage |
| **Intent Contract** | `intent.yaml`: what the user wants, signed off by the user. Every success criterion is testable. | the PRD of a Forge *feature* |
| **Workflow Spec** | `spec.yaml`: a typed DAG of nodes, the source of truth for building a workflow. | a feature *spec* (`docs/features/*/specs/`) |
| **Gate** | A point where work stops until a human approves or a check passes. | a guard |
| **Guard** | A service method that enforces one business rule, such as `guardProjectDoesNotExist`. | input validation |
| **Feature** | A unit of work on *this* repo, documented in `docs/features/<NNN>-<slug>/`. | a Forge workflow |
| **Feature spec (Sxx)** | One buildable task of a feature, with requirements, contracts and a test plan. | Workflow Spec |
| **Stage** | One step of the feature lifecycle, owned by one skill (explain, workflow, spec, tdd …). | a Phase |
| **Reference example** | The existing code to copy for a kind of change. Today that is the `project` domain. | — |
| **Tier** | How much review a spec gets: `light`, `standard` or `deep`. | — |
