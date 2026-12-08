# S20 self-review
| id | severity | section | problem | resolution |
|---|---|---|---|---|
| F01 | major→fixed | §3 D03 | S17 §8 asks to load core config in app.go eagerly; would break S11 R05 | stand-in adapters keep the App building; error on first use |
| F02 | minor | §4.1 | two small adapter types live in app.go (app = no logic) | they only return a stored error; documented D04/D05 |
| F03 | minor | D01 | overrides S12 D11 store choice | sourced to 06-contracts §2; raised as REVIEW FLAG F-S12-1 |
| F04 | none | §7 | every R has a row; every error path (E01–E11) has a row | — |
VERDICT: pass
