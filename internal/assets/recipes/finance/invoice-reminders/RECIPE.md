---
schema_version: 1
id: finance/invoice-reminders
version: v1.0.0
title: Invoice payment reminders
description: Remind customers about unpaid or overdue invoices on a schedule, check the current balance before every reminder and stop the moment the invoice is paid. Use when the goal is invoice reminders, chasing overdue invoices or unpaid invoices, or payment reminders.
keywords: [invoice, invoices, invoicing, invoice reminder, invoice reminders, payment reminder, payment reminders, overdue invoice, overdue invoices, unpaid invoice, unpaid invoices]
trigger: [schedule]
source: [sheet, accounting]
output: [email]
processing: [condition, reminder]
framework: all
slots:
  - {id: invoice_source, question: "Where do the invoices live?", options: [accounting tool, google sheets, csv file, other], default: "", leverage: 86, required: true, intent_field: ""}
  - {id: paid_signal, question: "How will Forge know an invoice has been paid?", options: [payment status in the accounting tool, payment notification, bank export, i mark it paid by hand, not sure], default: "", leverage: 84, required: true, intent_field: ""}
  - {id: sending_mailbox, question: "Which mailbox sends the reminders?", options: [], default: "", leverage: 78, required: true, intent_field: ""}
  - {id: reminder_schedule, question: "How long after the due date should each reminder go out, and how many reminders at most?", options: [], default: "", leverage: 76, required: true, intent_field: ""}
  - {id: never_remind, question: "Which customers or invoices must never get an automatic reminder, such as disputed ones?", options: [], default: none, leverage: 70, required: true, intent_field: ""}
  - {id: reminder_tone, question: "How firm should the wording be as an invoice gets later?", options: [friendly, neutral, firm], default: neutral, leverage: 50, required: false, intent_field: ""}
checklist:
  - Read the current amount due from the source of truth immediately before every reminder, and skip the reminder when nothing is due.
  - Stop the whole sequence when the invoice is paid, cancelled, disputed or written off.
  - Handle partial payments; remind only for the balance that is still due.
  - Send with an idempotency key of invoice_id + step so a retry never sends the same reminder twice.
  - Cap reminders per invoice and per customer per day at the limits the user sets.
  - Hold any invoice with a missing amount, currency or due date for the user instead of sending.
  - Reminders go out as email, so the sender rules for email (authentication, opt-out handling, regional consent rules) apply; re-check them at run time.
  - Log every reminder in event order so the stop logic can be audited.
known_limits:
  - The payment status can lag behind a real payment; Forge reads it at send time but cannot see a payment the source has not recorded.
  - Forge does not create invoices, take payments, add fees or send legal notices.
  - Rules on late-payment notices and collection differ by country; Forge re-verifies the ones it finds on every run and gives no legal advice.
---
# Invoice payment reminders

## When this recipe fits
- The goal reminds customers about invoices that already exist and are unpaid or overdue.
- Sample request: "Remind clients about overdue invoices every week".
- It does not create invoices or take payments.

## Research to re-verify on every run
- The current sender rules for email (authentication, one-click unsubscribe, complaint rates) and the opt-out and consent rules for the recipients' regions.
- The rules for late-payment notices where the customers are. Forge reports what it finds and does not give legal advice.
- The API limits and the way the invoice source reports payments (a status field, a notification or an export).
- Common failure of naive reminder workflows: a reminder to a customer who has already paid. The paid check must run at send time, not only when the reminder was scheduled.

## Ideal workflow
- Trigger: daily schedule in the owner's time zone.
- Read the invoices that are past due and not on the never-remind list.
- Gap node: re-read the current amount due and the status of each invoice; drop the invoice if it is paid, cancelled, disputed or written off.
- LLM drafts the reminder from the invoice facts (customer, number, amount due, due date) in the chosen tone.
- Guard: amount, currency and due date filled, no placeholder left in the text, the reminder cap not reached, the customer not on the never-remind list.
- Human approval (L1) or a send cap per day (L2).
- Send with idempotency key invoice_id + step; record the reminder in the invoice log.
- Notify the user of bounces and of invoices that reached the last reminder.

## Key verification
- The ledger holds no reminder for any invoice whose fixture shows it paid before the send.
- A fixture partial payment gets a reminder for the remaining balance only.
- A fault injected after a send leaves no duplicate reminder.
- A mutation test with an unfilled amount placeholder is caught by the guard.
- An invoice marked disputed gets no reminder at any step.
