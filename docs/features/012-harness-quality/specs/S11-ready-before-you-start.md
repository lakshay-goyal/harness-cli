# S11 · Everything is ready before you start

> Status: draft · Depends on: nothing · Works best with: S01 (the right Python)
> Covers: TypeScript, Python, n8n, CrewAI, LangGraph and Agent SDK
> Part A is the product description. Part B is how to build it.

## Part A: In simple words

### The problem

Someone typed a request for a news email. Forge answered:

```
the typescript sidecar does not support agent.run
```

Nothing was wrong with the request. **One package was not installed on the computer.** Three things made this bad:

1. Forge noticed it only **after** the request was sent.
2. The message does not say what is missing or what to do.
3. The quick start in the README does not mention this installation.

The same error will appear in this copy of the repo: the package is not installed here either.

### The fix

**Forge checks your computer first. If something is missing, it tells you the exact command before you type a request.**

### How it works

1. You run `forge login` or open `forge`.
2. Forge checks a short list. This uses no AI model and costs nothing.
3. Everything is fine: you see one short line and can start.
4. Something is missing: you see what, why, and how to fix it. Forge can also install it after you say yes.

### Example

```
Checking your setup
  OpenRouter key ........ ok
  Node 26.8 ............. ok (22.18 or newer is needed)
  Forge's AI helper ..... MISSING: its package is not installed

Fix it with:   cd /path/to/harness-cli/sidecars/typescript && npm ci
Or shall I do this now?   yes / no
```

### What must be installed

Forge itself is written in Go. But its AI helper is a small Node program, so **Go alone is not enough**.

| You choose | Today | After S01 |
|---|---|---|
| TypeScript, Agent SDK | Node | Node |
| Python, CrewAI, LangGraph | Node **and** Python | Node for Forge's helper, Python for your workflow |
| n8n | Node | Node for Forge's helper, n8n to run the workflow |

Today, choosing Python does not remove Node, for two reasons: the AI helper runs on Node, and Forge first builds a
TypeScript version of every workflow. S01 removes the second reason.

### Two kinds of keys

| Key | What it is for | Where it is saved | When Forge asks |
|---|---|---|---|
| OpenRouter key | Forge's own AI work, **and** the AI steps in your finished workflow | `.forge/credentials.json`; in n8n, its own credential store | `forge login` |
| Keys of your services, such as email | Only your finished workflow | `.env` in your project; in n8n, its own credential store | After the build, before the tests |

Forge never asks for a key in the chat. It says which of the two kinds it needs and why.

### What does not change

- You can still change Forge's AI helper to the Python version with a setting.
- Forge changes nothing on your computer without a yes.

---

## Part B: How to implement it

### What the code does now

| Fact | Where |
|---|---|
| The helper starts only at the first AI call, by design | `NewLazySidecarCoreAdapter` in `internal/adapters/core_adapter_factory.go` |
| Without its SDK the helper still starts, but announces no abilities | `loadAgentSdk` in `sidecars/typescript/src/sdk_loader.ts` |
| Forge then refuses with a technical text | `guardRequiredCapabilities` in `sidecar_core_adapter_guards.go:108`; `ErrCapabilityNotSupported` in `sidecar_errors.go` |
| The helper knows the reason, but writes it only to its log. Forge keeps that log at debug level, so the user never sees it | `internal/sidecar/stderr_writer.go` |
| The hello answer has no field for a reason, and forbids extra fields | `sidecars/protocol/schemas/sidecar.hello.result.schema.json` |
| The chat checks only the saved key at the start | `IsLoggedIn` in `internal/cli/agentcommands/session_keys.go` |
| Node is needed for every framework | `Build` always compiles TypeScript; `GuardNodeVersion` in `compile-target/compile_service_guards.go` |
| The quick start goes from `make build` to `forge login` | `README.md` of the repo |
| AI steps of finished workflows read the key from `forge login` | `internal/assets/typescript/runtime/openrouter.ts`, `internal/assets/python/project/common/forge_runtime/llm_client.py` |

Checked on 17 Dec 2026 in this repo: the helper answers hello with `"capabilities":[]` in about 0.3 seconds. So the check
is fast enough to run at every start.

### Step 1: The helper says why

Add an optional field to the hello answer. Update the schema, the Go client, both sidecars and the conformance cases
together:

```json
{"protocol_version": 1, "language": "typescript", "sdk_version": "", "capabilities": [],
 "unavailable": {"code": "sdk_not_installed"}}
```

Allowed codes: `sdk_not_installed`, `sdk_incomplete`. Use codes, not free text, so that no local path or error text of a
package goes into messages. A missing field means "reason unknown", so an older helper still works.

### Step 2: One setup check

Add `SetupCheckService` in `internal/services/shared/setup_check_service.go`. It returns a list and never stops at the
first problem:

```go
// SetupCheckItem is one thing that must be ready before Forge accepts a request.
type SetupCheckItem struct {
	Name   string `json:"name"`   // openrouter_key | helper_folder | node | helper_sdk | product_runtime
	Status string `json:"status"` // ok | missing | wrong_version | not_needed | unknown
	Found  string `json:"found"`
	Needed string `json:"needed"`
	Fix    string `json:"fix"` // one command, or one sentence
}
```

