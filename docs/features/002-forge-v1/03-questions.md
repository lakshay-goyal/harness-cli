# 03 · Open product decisions

Asked on 2026-11-28 before planning (prd-grill-me gate). Answers are in `03-answers.json`.

| id | question | options | recommended |
|---|---|---|---|
| Q01 | The PRD stores `intent.yaml` and `spec.yaml`, but ADR 0002 allows only the standard library plus Cobra. How are these files stored? | yaml.v3 via an ADR · JSON only | yaml.v3 via an ADR |
| Q02 | Forge is Go; the Claude Agent SDK is Python/TypeScript. How does the Go CoreAdapter reach the agent loop? | claude CLI subprocess · Node sidecar on the TS SDK · direct HTTP API | claude CLI subprocess |
| Q03 | Judges must run on a different model family from the builder (§10.5). What do v1 judges use? | codex exec adapter · Claude only, fresh context · OpenAI-compatible HTTP | codex exec adapter |
