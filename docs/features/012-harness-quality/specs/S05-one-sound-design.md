# S05 · One sound design, checked before it is built

> Status: draft · Depends on: S01 (target), S03 (clear intent) · Works best with: S02 (building blocks), S04 (template)
> Covers: TypeScript, Python, n8n, CrewAI, LangGraph and Agent SDK
> Part A is the product description. Part B is how to build it.

## Part A: In simple words

### The problem

Forge made three designs. They were almost the same, and you had to choose.

The one it recommended **broke your rule**. You said: "I approve every email." The design said: "approve the first
three, then send automatically." Forge causes this itself: it always asks for one design of that type.

Its own reviewer had reported two serious problems in that design. Forge showed them, but ignored them.

### The fix

**One good design that follows your rules, checked before anything is built.**

### How it works

1. Forge makes one design for your framework, starting from the template (S04).
2. Normal code checks it against a list of rules. The list includes **everything the builder will refuse later**.
3. A reviewer looks for other serious problems.
4. Forge repairs only the wrong part. It does not write the whole design again.
5. You see a short story of the workflow and accept it or change it.

### Example

```
Every hour → read Google News → keep new items → write the email → you approve → send

Framework: LangGraph. The approval pauses the graph until you answer.
Checks: 17 of 17 passed. Your rule "approve every email" is kept.
```

### Problems it now catches early

| Problem in your run | Today | After |
|---|---|---|
| "Approve every email" became "first 3" | Allowed | Refused |
| News step without an address | Allowed | Refused |
| Approval screen with nothing to read | Allowed | Refused |
| Two serious review problems | Ignored | Repaired, or shown to you |
| Step that your framework cannot do | Found at the end | Found here |
| Summary one character too long | Whole design written again | Summary shortened |
| A name the builder refuses, such as `digest` in place of `Digest` | "Check passed", then the build stops | Corrected automatically |

### If something must change later

Today the chat cannot correct a finished design. It can only make a new one, which costs money again, or ask you to edit
a file that Forge tells you never to edit.

**After:** Forge suggests a small change, shows it, and saves it only after your yes:

```
The build needs one small change in the design:
  - on failure: "tell the owner"
  + on failure: go to step "log_failure"
All checks pass with this change. Your rules stay the same. Save it?   yes / no
```

Forge can change only the design this way, not any file. It can never remove your approval or change the recipient.

### What does not change

- Say "show me alternatives" to get more designs.
- The final decision is yours.

---

## Part B: How to implement it

### What the code does now

| Fact | Where |
|---|---|
| 2 or 3 designs are required; the command default is 3 | `design_service.go:34`, `design_service_guards.go:11`, `design_command.go:21` |
| Each letter has a fixed approval style | `variantStyleForLetter`; `balancedStyleLine` and `autonomousStyleLine` at `design_service.go:77` |
| L1 and L2 share one lint check, which only looks for a human node | `internal/services/lintrules/autonomy_gate_rule.go:47` |
| "Review, cost and score never block a pick" is a written decision (D08) | `design_service_guards.go:35`, `recommendedLetter` at `design_service.go:959` |
| Reading an optional field is only a warning | `checkBoundSchema` in `lintrules/bindings_rule.go` |
| A summary over 600 characters rejects the whole proposal | `design_service.go:39` and `:768` |
| `on_fail: route(x)` is checked only for an existing name, and any other text is accepted. The builder accepts only `stop` or a route to the **next** step | `checkNodeOnFailRoute` in `spec_service_guards.go:587`; `unsupportedOnFailReason` in `compile-target/definitions/definitions.go` |
| The design check accepts the schema name `digest`; the builder needs `Digest` | `asciiIdentifierPattern` in `spec_service_guards.go:126`; `typeScriptSchemaNamePattern` in `compile-target/definitions/schemas.go:33` |
| The builder reports only the first wrong name | `buildSchemaOutputs` in the same file |
| The builder's rules run before the first paid step of the build. The waste comes from the new design after it | `Build` in `internal/services/build/build_service.go` |
| Agent SDK limits are checked only when the build starts | `guardBuildRunCanPay` in the same file |
| The chat has no tool to change a saved design | `NewToolbox` in `internal/services/agent/agent_toolbox.go` |
| `FORGE.md` says: use `forge update`, never edit `.forge/` by hand. But users cannot run `forge update` (D1697), and the chat has no such tool | `internal/assets/forgeindex/forge_md_header.md` |

### Step 1: One design, with the user's approval level

- Give the designer only the blocks that are ready for the chosen framework, and the framework page of S01. It cannot
  choose a block it does not see. Run the framework validator before and after this phase.

- Allow 1 to 3 variants; make 1 the default in the pipeline, the agent tool and the internal `forge design` command.
- Replace fixed styles. Every variant gets the approval line of the signed level:

| Level | Line in the prompt |
|---|---|
| L0 | No external write. Save drafts only. |
| L1 | A person approves every external write, every run. Never auto-approve. |
| L2 | A person approves the first `canary_runs` runs. Later runs are automatic and watched. |
| L3 | External writes are automatic, with checks and an off switch. |

