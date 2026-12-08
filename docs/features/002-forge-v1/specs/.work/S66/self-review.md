# S66 self-review (spec-reviewer list + 05/06/08)
| id | severity | section | problem | fix |
|---|---|---|---|---|
| F01 | major | §4.4 | Run layout belongs to S67 (same wave); relying on it would break WRITER-BRIEF §4. | Fixed: S66 states the one path it reads (`<task>/forge/`) as its own input contract (Q01) and takes runner infra results through the request (Q08). |
| F02 | major | §3 | Command prints a model without a DTO (AGENTS §9). | Fixed: D17 — formats, never returns; no dtos in Owns. Flag for orchestrator. |
| F03 | minor | §4.3 | IntentFieldsForRecall error path was unhandled. | Fixed: maps to `unreadable:intent.yaml`. |
| F04 | minor | §4 | Uses S03/S04/S06/S07/S31/S38/S44 contracts beyond the Depends-on column; all earlier waves, names grepped from their §4. | listed in report |
| F05 | minor | §2 | Every PRD §11.2 metric has a requirement and a test (T01–T07, T10–T15); fail-closed headline T15; NF04 wall time T04/T07. | none |
VERDICT: pass. check_spec re-run: ok.
