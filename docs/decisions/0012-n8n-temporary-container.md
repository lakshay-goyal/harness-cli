# 0012 · A pinned temporary n8n container is an optional check tool

- **Status:** accepted
- **Date:** 2026-12-17
- **Sources:** S02 step 5 (licence) and step 7 (checks), D02, D03

## Context
n8n is the runtime its users run; it is not installed on this computer and Forge must not install it system-wide.
Forge also must not depend on n8n's Sustainable Use License code to build the workflow: n8n's `nodes.json` and files
generated from it are never copied into Forge.

## Decision
- **Level 2 and Level 3 checks may use Docker** with the pinned image `n8nio/n8n:<version>` from
  `internal/assets/frameworks/versions.json` (today `2.50.14`). The image is checked locally first and is never
  pulled automatically.
- **Temporary folder and no internet:** each check runs with `--network none` and a temporary folder removed after
  the call. It imports `workflow.json` and runs a test copy made from `workflow.mock.json` that replaces only the feed
  address, the AI answer, the approval and the send.
- **Unavailable is "not checked", never passed:** without Docker or the pinned image the check result says
  `not checked: <reason>` and the proof row says it did not run.
- **Never the production runtime:** a finished n8n workflow is delivered as `exports/n8n/workflow.json`; the user
  imports and activates it in their own n8n. Forge does not start the TypeScript project for n8n.
- **Licence:** Forge ships its own block files and `internal/assets/n8n/node_types.json`. n8n's `nodes.json` is used
  only through the developer script `scripts/check_n8n_catalogue`, which checks names, versions and required
  settings against a developer-provided file. D02; a person with legal responsibility confirms this before release
  (owner action item, not a blocker for the code).

## Consequences
- The check is skipped honestly where Docker or the image is missing; tests skip with the reason.
- `scripts/check_n8n_catalogue` is a developer tool and never runs in the product.
