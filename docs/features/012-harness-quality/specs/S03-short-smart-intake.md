# S03 · Ask fewer, better questions

> Status: draft · Depends on: nothing (uses the target field of S01 when present) · Needed by: S04, S05
> Covers: TypeScript, Python, n8n, CrewAI, LangGraph and Agent SDK
> Part A is the product description. Part B is how to build it.

## Part A: In simple words

### The problem

Forge asked you 10 questions and still missed the most important one: **which news?** You answered "news feed." and
Forge accepted it. So the workflow had nothing to read.

It also asked things it could find out itself, such as your time zone. And it added a rule you never gave: "at most 2
outbound actions per run". That rule then changed the design.

### The fix

Ask **fewer questions, but the right ones**. Show everything else as a list you can correct.

### How it works

1. Forge reads your request and notes what is clear.
2. It asks only what it cannot know and what changes the result.
3. If an answer is too vague, it asks once more and gives choices.
4. If two wishes do not fit together, it asks which one you mean.
5. It shows its assumptions in one list.
6. Each rule is marked **You said** or **Forge suggests**. Suggestions count only if you accept them.

### Example

```
You:    news feed.
Forge:  Which source?
        1) Google News search for "AI agents"
        2) a feed address you give me
        3) suggest three feeds

Forge:  You asked for "every hour" and "news from the past year".
        One look back over the year, or only new items each hour?

Forge:  I will assume: your computer's time zone, Gmail, failures go to the log. Change any?
```

### Before and after

| | Today | After |
|---|---|---|
| Questions for a simple request | 10 | 3 to 5 |
| "news feed." | Accepted | One more question |
| Time zone, accounts | Asked | Shown in the list |
| Rules invented by Forge | Mixed with yours | Marked, and not used without your yes |
| Framework | Taken from login | The same. It is never asked here (S01) |

### Extra questions for your framework

Only if needed: for n8n, "your own server or n8n Cloud?". For the others, "may I install the needed packages in this
project folder?".

### What does not change

- You still sign the final version.
- Your saved answers still work.

---

## Part B: How to implement it

### What the code does now

| Fact | Where |
|---|---|
| Up to 16 questions in 3 rounds | `maxIntakeQuestions`, `maxInterviewRounds` in `internal/services/intake/intake_service.go:31` |
| Framework, autonomy, irreversible actions and accounts can never be read from the request | `intakeNeverPrefilledSlots`, `intake_service_guards.go:41` |
| Values read from the request are asked again as a confirmation | `unconfirmedPrefills` in `intake_service.go` |
| An answer only needs to be present, not useful | no check exists |
| Criteria are drafted with no proof of origin | `intakeRulesDraftCriteria`, `intake_service.go:61` |
| `SuccessCriterion` has no origin field | `internal/models/intakemodels/intent_contract.go` |

**Correction to the gap report.** The report treats the 10 questions as poor judgement by the model. Most of them are
fixed by the Go rules above, so a better prompt would not remove them.

### Step 1: Decide ask, assume or skip in Go

Extend each slot in `internal/assets/intent_slots.yaml`:

```yaml
- id: owner_timezone
  ask: never            # always | when_unclear | never
  derive: machine_zone  # a named Go function; blank means none
- id: accounts
  ask: when_unclear
  derive: from_goal
- id: inputs
  ask: when_unclear
  specific: source      # the answer must pass this named check
```

| Slot | ask | Where the value comes from |
|---|---|---|
| autonomy | always | the user |
| framework | never | `framework` in `config.json`, chosen at login (S01) |
| schedule | when_unclear | the request |
| inputs (source) | when_unclear | the request, if specific |
| hosting (new) | when_unclear | n8n: own server or Cloud, from `config.json`. All others: this computer, shown as an assumption |
| install packages (new) | when_unclear | asked once per project when the framework needs packages (S01) |
| processing (new: list or AI summary) | when_unclear | the request |
| accounts, outputs, constraints | when_unclear | the request |
| irreversible_actions | never | default: treat every send, payment and deletion as undoable only by a person |
| owner_timezone | never | this computer |
| budget, failure_notify | never | defaults, shown for editing |

`ask: never` means "show it as an assumption". Autonomy stays `always` because it is a safety choice. Remove the
confirmation round and replace it with the assumption list in step 4.

