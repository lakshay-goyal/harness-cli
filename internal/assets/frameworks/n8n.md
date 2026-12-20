# n8n

## Strengths
- Native nodes for schedule, webhook, RSS, HTTP, filter, set, aggregate, limit, dedupe, Gmail, approval and data tables.
- The workflow imports into n8n 2.50.14 directly; credentials are connected in the editor.
- A mock workflow with pinned sample data shows what each node receives.

## Limits
- Not every block has an n8n writer yet (agent.task is not yet available).
- Safe-reading blocks (`feed.read`, `http.read`) have their real settings and a note: n8n cannot enforce http/https-only, private or DNS-resolved local address blocking, response size, time limit or XML DOCTYPE refusal. Put the host behind an egress proxy or verify those rules before enabling the node. A finished product has no `needs_setup` step.
- `removeDuplicates` marks items seen when it runs, before the email send; retry the send and log titles/links on failure.
- Retry policies, idempotency keys and data egress lists are reported as notes, not enforced by n8n.
- Approval uses Gmail `sendAndWait`; approving every email means two emails each run (approval and final). Forge can send directly instead only if the user agrees.

## Official links
Version: 1 · Checked: 2026-12-19
- https://docs.n8n.io/llms.txt — n8n documentation index (every page, with Markdown links)
- https://docs.n8n.io/ — n8n documentation

## Step mapping
- `trigger.schedule` -> `scheduleTrigger`; `trigger.webhook` -> `webhook`.
- `feed.read` -> `rssFeedRead`; `http.read` -> `httpRequest` asking for the full response as text, plus a `<id> result` code node after it that gives `{status, body, headers}` (body is the text, as on every target); the next steps read that node, and a failure route stays on the request node.
- `list.filter` -> `filter`; `list.limit` -> `limit`; `list.combine` -> `aggregate`; `fields.set` -> `set`.
- `list.new_only` -> `removeDuplicates`; `flow.condition` -> `if`.
- `http.read_each` -> `httpRequest`, run once per item (a helper code node before it keeps the first max_items and wraps plain ids; the URL reads `$json["<field>"]`); `text.format` -> `code` (an incoming item that holds an `items` or `list` field gives one line per entry, like the Node and Python runtimes); `file.write` -> `convertToFile` + `readWriteFile` (literal path, relative to n8n's working folder; allow the folder in `N8N_RESTRICT_FILE_ACCESS_TO`; the mock and test copy never write the file).
- `email.send` -> `gmail` send; `approval.ask` -> `gmail` sendAndWait.
- `log.write` -> `dataTable` (`forge_failures_log`, columns message and level; create it in n8n); `text.write` -> `chainLlm` + `lmChatOpenRouter`; `code.custom` -> `code`: Forge wraps the source so it gets `input` and `inputs` (the first incoming item's fields, plus `items`, every incoming item, unless the item has its own `items` field) and `items` (the incoming fields, not n8n's `{json}` wrappers; use `$input` for those) and its result becomes n8n items; `context` is empty in n8n, so a body that needs `context.clock` or `context.llm` must not be a code.custom node here.
- A failure route uses the node error output (`onError: continueErrorOutput`); retries set `retryOnFail`/`maxTries`.

## Correct example
```json
{
  "name": "fetch_news",
  "type": "n8n-nodes-base.rssFeedRead",
  "typeVersion": 1.2,
  "parameters": { "url": "https://news.google.com/rss/search?q=AI+agents" }
}
```
