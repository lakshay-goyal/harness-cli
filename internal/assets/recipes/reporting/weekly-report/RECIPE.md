---
schema_version: 1
id: reporting/weekly-report
version: v1.0.0
title: Scheduled report from your data
description: Read figures from named sources on a schedule, compute them with plain code and send a short report in which every number can be traced to its source. Use when the goal is a weekly report, monthly report, summary report or any regular report of figures.
keywords: [report, reports, reporting, weekly report, weekly reports, monthly report, monthly reports, summary report, status report]
trigger: [schedule]
source: [sheet, http]
output: [email]
processing: [summarise]
framework: all
slots:
  - {id: data_sources, question: "Which sources hold the figures?", options: [], default: "", leverage: 86, required: true, intent_field: ""}
  - {id: report_metrics, question: "Which figures must be in the report, and how is each one defined?", options: [], default: "", leverage: 84, required: true, intent_field: ""}
  - {id: report_audience, question: "Who reads the report?", options: [], default: "", leverage: 76, required: true, intent_field: ""}
  - {id: delivery_channel, question: "Where should the report be delivered?", options: [email, shared document, chat message, other], default: "", leverage: 70, required: true, intent_field: ""}
  - {id: missing_data_rule, question: "What should happen when a source has no data or cannot be read?", options: [hold the report and tell me, send the report with a warning], default: hold the report and tell me, leverage: 64, required: true, intent_field: ""}
  - {id: compare_with, question: "What should each figure be compared with?", options: [previous period, same period last year, a target, no comparison], default: previous period, leverage: 55, required: false, intent_field: ""}
checklist:
  - Compute every figure with code, never with the model; the model may only write the commentary around figures it is given.
  - Define each metric (formula, period and time zone) in the spec so two runs on the same data give the same number.
  - Show the source and the read time next to every figure.
  - Check the finished text against the computed data; every number in the text must appear in that data.
  - Hold the report when a source is missing, empty or older than the user allows; never send a partial report as if it were complete.
  - Send with an idempotency key of report_id + period so a retry never sends the report twice.
  - Send only to the named audience, and leave out personal data the audience does not need.
known_limits:
  - Forge can only report what its sources contain; wrong source data gives a wrong report.
  - Period and time zone boundaries are a common error; Forge asks for them and tests them.
  - Layout and attachment limits depend on the delivery channel; Forge re-verifies them on every run.
---
# Scheduled report from your data

## When this recipe fits
- The goal sends a regular report of figures that come from one or more sources the user names.
- Sample request: "Send me a weekly report of new signups every Monday".
- It does not analyse why a figure moved and does not change any source.

## Research to re-verify on every run
- The read limits and access rules of each source, and the file or message limits of the delivery channel.
- How the user defines each metric and period; an undefined metric becomes a question, never a guess.
- Common failure of naive reports: a number the model wrote that is not in the data, and a period cut at the wrong time zone.

## Ideal workflow
- Trigger: schedule in the owner's time zone.
- Read each source for the report period; gap node: a source that fails or is empty follows the missing-data rule.
- Compute the figures with code, including the comparison the user chose.
- LLM writes a short commentary from the computed figures only.
- Guard: every number in the text appears in the computed data; every figure shows its source and read time.
- Human approval (L1) for the first reports, then send at L2.
- Send with idempotency key report_id + period; store a copy of the report and its data.

## Key verification
- Every number in the delivered text appears in the computed fixture data.
- A fixture source with no data holds the report and tells the user, when the rule says hold.
- The report for a period that crosses a time-zone boundary uses the owner's time zone.
- A fault injected after the send leaves exactly one report for the period.
- A mutation test where the model changes a figure is caught by the guard.
