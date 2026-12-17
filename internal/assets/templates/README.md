# Forge templates

These templates are written by Forge and shipped with the binary (D02). Each folder holds:

- `spec.yaml`: the workflow in building blocks only (no framework parts, no framework target).
- `tags.yaml`: the words and tags Go uses to match a request to this template.
- `sample.json`: sample data used by tests.
- `expected/<framework>.json`: the expected product for each supported framework.

A template serves every framework whose writers support all its blocks. `webhook-to-message` is n8n only
until `trigger.webhook` has Node and Python writers.
