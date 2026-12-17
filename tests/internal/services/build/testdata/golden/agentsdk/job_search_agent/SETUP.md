# Setup: job-search-agent (agent-sdk)

Forge wrote this guide from the workflow blocks. It holds no secret values.

## Folder

The product is in `exports/agent-sdk/`.

## 1. Connect these accounts, in this order

1. **OpenRouter** — connect the OpenRouter account used by the model steps (agent).

Forge never asks for keys or passwords and never stores them in this folder. Connect the accounts as described by your framework and keep credentials in the framework's own credential store or local environment.

## 2. Switch the workflow on

In the `exports/agent-sdk/` folder run `npm start`. It runs once, so use your system scheduler to run it on the schedule.

Start command: `npm start`.

Everything except n8n runs on your computer, so it works only while the computer is on. To run it on a schedule, schedule this command with your system scheduler (cron, launchd or Task Scheduler).

## What only you can do
- Connect the accounts above.
- Switch the workflow on.
