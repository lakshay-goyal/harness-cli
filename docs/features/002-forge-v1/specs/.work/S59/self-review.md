# S59 self-review
| id | severity | section | finding | fix |
|---|---|---|---|---|
| F01 | major→fixed | §2 R16 vs §4.4 | R16 demanded a matching node for every oracle check but job-search O1 has none | R16 now exempts `exactly 0 … in total` |
| F02 | minor→fixed | §4.4 | keyword "where" too generic (touches most questions) | removed |
| F03 | minor→fixed | §4.6 | worked confirm example read as a gate approval | reworded to an approval-preference question |
| F04 | ok | §5 | all files in Owns + implicit apperrors file (D16 slug name) + built doc | — |
| F05 | risk | §4.4 | four reference specs are author-written by the builder (only node outlines given); R16/T08 make them checkable | — |
| F06 | risk | header | tests depend on S44 ParseLedgerRules and S02 decodeYAMLStrict (earlier waves, not in the 08 depends cell) | REVIEW FLAG |
No open block/major. check_spec: ok.
