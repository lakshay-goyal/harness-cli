# Decisions · 010

- **D1 One Markdown file per kind, not one file per fact.** The person asked for bullets with short descriptions
  loaded into every session. One `facts.md` / `procedures.md` per scope is that block, is easy to edit by hand,
  and needs no separate index file to keep in sync (the LangMem "profile" style rather than a "collection").
- **D2 Episodes are written by Forge, not by the model.** One deterministic line per turn costs no tokens and
  never forgets to run. Semantic and procedural memory are written by the model with `remember` (hot path).
- **D3 Global scope holds only the person's facts and procedures; episodes are project-only.** What happened in
  a project rarely matters in another one, and a global episode log would grow without bound.
- **D4 Clear tool results before summarizing.** Clearing is the lightest step and loses nothing the model cannot
  fetch again. Summarizing needs a model call and loses detail, so it runs only when clearing is not enough.
- **D5 Memory never stops a session.** Read failures are logged and shown as "(could not be read)"; write
  failures of episodes are logged. Only an explicit `remember` reports its error to the model.
- **D6 Secrets are refused at write time** with the shared secret scanner, on top of the prompt rule.
- **D7 The end-of-session reflection proposes changes and the person approves them** (default
  `FORGE_AGENT_REFLECTION=ask`). Memory is written in two ways. The hot path is the model calling `remember`
  during a turn. The background path is one reflection when the session ends, as in LangMem and the "sleep-time"
  agents of Letta. The background path writes from a whole conversation that can quote tool output and file text,
  so a person checks it before it shapes every later session. The approval reuses the `shared.Prompter` question
  panel (no new UI). "Save all" is one key press, which keeps leaving fast. Changes memory would refuse are filtered
  before the question, so a secret is never shown. `auto` keeps the earlier no-questions behaviour for people who
  want it. (First built without approval, then changed at the person's request.)
- **D8 Reflection runs inside the screen before it quits, not after Bubble Tea stops.** On the screen, the spinner
  and Esc-to-skip work the same way they do for a turn, and `/clear` reuses the same path. Printing after the
  program stopped would need a second output path with its own timeout.
- **D9 Reflection is skipped when nothing new was said.** `Session.TurnCount` and `ReflectedTurnCount` make leaving
  right after `/memory reflect`, or opening and closing Forge, cost no model call.
- **D10 Refusal lines never repeat what the model proposed.** A refused change may be refused because it holds
  a secret, in its name as well as its description. So the line names only the action, scope and kind, and the
  screen drops control characters from every notice. Memory names and descriptions refuse control characters at
  validation, so an accepted change shown for approval is plain text too.
- **D11 Lossless steps always run before lossy ones.** Tidying, deduplicating and moving results to files lose
  nothing, because the agent can read a moved result again. Only what they cannot handle is cleared, and only a
  context still too full afterwards is summarized. Moving results to files follows the "file system as context"
  pattern (Manus, Anthropic context editing with a memory store). Clearing is only the fallback, for results that
  must not be written to disk (they look like they hold a secret) or that could not be written.
- **D12 `/compact` keeps a small tail (10% of the window) and the latest request.** The person asked to shrink the
  conversation, so the summary takes in more than the automatic one does (which keeps 30%). Keeping the newest
  messages word for word keeps the thread of what was just said.
