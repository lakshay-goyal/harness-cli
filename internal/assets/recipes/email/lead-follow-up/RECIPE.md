---
schema_version: 1
id: email/lead-follow-up
version: v1.0.0
title: Follow-up emails to leads
description: Send a follow-up email to each lead a set number of days after first contact, and stop when the lead replies or unsubscribes. Use when the goal is follow-up, outreach or sequence emails to leads from a sheet or CRM.
keywords: [email, emails, follow up, followup, lead, leads, outreach, sequence, cold email]
trigger: [schedule]
source: [sheet]
output: [email]
processing: [fields, approval]
framework: all
slots:
  - {id: consent_basis, question: "How did these leads agree to hear from you?", options: [opted in, existing customers, other, not sure], default: "", leverage: 88, required: true, intent_field: ""}
  - {id: list_source, question: "Where do the leads live?", options: [google sheets, csv file, crm, other], default: "", leverage: 86, required: true, intent_field: ""}
  - {id: sending_mailbox, question: "Which mailbox sends the follow-ups?", options: [], default: "", leverage: 84, required: true, intent_field: ""}
  - {id: follow_up_delay_days, question: "How many days after first contact should the follow-up go out?", options: [], default: "3", leverage: 70, required: true, intent_field: ""}
  - {id: physical_address, question: "Which postal address goes in the email footer?", options: [], default: "", leverage: 65, required: true, intent_field: ""}
  - {id: daily_send_cap, question: "What is the most follow-ups it may send per day?", options: [], default: "", leverage: 60, required: false, intent_field: ""}
checklist:
  - Bulk senders to Gmail and Yahoo need SPF, DKIM and DMARC, one-click unsubscribe (RFC 8058) and a low spam-complaint rate; re-check the current rules at run time.
  - CAN-SPAM (US) needs a physical address and honoured opt-outs; GDPR and PECR consent rules apply to EU and UK recipients.
  - Stop the sequence when the lead replies.
  - Ramp sending volume up gradually on new domains or mailboxes.
  - "Guard every draft: suppression list, personalization tokens filled, unsubscribe link present."
  - Send with an idempotency key of lead_id + step.
known_limits:
  - Mailbox provider rules and complaint-rate ceilings change; Forge re-verifies them on every run.
  - Reply detection needs read access to the sending inbox.
  - Forge does not warm up new domains or mailboxes for you.
---
# Follow-up emails to leads

## When this recipe fits

- "Send follow-up emails to leads in my sheet 3 days after first contact."
- Any request for follow-up, outreach or sequence emails to leads from a sheet or CRM.

## Research to re-verify on every run

- Bulk senders to Gmail and Yahoo need SPF, DKIM and DMARC, one-click unsubscribe and a low spam-complaint rate. Google states 0.3% as the complaint-rate ceiling; re-check it at run time.
- CAN-SPAM (US) needs a physical address and honoured opt-outs; GDPR and PECR consent rules apply to EU and UK recipients.
- Practitioners warn to ramp sending volume up gradually.
- Stopping on reply is the most common failure in naive sequences.

## Ideal workflow

- Daily schedule.
- Read the leads where last contact plus 3 days is today or earlier and the status is not replied or unsubscribed.
- Gap node: check the inbox for replies since last contact, then update the status.
- An LLM drafts the follow-up from the thread context.
- Guard: suppression list, personalization tokens filled, unsubscribe link present.
- Human approval (autonomy L1) or a send cap per day (L2).
- Send with the idempotency key lead_id + step.
- Update the sheet, and notify on bounces.

## Key verification

- The ledger has no email to any lead whose fixture thread has a reply.
- A fault injected after send leaves no duplicate.
- A mutation test with an unfilled `{{first_name}}` is caught by the guard.
