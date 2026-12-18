---
schema_version: 1
id: social/x-posting
version: v1.0.0
title: Scheduled posts to X
description: Post items from a content calendar to X on a schedule, within the account tier's limits and X's automation rules. Use when the goal is to publish, schedule or queue posts on X (Twitter).
keywords: [x, twitter, tweet, tweets, post, posts, posting, content calendar, social media]
trigger: [schedule]
source: [sheet]
output: [social, x]
processing: [schedule]
framework: all
slots:
  - {id: account_tier, question: "Which X API access tier does the posting account have?", options: [free, basic, pro, not sure], default: not sure, leverage: 85, required: true, intent_field: ""}
  - {id: calendar_source, question: "Where does the content calendar live?", options: [google sheets, csv file, notion, other], default: "", leverage: 80, required: true, intent_field: ""}
  - {id: canary_runs, question: "For how many first runs should you approve each post before it runs on its own?", options: [], default: "10", leverage: 75, required: false, intent_field: canary_runs}
  - {id: voice_guide, question: "Where can Forge read your voice and style rules for posts?", options: [], default: none, leverage: 40, required: false, intent_field: ""}
checklist:
  - Bind rate_limit to a verified claim from X's current official API docs for the account tier.
  - Check X's current automation rules; never post duplicate or substantially similar content.
  - Draft to the character limit of the contract's account tier.
  - Guard against near-duplicates of posts from the last 30 days, broken links and banned terms.
  - Publish with an idempotency key and back off on HTTP 429.
  - Keep a buffer queue and a human kill switch; avoid identical cadence across accounts.
known_limits:
  - X API access tiers, prices and posting limits change; Forge re-verifies them on every run and never hardcodes them.
  - Character limits differ by account type.
  - Post performance numbers depend on what the account's API tier allows Forge to read.
---
# Scheduled posts to X

## When this recipe fits

- "Post my content calendar to X three times a day."
- Any request to publish, schedule or queue posts on X (Twitter) from a list of ready content.

## Research to re-verify on every run

- X API access is tiered and paid, with posting limits that differ by tier. Read the current official docs at run time and bind `rate_limit` to that claim.
- X's automation rules prohibit duplicate or substantially similar content and spammy behaviour.
- Character limits differ by account type.
- Keep a buffer queue, avoid identical cadence across accounts, and keep a human kill switch.

## Ideal workflow

- Schedule trigger in the user's timezone.
- Read the next queued row of the content calendar.
- An LLM adapts it to the platform's length and the voice rubric.
- Guard: no near-duplicate in the last 30 days, links resolve, no banned terms.
- Approval for the first 10 runs (autonomy L2).
- Publish with an idempotency key and back off on HTTP 429.
- Record the post id, and send a weekly performance digest.

## Key verification

- A 7-day simulation yields exactly 15 posts on weekdays and 0 on weekends.
- The near-duplicate guard catches 100% of seeded paraphrases.
- The voice rubric pass rate is at least 0.9 across k=5 samples.