- With several variants, vary something else: `simplest`, `cheapest to run`, `most careful with errors`.
- With one variant there is no pick question. The user gets `accept`, `change something` or `show alternatives`.

### Step 2: Make the approval rule checkable

`HumanGate.When` is free text, so no rule can read it. Add:

```go
type HumanGate struct {
	Policy string   `yaml:"policy,omitempty" json:"policy,omitempty"` // every_run | first_runs
	Shows  []string `yaml:"shows,omitempty" json:"shows,omitempty"`   // what the person sees: "compose.out.email"
	// … When, Channel and Timeout stay …
}
```

Go sets `policy` from the signed level when it is missing. Split the lint check: L1 needs `every_run` on every path to
an external write; L2 accepts either. For old specs with only `when`, report a warning at L2 and an error at L1 when
the policy is missing, with the fix in the text.

### Step 3: New checks, each from a real failure

One file per rule in `internal/services/lintrules/`, no I/O, with a fix in every message.

| Rule | Refuses | Failure it would have caught |
|---|---|---|
| L0-10 `concrete_source` | A read step with no address, query or resource in its settings | No feed chosen |
| L0-11 `target_supported` | A block with no version for the chosen framework (S02), or a `target` that differs from the intent (S01) | Agent SDK refusing an approval only during the build |
| L0-12 `approval_payload` | An approval that shows nothing, or a write that sends something not shown | Blank approval |
| L0-13 `failure_route` | A failure route that can never run; a failure step also on the success path | Failed send never logged |
| L0-14 `test_data` | A check without good and bad examples, or with a path nobody creates | Build stopped on `preflight` |
| L0-15 `trigger_output` | A trigger promising fields the runtime does not give | `fetch_news` failed at once |
| L0-16 `truthful_effects` | A step with `effects: none` whose block writes or logs | `log_failure` marked as no effect |
| L0-17 `can_be_built` | Everything the builder of the chosen framework would refuse | Lint passed, then `digest` stopped the build |

**L0-17 must not be a second copy of the builder's rules.** Two lists drift apart, and this is how the `digest` fault
happened. So there is one function per framework, used by both sides:

```go
// CheckSpec returns everything this target cannot build. It writes nothing and starts no program.
CheckSpec(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) []designmodels.SpecValidationProblem
```

- Add it to the `CompileTarget` interface. Move the existing checks of `compile-target/definitions` and
  `compile-target/agent-sdk/guards.go` into it. `Compile` calls the same function first.
- It returns **all** problems, not only the first.
- Lint gets it through an interface in `internal/types`, wired in `app.go`, so the design phase imports no later phase.
- It runs for each design before the user sees it, and again in `lint_spec`.
- If the build still refuses a design that passed, that is a Forge bug. Say so, and do not ask the user to edit the
  design.

"Lint passed" then means "the builder accepts it". It still does not mean "it works". S06 proves that.

Strengthen L0-02: reading an optional field is an **error** when the reader has no default. Let a binding say so:
`send.out.error?`. The runtime then passes `null`. S06 adds the runtime half.

L0-16 must use the block catalogue, not guess from the rule text. Free-text matching would create false alarms.

### Step 4: The reviewer can block, but must be right

The reviewer is sometimes wrong. In the demo run it blocked design A because it thought `claude-haiku-5-5` is not a real
model, though Forge's own price list contains it. A plain "block means stop" would therefore hurt good designs.

1. Move everything code can check out of the rubric and into lint: model names, edges, bindings, rate-limit links.
2. Give the reviewer facts it lacks: the model list, the block catalogue, the framework and its page.
3. Extend each finding with `evidence`: the exact line of the spec. Go drops a finding whose evidence is not in the
   spec.
4. On a `block` finding, run one repair with that finding, then lint and review again.
5. If a block remains, show it. The user may continue with a typed reason, saved as a gate record. Headless runs stop.
6. `recommendedLetter` skips blocked variants and prefers the one with fewer major findings when scores are within
   0.02.

This reverses the older decision D08 named in `design_service_guards.go:35`. Record the change in this feature's
`decisions.md` with the reason above.

### Step 5: Repair small things in Go, larger things by patch

- Too-long summary: cut at a sentence end in Go, keep the full text in the variant file, and continue. Never resend.
- Other text limits: same rule. Structural errors still go back to the model.
- Schema names: Go writes them in one form, such as `digest` to `Digest` and `news_item` to `NewsItem`, and changes every
  reference in the same step. All six frameworks use this form. If two names would become equal, report it and change
  nothing. This needs no model call and no question, because the meaning stays the same. Show it as one line.
- Repairs return a patch, not the whole design:

```json
{"changes": [
  {"op": "set", "node": "watch_send", "field": "in.error", "value": "send_email.out.error?"},
  {"op": "remove_edge", "from": "send_email", "to": "log_failure"}
]}
```