| Item | How to check | Needed for |
|---|---|---|
| `openrouter_key` | The saved key exists. `forge login` already tests it with OpenRouter | All |
| `helper_folder` | `SidecarEntryPathFor` exists | All |
| `node` | `node --version`, with the existing `GuardNodeVersion` | The TypeScript helper; every build until S01 is done |
| `helper_sdk` | Start the helper, read hello, stop it. Compare `sdk_version` with the pinned version | All |
| `product_runtime` | `FindPythonFor` (S01) for the three Python frameworks; Node for TypeScript and Agent SDK | The chosen framework |

- Start the helper for this check **without** the OpenRouter key. It calls no model.
- With `FORGE_CORE=sidecar-py`, check Python 3.11 and that helper's own `.venv`. The fix is the setup command from
  `sidecars/python/README.md`. With `scripted`, skip the helper items.
- For n8n, `product_runtime` is `not_needed`. The address of the n8n server is asked during intake (S03).
- Keys of other services are not part of this list. They are unknown before the design, and `check_secrets` handles them.

### Step 3: Run it at the right moments

| Place | Behaviour |
|---|---|
| End of `forge login` | Show the list. The login stays saved, also when something is missing |
| Start of `forge` | Run it before the first request is accepted. One line if all is ok, the full list if not |
| `forge -p` | Run it first. If something is missing: print the list, exit 9, call no model |
| `/setup` in the chat (new) | Run it again after a repair, without a restart |
| First AI call | Keep the old guard as a safety net, with the new text |

While something required is missing, the chat still opens and `/login`, `/setup` and `/help` work. A request gets the list
again, not an error from the helper.

### Step 4: Offer the repair

For `helper_sdk`, Forge may run `npm ci` in the helper's folder after a yes. It uses the pinned `package-lock.json`.

- If the folder is not writable, or `npm` is missing, only print the command.
- Never run it in `forge -p`.
- Afterwards run the check again. Report "ready" only when hello announces `agent.run`.
- This is the same decision as installing packages in S01, so use one ADR for both.

The printed command must contain the real folder, because a separately downloaded copy has its own helper folder.

### Step 5: Documentation

- Repo `README.md`: list Go, Node 22.18 and, for three frameworks, Python as requirements. Add the step `make setup`.
- `Makefile`: new target `setup`, which runs `npm ci` in `sidecars/typescript`.
- Say clearly: "Python" is the language of the **finished workflow**. It does not make Forge a Python-only tool.
- Describe `FORGE_CORE=sidecar-py` and its setup in one place. A Go-only installation is **not possible today**: research,
  design and code writing run in the helper.
- Show commands with the full path of the running program. Another tool with the name `forge` can be installed: on this
  computer, `forge` starts the Atlassian Forge CLI.

### Step 6: Explain the two kinds of keys

- `forge login` adds one line: "Forge uses this key for its own work and for the AI steps of your workflow."
- The result of `check_secrets` gets a field `purpose` per name, such as "sends your email", and the line "Your OpenRouter
  key is already saved". Add the same rule to `internal/assets/agent/system_prompt.md`.

### Errors

| Error | Exit | Text |
|---|---|---|
| `setup_incomplete` | 9 | All missing items, each with its fix |
| `capability_not_supported` | 9, as today | "Forge's AI helper is not installed completely. Run: …" The technical name goes to the log |

### Tests

- Helper without its SDK: the first request is never sent, and the list names `npm ci` with the right folder.
- Node missing, Node 20, helper folder missing: one clear item each. Two problems give two items at once.
- `forge -p` with a missing item exits 9, and a model stub that fails when called is never reached.
- A hello answer without `unavailable` gives "reason unknown" and still shows the fix.
- Both helpers pass the new conformance case.
- CrewAI chosen and only Python 3.15 present: the item comes from S01 and is shown at the start.
- Answer "no" to the repair: nothing is installed.
- No key and no path outside the Forge folder appears in the saved log of the check.

### Done when

- [ ] On a fresh copy of the repo, the README steps lead to a working first request.
- [ ] No user sees "does not support agent.run".
- [ ] Every missing item is shown before the first request.
- [ ] `make verify` passes.

### Order, risk and decisions

Build steps 2, 3 and 5 first. Then 1, 4 and 6. Until step 1 is done, empty `capabilities` already means "run `npm ci`".

- **Risk:** the check makes every start slower. Run its items at the same time only if an ADR allows it. Otherwise measure
  first: hello takes about 0.3 seconds here without the SDK. With the SDK installed (claude-agent-sdk 0.3.332), the whole
  check ran sequentially in 0.52 to 0.59 seconds over three runs on 17 Dec 2026.
- **Not verified:** whether the Python helper works without any Node. Its own SDK may need more than Python.
  Checked on 17 Dec 2026: with `PATH=/usr/bin:/bin` (no Node) the Python helper started and answered hello with
  `sdk_version` 0.2.189 and `agent.run`, `agent.fork`, `agent.abort` and `text.extract`.
- **Open question for you:** should a Python-only or Go-only Forge be a goal? Suggested answer: not now. One clear setup
  step is much less work.
