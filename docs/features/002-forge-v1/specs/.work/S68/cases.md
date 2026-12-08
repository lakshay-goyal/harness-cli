# S68 cases
EARS: R01–R14 in the spec §2 (one per wired service, factory, wrapper, stand-in, registration, e2e, README).
Edge cases (edge-case-finder checklist: bad env, nil/missing, path traversal, ordering, double close, cancellation passes through):
- bad FORGE_FIX_MAX_TRIES → app builds; verify exits 2 naming it; forge version exit 0.
- workspace folder absolute or with ".." → OpenWorkspace ErrInvalidInput exit 2, no store opened.
- candidate app build fails → error returned unchanged (S63 R09 passes it on).
- candidate shares live core adapter → one sidecar, closed once by runAndClose.
- claims block deploy → exit 7, fake scheduler unchanged; undeploy/runs/approve/reject unaffected.
- update install uses unwrapped deploy (Q02).
- os.Executable fails → ForgeBinaryPath "" → bench run exit 9 (S67 R03), app still builds.
- forge bench lists run + score (ab comes in S71).
Test plan: cli_test T01–T05, e2e T06–T16, doc T17 (spec §7).
Open: Q01 S69 wiring (→ S71), Q02 update deploy unwrapped, Q03 fix config stand-in, Q04 scorecard sim repo project store.
