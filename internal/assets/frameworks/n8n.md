# n8n

## Strengths
- Native nodes for schedule, webhook, RSS, HTTP, filter, set, aggregate, limit, dedupe, Gmail, approval and data tables.
- The workflow imports into n8n 2.50.14 directly; credentials are connected in the editor.
- A mock workflow with pinned sample data shows what each node receives.

## Limits
- Not every block has an n8n writer yet (agent.task is not yet available).
- Safe-reading blocks (`feed.read`, `http.read`) are marked `needs_setup`: n8n cannot enforce http/https-only, private or DNS-resolved local address blocking, response size, time limit or XML DOCTYPE refusal. Put the host behind an egress proxy or verify those rules in n8n before enabling the node.
- `removeDuplicates` marks items seen when it runs, before the email send; retry the send and log titles/links on failure.
- Retry policies, idempotency keys and data egress lists are reported as notes, not enforced by n8n.
- Approval uses Gmail `sendAndWait`; set the wait limit in the node.

## Step mapping
- `trigger.schedule` -> `scheduleTrigger`; `trigger.webhook` -> `webhook`.
- `feed.read` -> `rssFeedRead`; `http.read` -> `httpRequest`.
- `list.filter` -> `filter`; `list.limit` -> `limit`; `list.combine` -> `aggregate`; `fields.set` -> `set`.
- `list.new_only` -> `removeDuplicates`; `flow.condition` -> `if`.
- `email.send` -> `gmail` send; `approval.ask` -> `gmail` sendAndWait.
- `log.write` -> `dataTable`; `text.write` -> `chainLlm` + `lmChatOpenRouter`; `code.custom` -> `code`.

## Correct example
```json
{
  "name": "fetch_news",
  "type": "n8n-nodes-base.rssFeedRead",
  "typeVersion": 1.2,
  "parameters": { "url": "https://news.google.com/rss/search?q=AI+agents" }
}
```
