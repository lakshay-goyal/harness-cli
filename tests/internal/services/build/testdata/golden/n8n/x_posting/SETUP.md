# Setup: x-scheduled-posts (n8n)

Forge wrote this guide from the workflow blocks. It holds no secret values.

## Folder

The product is in `exports/n8n/`.

## 1. Connect these accounts, in this order

1. **OpenRouter** — connect the OpenRouter account used by the model steps (llm).
2. **n8n** — create or sign in to your n8n account (cloud or your own instance) where workflow.json runs.

Forge never asks for keys or passwords and never stores them in this folder. Connect the accounts as described by your framework and keep credentials in the framework's own credential store or local environment.

## 2. Switch the workflow on

Open your n8n account, import `workflow.json` from `exports/n8n/`, then open the workflow and turn it on with the Active toggle (activate it).

Start command: `import workflow.json`.

## What only you can do
- Connect the accounts above.
- Switch the workflow on.
