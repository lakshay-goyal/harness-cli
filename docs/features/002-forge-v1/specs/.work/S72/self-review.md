# S72 self-review
| id | sev | section | problem | fix |
|---|---|---|---|---|
| F01 | major | §3 D07 | double-writing pipeline events to events.jsonl | pipeline events only to JSONL sink (S69 D08 already logs) — in spec |
| F02 | major | §4 | no models/mappers/DTO in Owns | result is a wire struct in adapters (Owns `jsonl_event_sink*`); command prints nothing itself — ok |
| F03 | minor | §4.5 | schema reader placed under `jsonl_event_sink_output_schema.go` to stay inside Owns | accepted; named for the JSONL result it checks |
| F04 | minor | R02 | answer-file not-found code comes from S19 (3) | stated as "S19 answer-file errors" |
Checked against 05 (§6 no goroutines; §8 fail closed, redaction, secrets), 06 §1 command unchanged + refined, §3 codes,
S69 RunPipeline/StopAfter/R13/R18, S59 §8 persona loading, S67 R18 stdout rule. Every R in §7. VERDICT: pass.
