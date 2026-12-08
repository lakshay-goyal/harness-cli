# S16 brief · agent-sidecar-python

## Task row (08-workflow.md)
| S16 | agent-sidecar-python | REQ-C03 | S07, S09 | 2 | deep | `sidecars/python/**` |
Every feature spec also owns `docs/features/002-forge-v1/built/S16-agent-sidecar-python.md`.
Later: S31 (wave 4) owns `sidecars/python/forge_sidecar/text_extract*.py` and `sidecars/python/forge_sidecar/capabilities.py`
(it adds the `text.extract` entry). S16 creates `capabilities.py` so that S31 only adds one entry.

## Requirement card (02-requirements.md)
REQ-C03 · Q02 answer · Polyglot: Go talks to in-repo TypeScript and Python sidecars over one protocol.

## Human ask (task prompt + 03-answers.json Q02)
"the same codebase should provide the Python or TS integration and Go talks to them directly".
Q02 interpretation names text extraction in Python as the example of a host-only capability.

## Decisions that bind this spec (decisions.md)
- D02 polyglot sidecars; any capability may live in the host that fits it best (e.g. text.extract in Python).
- D08 default models chosen by Go; host passes `model` through.
- D11 web research; D12 SDK names from official docs, cited.

## Architecture rows (05-architecture.md)
- §2: `sidecars/python/` = Python sidecar host (Python >= 3.11), own `pyproject.toml`, own tests; no Go.
- §4: same protocol and framing as the TS host; a capability only one host offers is announced in `sidecar.hello`
  and routed there; conformance transcripts replayed with the SDK stubbed; `make test-sidecars` prints NOT RUN when missing.
- §8: fail closed; untrusted text is data; secrets are references.

## Contracts (06-contracts.md) — identical to S15's brief
§6 protocol table and error codes; §5 S07 AgentRunRequest / AgentRunResult / Usage / Event; §5 S08 ToolCallRequest / ToolCallDecision;
§5 S09 ProcessSpec (Language `python`); §4 `FORGE_SIDECAR_HOME`, `FORGE_LOG_LEVEL`.
`text.extract` (Python only) `{html, url}` → `{text, title}` is S31's, not S16's.

## Behaviour parity
S15 (TypeScript host) is in the same wave, so S16 cannot depend on it. Both specs are written from the same
contracts; parity is proven only by both passing S09's conformance transcripts.
