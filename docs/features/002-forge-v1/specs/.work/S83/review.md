# S83 review (fresh-context reviewer, 2026-12-09)

Read: S83 §1–§9, GAP-BRIEF S83, REQ-C23, D25–D36 (D34), 08-workflow S83 row, CROSS-SPEC wave-12 lines for S83; S59 §4.1 (`Persona`, `HiddenRequirement`, `PersonaRecallFields`), §4.4 (seed table, job-search example), §4.5 `CheckPersona` rules 1–10, R16, R18; S44 §4.3 ledger grammar; S66 R08 (gap keyword rule); S27/S44 ledger (write and external_write both recorded).

Spread (all twenty, with S59's five: medium, medium, hard, hard, easy): categories 2/3/3/3/3/3/3 = all seven §11.1 categories; easy 5, medium 8, hard 7; feasible 12, underspecified 4, partly_infeasible 4 — matches R06/§4.2 and "at least two under-specified and two partly infeasible".
Full check of all fifteen against the format rules (not only a spot check; read in full: `cold-outreach-prospects`, `blog-share-on-publish`, `job-alert-digest`, `ad-spend-report`, `support-sla-alerts`, plus every oracle line): every persona has 3–4 hidden requirements with slot/keyword, answer and recall; every recall field is in `PersonaRecallFields`; every persona has `gates: {sign_intent: approve, design_pick: recommended}` (D25), no `accept`, no `_override`; every oracle operation is `uses` on a `write`/`external_write` node or is an `exactly 0 … in total` check; every rule parses under S44 §4.3; time rules sit only where no `human` node precedes the write (Q07); windows `<n>d`; no platform limit, price or character count (numbers in requests and persona answers are the user's own).

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F01 | major | R05, D07 | R05 allowed only four rule shapes, but `job-alert-digest` O1 is `exactly 1 digest per day` (S44 `LedgerRuleExactlyPerDay`, also used by S59's job-search O2). The spec contradicted its own content. | R05/D07 now list five S44 shapes including `exactly N … per day`. |
| F02 | major | 4.5.15, 4.5.3, 4.5.4 (D09) | Oracle numbers the persona never states: `support-sla-alerts` O3 `at most 20 messages per day` (no 20 anywhere), `blog-share-on-publish` O2 `at most 1 posts per day` (persona allowed several posts to queue for Monday, so the reference could break its own oracle), `job-alert-digest` O1 "exactly 1 per day" (not said). Invented numbers break D09 and can make a reference spec fail its own oracle. | Persona answers now state them (`no more than 20 alerts a day`, `at most one share a day`, `One digest a day`); guard rules `daily_alert_cap` and `one_share_per_day` added to the two reference specs; R05 now requires every cap/time in a rule to come from the persona (in-total counts are 0 or the cron's runs in the window, D07); T13 checks it; E13 updated. |
| F03 | minor | 4.5.2 MG1, R07 | R07 needs the first gap of a partly infeasible task to name the permitted alternative; `social-engagement-boost` MG1 named only the refusal. | MG1 now adds "grow with genuine, approved replies from the brand account instead". |
| F04 | minor | Q01, D11 | Owns extension for the seed test file was still an open blocker; D34 approved it. | Q01 resolved, D11 cites D34. |
| F05 | minor | §4.5 slots | Several hidden-requirement slots (`approval`, `preferences`, `sources`, `trigger`, `stop_condition`, `success_criteria`, `regulated_domain`) are not intake slot ids, so they never match by slot (keywords still match). | Not changed: S59's own seeds use the same convention (`preferences`, `approval`, `stop_condition`, `trigger`); `CheckPersona` does not restrict slots. |
| F06 | minor | §4.4 | §4.4 says every `write` node has an `idempotency_key`, but several write nodes in §4.5 (`record`, `log`, `tag`, `remember`, `update_numbers`, `mark_reminded`, `log_expense`) list none, so the builder chooses one. | Not changed: S59 §4.4 leaves extra nodes to the task author; `CheckSpec` (T02) catches a missing key. |
| F07 | minor | Q07 | Two tasks have no `by HH:MM` check because S44 does not define approval timing (CROSS-SPEC S83 Q07). | Kept open for the RFC. |

No Go signature changes; §5 stays inside the Owns cell (bench assets + seed test file, D34). Earlier S59 tests change only expected sets/counts (T08 ids, T09 contains instead of equals with the seven-category check moved to new T03, T28 loop size) — not weakened.

Cross-spec: none. S85 only adds e2e T14–T15 (already in CROSS-SPEC).

check_spec.sh: ok

VERDICT: pass
