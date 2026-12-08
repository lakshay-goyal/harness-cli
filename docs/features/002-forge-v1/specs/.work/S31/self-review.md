# S31 self-review (against .claude/agents/spec-reviewer.md and 05/06/08)

| id | severity | section | problem | fix applied |
|---|---|---|---|---|
| F01 | major | R03/§4.4 | Robots unreachable = disallow made an offline machine mark every claim unverified and never trip R25 (exit 9). | Network error on robots now returns the raw network error (page still not fetched); 5xx stays `robots_disallowed`; E23 updated. |
| F02 | major | §3 | Timeouts, 5 MiB cap, abort thresholds, excerpt size had no source. | Added Q12 with the defaults; kept as named constants/settings. |
| F03 | minor | §4.8 | Confusing domain example text. | Replaced with clean examples. |
| F04 | minor | ownership | Python test file and S16 T10 expectation outside Owns. | Recorded as Q11 for the orchestrator. |

Checked: no contract renamed (VerifyClaims, WebFetcher.Fetch, text.extract {html,url}→{text,title}, research/pages/<sha256>.txt); adapters never log; logging only in service; no goroutines (D09); every R in §7; e2e rows handed to wire-wave-4; judges isolated (JudgeAdapter only, no session).
Re-ran check_spec: ok.