Supported operations: `set`, `remove`, `add_node`, `remove_node`, `add_edge`, `remove_edge`. Go applies all or none,
then runs every check again. Allow two patch rounds. In the demo the rejected proposals were 13,000–16,000 characters
long, and every one was sent again in full.

### Step 6: A safe repair from the chat

The chat agent gets one new tool, `repair_spec`. It is **not** a file editor: it accepts only the operations of step 5
and a reason. There is no path in its input, so it cannot touch another file.

1. Refuse while a live version uses this design, with the existing `GuardNoActiveDeployment`.
2. Apply the changes to a copy. Run all checks, with L0-17. If one fails, save nothing and return the problems. Two tries
   per turn.
3. Compare with the signed intent. Refuse a change of framework, recipient, schedule, approval or spending limit. These
   need a new signature, and the framework needs the manual change of S01.
4. Show the difference with the existing spec diff service, and ask for a yes. Without a person, stop and print the
   suggestion.
5. Keep the old design in `.forge/design/previous/<hash>.yaml`. Then run the design phase again without a model:
   `StartPhase`, save, record a gate `spec_repaired` with reason and both hashes, `CompletePhase`. `StartPhase` already
   marks the later phases as out of date.
6. Build again. Keep the code of steps whose part of the design and tests did not change.

This tool also carries the `spec` repairs of S07. The model suggests, the user decides.

**One instruction everywhere.** Change these together, so the user never gets two opposite answers:

| Text | New content |
|---|---|
| `FORGE.md` template | "Ask for changes in the chat. Edit by hand only `framework` in `.forge/config.json` and your keys in `.env`." Remove `forge update` |
| Agent system prompt | A build problem in the design: use `repair_spec`. Never tell the user to edit `spec.yaml`. Never start a new design for a small error |
| Tool texts of `run_design`, `lint_spec`, `run_build` | Name `repair_spec` as the way to fix a small problem |
| `compile_spec_unsupported` | Says what is wrong, the suggested value, and "say *fix it* in the chat" |

If a user edits `spec.yaml` anyway, the next stage sees another hash than the last gate. It shows the difference, runs the
same checks and asks once. It neither ignores the change nor throws it away.

### Step 7: A smaller prompt for smaller models

Today the architect gets the full spec schema, every fact, the reference and all gaps. Instead:

1. First call: choose blocks and order from a short list. No schemas.
2. Go expands the choice into a spec skeleton with the correct schemas and bindings from the block catalogue.
3. Second call: fill the open settings and rules only.

The design has the same form for all frameworks. Only a few hints differ:

| Framework | Extra hint for the designer |
|---|---|
| typescript, python | None |
| crewai | Each AI step needs a role and a goal. Join AI steps only when no check or approval lies between them |
| langgraph | Show each branch and each failure route as an edge |
| n8n | Use a native block before custom code |
| agent-sdk | Agents read and write text. The fixed flow sends and asks for approval |

The task card, the short plan and the requirement check of S09 apply to both calls.

Send only facts whose `decides` value names a chosen node. When a template matched (S04), skip the first call and ask
only for the differences.

### Tests

- L1 intent with a "first 3 runs" gate fails lint. L2 with the same gate passes.
- The demo spec fails with L0-10, L0-12, L0-13, L0-14 and L0-15. Keep it as a regression file, with the personal email
  address replaced.
- The demo intent gives a valid design in each of the six frameworks, with the same blocks.
- A block marked "not yet" for CrewAI is refused for CrewAI and accepted for n8n.
- A 700-character summary makes no second model call.
- A patch that breaks the spec leaves the old spec unchanged.
- A finding with invented evidence is dropped.
- For each of the six targets: every spec that `CheckSpec` accepts also compiles. Run it with all example designs.
- `digest`, used by three steps, becomes `Digest` everywhere without a model call. `digest` together with `Digest` is
  reported.
- Three wrong parts give three problems at once.
- `on_fail: "tell the owner"` fails lint, not the build.
- `repair_spec` refuses to remove the approval, to change the recipient and to accept a path. "No" changes no file.
- After a repair of one step, the code of the other steps is the same file as before.
- A text test finds no `forge update` and no "edit spec.yaml" in `FORGE.md`, the system prompt and the tool texts.
- A blocked design is never recommended, and an override is recorded with its reason.

### Done when

- [ ] The demo request gives one design that passes lint with at most one patch round.
- [ ] No design can be weaker than the signed approval level.
- [ ] Every rule above has one failing and one passing example.
- [ ] No design that passed lint is refused by the builder.
- [ ] A small design error is repaired with one yes and without a new design.

### Order, risk and decisions

Ship step 1 first: it is small and fixes the broken approval promise. Then L0-17 with the name correction, then 2 and
the rest of 3, then 5, 6, 4
and 7.

- **Risk:** stricter rules could reject old saved specs. Apply new rules as errors only to specs with a `target` field,
  and as warnings to older ones.
- **Open question for you:** may a user override a remaining block? Suggested answer: yes when interactive, never in
  headless runs, and never for the approval rule.
