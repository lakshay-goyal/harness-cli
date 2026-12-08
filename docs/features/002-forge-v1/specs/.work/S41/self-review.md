# S41 self-review (spec-reviewer list + 05/06/08)
| id | severity | section | problem | fix |
|---|---|---|---|---|
| F01 | major | §3/§8 | No production trajectory source in deps (S34/S35/S44 not deps) — risk of a never-measured layer | port + NewNoTrajectorySource fail-closed (unknown, never pass); Q01 names S44/S58 as owners |
| F02 | major | §2 | 06-contracts §2 says S41 writes results.json but Owns has no repository | D12 + Q02: NodeResult only |
| F03 | minor | §3 | defaults (0.8 useful_steps, segment 20) not in PRD | Q05, Q06 safe defaults |
Checked: only Owns files (+ built doc); types/errors in services (D11, S22 precedent); deterministic first (D08); outcome from state only (D05);
judge isolation (materials hold no session data); EARS; every R in §7; no new exit codes. check_spec: ok