Set the question budget to 5. If a must-have slot is still open after 5, ask it anyway and log a warning. A missing
must-have is worse than a sixth question.

### Step 2: Check that an answer is specific

Add one small guard per check to `internal/services/intake/intake_service_guards.go`:

- `source` passes when the answer has a URL, a feed, a search phrase, or a named system plus what to read in it. It
  fails for generic words alone, such as "news feed", "the internet" or "my data".
- `recipient` passes for an email address, a channel, or a resolvable "me".
- `schedule` passes when it parses with `internal/cron`.

On failure, ask one follow-up with 2 to 4 options. The model may write the options; Go checks their number and length,
and checks every URL's form. Feed addresses offered as options must come from the recipe or template list, or be marked
"not checked yet", so a small model cannot invent a feed. If the follow-up is also vague, save the slot as unresolved.
**Signing is refused while a must-have source is unresolved.**

### Step 3: Check for contradictions

Add one pure guard per conflict to `intake_service_guards.go`, each returning a plain question or nothing. Start with
four:

1. A window much longer than the interval, such as 365 days with an hourly run. Ask: catch-up or updates?
2. Autonomy against wording, such as L1 together with "automatically, no approval".
3. A recipient outside an "only me" constraint.
4. Approval of every run when the user is the only recipient. Say what it costs: "168 approvals per week, and two emails
   per digest". Offer to send directly. Keep the stricter choice unless the user changes it. The two emails apply to n8n;
   in the other frameworks the approval is asked in Forge.

Some requests do not fit every framework. Check them here, against the block table of S02, before research is paid for:

| Framework | Say it during intake when |
|---|---|
| all except n8n | The request needs a web address that waits for events, or must run while this computer is off |
| CrewAI, Agent SDK | No step needs AI, so the framework would do nothing |
| CrewAI, LangGraph | No fitting Python version is installed |
| n8n | The user has no n8n |

Add a rule only when a real run shows the need. The list must stay readable.

### Step 4: One screen of assumptions

Show all assumed values in one question of the existing type: `looks right` or `change <name>`. Record them as today in
`Assumptions` with `assumed: true`. Show research gaps the same way. Today 12 gaps are adopted with a single yes; list
them with their effect and let the user refuse one by number.

### Step 5: Tie every criterion to the user's words

```go
type SuccessCriterion struct {
	// … existing fields …
	Origin   string `yaml:"origin,omitempty" json:"origin,omitempty"`     // user | forge
	Evidence string `yaml:"evidence,omitempty" json:"evidence,omitempty"` // exact words from the request or an answer
}
```

- The model must return `evidence` for each criterion. Go checks that the text really occurs in the request or an
  answer (case and spaces ignored). If it does not, `origin` becomes `forge`.
- `forge` criteria are shown separately and are dropped unless the user accepts them. In `--answers` runs they are kept
  as notes and never block.
- Evidence proves the topic, not the number. Add a second rule: a number in the criterion must also occur in the
  evidence, or be derivable from the schedule. Otherwise `origin` is `forge`. This catches "at most 2 actions".

### Prompt for small models

Split the drafting call in two short calls: first "list what the user asked for, with exact quotes", then "write one
check for each". Give one good and one bad example in each. Small models follow examples better than rules.

### Tests

- Golden test with the demo request: at most 5 questions; source, window and autonomy are asked; time zone and
  irreversible actions are not.
- "news feed." triggers exactly one follow-up. A second vague answer blocks signing.
- "at most 2 outbound actions" with no matching words is marked `forge` and does not enter the signed contract.
- A request that names another framework than the login choice gets no extra question.
- The signed `target.framework` always equals the login choice.
- Old `intent.yaml` files without the new fields load with the same hash.
- Saved answers and `config.json` still prevent repeat questions.

### Done when

- [ ] The 10 bench requests of S08 average at most 5 questions.
- [ ] No signed contract has an unresolved source.
- [ ] Every criterion is marked as the user's or Forge's.

### Order, risk and decisions

Build steps 1 and 4 together, then 2, 5 and 3.

- **Risk:** a wrong assumption goes unseen. The assumption screen is required in interactive mode, and the final report
  repeats it.
- **Open question for you:** may Forge assume Gmail when you write only a Gmail address? Suggested answer: yes, shown as
  an assumption.
