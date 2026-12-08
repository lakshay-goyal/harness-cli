# Gap brief for wave 12 follow-up specs (S74–S85), 2026-12-09

Read this **in addition to** `WRITER-BRIEF.md` (all its rules apply). These specs close PRD statements a coverage
audit found uncovered (decisions.md D27). Rules for this wave (D28):

- You may change files an earlier spec wrote **only** if your Owns cell in `08-workflow.md` lists them. Read the
  earlier spec's §4 for the current signatures and keep them compatible; extend, never rename.
- Earlier tests change only where your new requirement changes the expected value. Never weaken or delete one.
- Deploy-side behaviour is a **decorator** around `services.DeployService` (copy S65's
  `NewClaimCheckedDeployService(inner, recheck)` shape, `specs/S65-research-staleness.md:252`). Never edit S51 files.
- Wiring is S85's job (wave 13). Say in your §8 exactly what S85 must build and register, including decorator order.
- e2e rows go at the end of §7 with level `e2e (handed to wire-wave-12)`.
- PRD line numbers below are in `00-prd.md`.

---

## S74 · north-star-metric (REQ-C15) · standard
- PRD: :51 "Verified-and-kept rate: the share of generated workflows that pass verification, get deployed, and are
  still running after 14 days with outputs the user accepted"; :840 §16 north star; :857 M4 exit "north-star metric tracked".
