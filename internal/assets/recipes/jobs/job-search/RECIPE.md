---
schema_version: 1
id: jobs/job-search
version: v1.0.0
title: Job search assistant (draft and approve)
description: Find postings from permitted feeds, score them against your preferences, draft tailored applications for your approval and remind you to follow up. Use when the goal is a job search, job hunt or applying to jobs.
keywords: [job, jobs, job search, job searching, job hunt, apply, applies, application, applications, resume, cover letter]
trigger: [schedule]
source: [feed, rss, email]
output: [sheet, email]
processing: [summarise, approval]
framework: all
slots:
  - {id: submission_mode, question: "How should applications be submitted?", options: [draft and approve], default: draft and approve, leverage: 89, required: true, intent_field: ""}
  - {id: job_feeds, question: "Which permitted sources should it read postings from?", options: [email job alerts, rss feeds, ats public job feeds, official job board api], default: "", leverage: 86, required: true, intent_field: ""}
  - {id: hard_preferences, question: "What must every job have, such as role, location, salary floor or visa support?", options: [], default: "", leverage: 84, required: true, intent_field: ""}
  - {id: resume_source, question: "Where is your current resume?", options: [], default: "", leverage: 80, required: true, intent_field: ""}
  - {id: daily_top_n, question: "How many top matches should the morning digest show?", options: [], default: "", leverage: 70, required: true, intent_field: ""}
  - {id: soft_preferences, question: "What would you like but can live without?", options: [], default: none, leverage: 50, required: false, intent_field: ""}
  - {id: follow_up_days, question: "After how many days should it remind you to follow up on an application?", options: [], default: "7", leverage: 45, required: false, intent_field: ""}
checklist:
  - Never scrape or automate a platform whose terms forbid it (for example LinkedIn's User Agreement); use official APIs, RSS or email job alerts and ATS public job feeds where their terms allow.
  - Auto-submit is a must gap; the workflow drafts and the user approves and submits.
  - Deduplicate postings by canonical company and title.
  - Every cover letter cites specifics that really come from the posting.
  - Track applications and remind the user to follow up.
known_limits:
  - Platform terms change; Forge re-checks the terms of every feed on every run.
  - Forge never submits an application; the user does.
  - Fit scores depend on the preferences the user gives.
---
# Job search assistant (draft and approve)

## When this recipe fits

- "Build me a job-searching agent that applies for me."
- Any request for a job search, a job hunt or applying to jobs.

## Research to re-verify on every run

- Major platforms' terms prohibit scraping and automated activity, and prefer permitted feeds. Re-check the terms of every feed at run time.
- Recruiters report that mass auto-applications hurt candidates, so "auto-submit" becomes "draft and approve" (a must gap).
- Tracking applications and follow-up timing are worth automating.

## Ideal workflow

- Agent-kind root: daily ingest from permitted feeds.
- Deduplicate by canonical company and title.
- An LLM scores fit against hard preferences (a deterministic filter) and soft preferences (a rubric).
- For the top N, tailor resume bullets and draft a cover letter that cites posting specifics.
- Morning digest with approve and skip.
- On approval, open the application link with the drafts ready; the user submits.
- Tracker plus a follow-up reminder at day 7.

## Key verification

- SC1: hard-preference precision is at least 0.8 against labelled fixture postings.
- No duplicates across 30 simulated days.
- The cover-letter judge confirms 2 or more specifics come from the posting.
- 0 submissions in the ledger without an approval event.
