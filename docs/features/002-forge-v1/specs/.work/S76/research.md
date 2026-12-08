# S76 research (read 2026-12-09)

R1 · https://arxiv.org/pdf/2611.07633 (Redacting Personal Data: regex vs Presidio vs hybrid), with the Presidio FAQ
https://www.github.com/microsoft/presidio/blob/main/docs/faq.md
Takeaway: regex catches structured identifiers (emails, phones, URLs, keys) well but cannot find person names: names
follow no pattern, and widening the regex (two capitalised words) masks titles and places. Presidio itself says every
detector trades false positives against false negatives; NER is needed for names.
→ adopt: rule-based detection for structured data plus a known-terms list (the user's own names/values from the intent
and `--redact`), and a mandatory human review step that says names in free text are not detected. reject: adding an NER
model (new dependency, ADR 0002; and it would send text to a model, against "nothing leaves the machine").

R2 · https://www.edpb.europa.eu/documents/215_en (EDPB Guidelines 05/2020 on consent) and the at-a-glance summary
https://www.edpb.europa.eu/system/files/2026-11/edpb_guidelines-at-a-glance_consent-regulation_en.pdf
Takeaway: valid consent needs a clear affirmative act; silence, inactivity and pre-ticked boxes are not consent; consent
is specific to a purpose.
→ adopt: consent is an explicit `--consent` flag on every call, default off, never stored as a standing setting, never
inferred from config or environment; the command refuses without it before reading anything. Record when consent was
given in `contribution.json`.

R3 · https://en.wikipedia.org/wiki/E.164 and https://www.twilio.com/docs/glossary/what-e164
Takeaway: ITU-T E.164 numbers have at most 15 digits (country code 1–3 digits); written forms add `+`, spaces, dots,
dashes and brackets.
→ adopt: the phone rule matches 7–15 digits with at most two separator characters between digits and an optional leading `+` or `(`, and skips a
digit run that touches a letter or digit (run ids, compact timestamps) or is an ISO date. Over-redaction is accepted
(fail closed). reject: country-specific number validation (needs a library such as libphonenumber).