- Per workflow (one project folder): kept = latest verify report verdict passes (S21) AND a deployment is live
  (S51 `deploy/deployment.json`) AND it was deployed ≥ 14 days ago by the injected clock AND it still runs
  (recent successful runs from S51's run index; define "still running" with a sourced rule or an open question)
  AND the user accepted outputs (S49 acceptance labels / gate). Each condition reports its own reason.
- Aggregate: `forge metrics north-star [<project-dir>…]` over several folders → rate = kept ÷ eligible, with the
  list of not-kept reasons. Unknown inputs are never counted as kept (fail closed, like S21).
- Read-only: never writes into the projects it measures.

## S75 · bench-ablations (REQ-C16) · deep
- PRD :705 "Ablations answer whether research and verification pay for themselves. For example, run ForgeBench
  without the research phase, or with L1 only, and compare."
- A closed list of named ablations (at least `no-research` and `l1-only`). Applied to the candidate arm of
  `forge bench ab` (S70) → passed by the bench runner (S67) to the child `forge exec` (S72) → honoured by the
  pipeline (S69 `pipeline_steps`) and the verify ladder request (S54 `VerifyRequest`, via the pipeline only).
- The ablation is recorded in the A/B result and every scorecard so an ablated run can never be shipped as a
  normal candidate (the ship rule must refuse or label it; pick one with a source or ask in §9).
- Unknown ablation → exit 2 before any run. Gates and safety checks (use policy, tool gate, L0) are never ablated.

## S76 · bench-production-contribution (REQ-C17, REQ-SAFE09) · deep
- PRD :706 "Production feedback: real-world failures, anonymized and with consent, become new ForgeBench tasks";
  :815 "ForgeBench tasks taken from production are anonymized and require opt-in".
- Input: a failed production run (S51 run records) and its regression fixture (S55 `regression_fixture` repo).
- Output: a **draft** task folder in S59's format (task.yaml, persona.yaml, reference_spec.yaml, oracle rules) under
  a contributions folder for a human to review. Never into `internal/assets/bench`, never sent anywhere.
- Consent: an explicit flag/answer every time; without it nothing is read or written (exit and message).
- Anonymizer: S13 redaction for secrets, plus personal data (emails, phone numbers, names from intent inputs,
  URLs with tokens). State the rule list; untrusted text stays data. The draft must pass S59's task checks.

## S77 · live-read-probe (REQ-C18) · deep
- PRD :614 "Live read probe (optional, with the user's credentials): read-only calls only, to confirm auth and
  scopes before deploy"; :535 §8.2 "Connector version bump | L1 contract tests … · live read probe".
- Hooks already named: S52 `ExtraCheckLiveReadProbe = "live_read_probe"` for `connector_change`
  (`specs/S52-spec-diff-impact.md:187,252`); S39 says the probe is deploy-time (`specs/S39-node-test-generation.md:365`);
  S63's update flow does not run it today (it runs regression_tests, shadow_run, canary).
- Build: a probe mode of the compiled TS project that runs only `effects: read` nodes with real credentials
  (secret refs, S13) and refuses **every** write in the effect gate (S27) — a write attempt fails the probe, fail
  closed. `forge probe` command; `forge deploy --probe` through a decorator `NewProbeCheckedDeployService`;
  S63 `update_service` runs the probe when the reverify plan lists `live_read_probe`.
- Results are recorded (per node: ok / auth_failed / scope_missing / error) and redacted. No probe without the
  user asking (deploy flag) or the plan requiring it.

## S78 · spec-diagram (REQ-C19) · standard
- PRD :353 design phase "Out: spec.yaml + variants + diagram + cost projection"; :85 "The spec is text; a diagram is
  rendered for review only". S38 left it out (`specs/S38-design-variants.md:661`).
- Deterministic Mermaid flowchart from a spec (nodes with kind and effects, edges, trigger, human gates marked):
  `forge diagram [--variant a|b|c] [--out file]`, and a diagram section in the HTML report (S50).
- Escape every label (spec text is user data; HTML report must stay safe). Golden tests. Never feeds back into the spec.

## S79 · acceptance-labels-eval-cases (REQ-C20) · deep
- PRD :639 "The user's thumbs-up or thumbs-down with a reason becomes labeled data, which calibrates the judge and
  extends the eval set"; :441 "those ratings become new golden examples".
- S49 D11/Q01 (`specs/S49-acceptance-sample.md:63,355-359,369`): labels were not turned into eval cases because
  **no file records a node's input**. S49 §8 proposes the mapping (`id acceptance-<run>-<sample>`, `source
  user_example`, golden/boundary, expectation text). This spec must first make the simulation record each
  node's input (sim mode only; TS tracing/sim files and S44's simulation model/reader are in your Owns), then map
  labels → S40 eval cases, idempotently, never duplicating, keeping held-out cases away from the builder (§10.5).
- Inputs may contain personal data: they stay local in the forge folder, redacted for secrets (S13).

## S80 · data-handling-disclosure (REQ-SAFE08) · standard
- PRD :812–814 §14 Data handling: "The user's data … stays local unless a target requires otherwise, and Forge says
  so at design time. LLM nodes declare which fields leave the machine."
- S23 L0-09 already requires `data_egress` declarations (`specs/S23-lint-policy-rules.md:10,55`). Missing piece: the
  user is told. Build a data-handling summary per variant (which node sends which fields to which destination:
  model provider, connector, target) and show it at `forge design` / `forge design pick`, stored with the picked
  variant. A node with no declaration is shown as "undeclared" and blocks the pick (fail closed) or warns — choose
  with a source or ask in §9.

## S81 · post-run-monitors (REQ-C21) · standard
- PRD :464 "Monitors watch success rate, latency, LLM cost against budget, judge score drift on sampled outputs,
  and auth expiry"; :196 intent `failure_policy: { notify: email, on: [auth_error, 3_consecutive_failures] }`.
- S55 left "Scheduling `forge monitor` after each run" open (`specs/S55-monitors-regressions.md:446`).
- Decorator `NewMonitoredDeployService(inner, …)` around `StartRun`: after a production run finishes, run S55
  `CheckMonitors` and apply the intent's `failure_policy`. A monitor or notify error is logged and never changes
  the run's own outcome.
- Notification: Forge must not make a live external write on its own (05-architecture §8). Safe default: append to a
  local notifications file and print on `forge runs`/`forge monitor`; sending email needs a declared connector and
  is an open question unless a source settles it.

## S82 · recipe-library-expansion (REQ-C22) · standard
- PRD :857 M4 "recipe library (10 recipes)". S14 ships exactly three (`specs/S14-recipe-library.md:38` R20).
- Add seven recipes in S14's exact format and content rules (§4.3) with the depth of S14 §4.5. Candidates with PRD
  sources: §5.2 names cold-email, x-posting, job-boards, gmail, sheets; §11.1 names outreach email, social posting,
  job search, invoicing, lead enrichment, reporting, support triage. Pick seven, cite each.
- Platform limits: never state numbers the PRD does not give; mark them "re-verify at run time" (S14 D18).
- Update S14's count test(s) to ten; each recipe matches its own sample request and no other recipe's.

## S83 · forgebench-seed-expansion (REQ-C23) · standard
- PRD :856 M3 "ForgeBench v0 (20 tasks, personas)"; :669 categories and "easy to hard, including under-specified and
  partly infeasible requests"; :670 personas with hidden requirements. S59 ships five (`specs/S59-forgebench-tasks-personas.md:23,37`).
- Add fifteen tasks in S59's exact format: every task has persona with hidden requirements, must-catch gaps, a
  reference spec passing S05 `CheckSpec`, oracle rules S44 can parse, and the persona `gates:` block (D25).
- Cover all seven §11.1 categories, a difficulty spread, at least two under-specified and two partly infeasible
  tasks. A table per task in the spec is enough; the builder writes the YAML from it.
- Update S59's seed count tests to twenty.

## S84 · lint-test-index (REQ-F05) · standard
- PRD :604 §10.1 "Every success criterion maps to at least one node and one test".
- S12 R08 sets `LintInput.TestIndex` empty forever (`specs/S12-lint-engine-graph-rules.md:29,97,396`); S23 L0-07
  then checks only that a covering node has a verify block (`specs/S23-lint-policy-rules.md:34,54,331`); S47 left
  filling it open (`specs/S47-l4-traceability.md:303`).
- After build, fill `TestIndex` (SC id → test ids) from what build/test generation really produced (S39 generated
  test files, S46 build result, S47 traceability). Before build it stays empty (design-time behaviour unchanged).
  A missing or unreadable source must not silently pass: decide with a source or ask in §9.

## S85 · wire-wave-12 (REQ-X03) · light
- Copy S73/S71's shape. Build and register everything S74–S84 hand over in their §8, chain the DeployService
  decorators (S65 claim check, S77 probe, S81 monitors) in a stated order with a reason, add
  `tests/e2e/wave_12_e2e_test.go` with every e2e row the wave-12 specs handed over, update the feature README and
  features index. Read only the §8 and §4 of S74–S84.
