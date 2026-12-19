# Slice 11: what each prompt leaves out

Every phase, helper, judge and chat prompt starts with `shared.BuildTaskCard` (TASK, FRAMEWORK, THE USER ASKED FOR,
NOT PART OF THIS TASK, OPEN, RETURN, and the task repeated in one line). Until slice 24 R1 is the whole request and
each answer is one more R. Quotes are escaped by `shared.EscapePromptText` and stay data.

Each prompt sends only the facts its own task needs; the rest of the project is left out:

| Prompt | Sent | Left out |
|---|---|---|
| Intake interview | task card, goal, open slots, filled slot values, rules | research, claims, spec, prompt profiles |
| Facts form | task card, request and answers, fact table, schema | slots, questions, criteria, research |
| Use policy classifier | task card, goal, rules | intent fields, history, files |
| Research facet | task card, intent fields subset, facet objective, today | claims, gaps, design, pages |
| Gap analysis | task card, user request subset, verified non-stale claims only | page text, quotes, unverified/stale claims |
| Claim re-check | task card, old claim identity/facet/level/applies_to and source URL/published | old quote bodies, other claims |
| Design context | task card, spec schema, intent, claims, reference, gaps, lint rules | node bodies, tests, other histories |
| Design variant/repair/lint repair | task card, its letter/style, listed problems only | other variants and their sessions |
| Build node body | task card, node definition, output schema, covered criteria, current body/prompt, earlier failures/problem | other nodes, research, unrelated files |
| Python port | task card, node definition, output schema, return contract, context API, verified TS body, answer problem | spec, intent, research, other nodes |
| Golden eval cases | task card, node, intent subset, claims | page text, other nodes |
| Judges (codex/core/spec review/holistic/trajectory/llm eval/monitor/quote) | task card, rubric, materials, output schema | builder session, files, other cases |
| Adopt script | task card, redacted script, path, language | other files, full project |
| Update architect/repair | task card, change request, live spec without target, listed problems | other versions, secrets |
| Chat turn / summary / reflection | task card (when a signed intent exists), the turn or transcript/reflection input | tools for helper calls, unrelated files |

The task card itself also replaces scattered copies of requirements: no prompt re-types the request, and no model
answer can change the card or the difficulty number.
