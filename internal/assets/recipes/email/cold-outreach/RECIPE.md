---
schema_version: 1
id: email/cold-outreach
version: v1.0.0
title: Cold outreach emails
description: Send a first email to new prospects from a list the user may contact, personalise it only from facts in the prospect's own data and keep to sender and opt-out rules. Use when the goal is cold outreach, prospecting or a first email to new prospects.
keywords: [cold outreach, cold emails, first email, first touch, prospecting, prospect, prospects, outbound email]
trigger: [schedule]
source: [sheet, list]
output: [email]
processing: [personalise, approval]
framework: all
slots:
  - {id: list_origin, question: "Where did the prospect list come from?", options: [my own research, they opted in, a business contact database, other, not sure], default: "", leverage: 88, required: true, intent_field: ""}
  - {id: contact_basis, question: "On what basis may you contact these people?", options: [consent, existing relationship, legitimate interest, not sure], default: "", leverage: 87, required: true, intent_field: ""}
  - {id: sending_mailbox, question: "Which mailbox sends the emails?", options: [], default: "", leverage: 84, required: true, intent_field: ""}
  - {id: offer_summary, question: "What are you offering, in one sentence?", options: [], default: "", leverage: 76, required: true, intent_field: ""}
  - {id: personalisation_facts, question: "Which facts about each prospect may the email mention?", options: [], default: "", leverage: 74, required: true, intent_field: ""}
  - {id: physical_address, question: "Which postal address goes in the email footer?", options: [], default: "", leverage: 66, required: true, intent_field: ""}
  - {id: daily_send_cap, question: "What is the most first emails it may send per day?", options: [], default: "", leverage: 60, required: false, intent_field: ""}
checklist:
  - Check the origin of the list and the basis for contacting each person before anything is sent; hold rows with no basis.
  - Bulk senders to Gmail and Yahoo need SPF, DKIM and DMARC, one-click unsubscribe (RFC 8058) and a low spam-complaint rate; re-check the current rules at run time.
  - CAN-SPAM (US) needs a physical address and honoured opt-outs; GDPR and PECR consent rules apply to EU and UK recipients; re-check them at run time.
  - Check the suppression list and every unsubscribe before each send.
  - Every personal detail in the email must come from the prospect's own data; the guard rejects a claim it cannot find there.
  - Ramp sending volume up gradually on new domains or mailboxes.
  - Send with an idempotency key of prospect_id + step so each prospect gets the first email once.
  - Hand every reply to the user; never answer a reply automatically.
known_limits:
  - Mailbox provider rules and complaint ceilings change; Forge re-verifies them on every run.
  - Forge does not warm up domains or mailboxes and does not find, buy or verify addresses.
  - Forge gives no legal advice; the user is responsible for the right to contact a person.
---
# Cold outreach emails

## When this recipe fits
- The goal sends a first email to prospects who have not heard from the user yet.
- Sample request: "Start cold outreach to new prospects with a personalised first email".
- Later steps, reply detection and stopping on a reply belong to `email/lead-follow-up`; this recipe sends the first email only.

## Research to re-verify on every run
- Gmail and Yahoo now require bulk senders to have SPF, DKIM and DMARC, one-click unsubscribe (RFC 8058) and a low spam-complaint rate. Re-check at run time.
- CAN-SPAM (US) requires a physical address and honouring opt-outs; GDPR and PECR consent rules apply to EU and UK recipients.
- Practitioners warn that sending volume ramps up gradually on new domains or mailboxes.
- Where the list came from decides whether the user may contact the people on it; Forge asks and records the answer.

## Ideal workflow
- Trigger: daily schedule in the owner's time zone.
- Read the prospects with no first email yet, a recorded basis and no unsubscribe.
- Gap node: check the suppression list and the sending mailbox for an earlier conversation with the prospect.
- LLM drafts the email from the offer and the allowed facts only.
- Guard: suppression list, personalisation tokens filled, every personal detail found in the prospect's data, footer address and unsubscribe link present.
- Human approval (L1) or a send cap per day (L2).
- Send with idempotency key prospect_id + step; update the prospect's status; notify on bounces.

## Key verification
- The ledger holds no email to a prospect on the suppression list or without a recorded basis.
- A mutation test with a personal detail that is not in the prospect's data is caught by the guard.
- A mutation test with an unfilled personalisation token is caught by the guard.
- A fault injected after a send leaves exactly one first email per prospect.
- Every email in the ledger has the footer address and an unsubscribe link.
