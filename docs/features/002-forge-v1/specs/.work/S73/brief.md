# S73 brief (wire-wave-10-closeout)
Row: S73 | wire-wave-10-closeout | REQ-X03 | deps S71, S72 | wave 11 | standard | Owns app.go, root_command.go, tests/e2e/wave_10_e2e_test.go, tests/e2e/journey_e2e_test.go, feature README, features index (+D19).
Wires: S72 ExecService + newExecCommand(execService). Redactor = S20 scannerEventRedactor.
e2e: S72 T25–T26, S59 T22; S72 REVIEW FLAG (S67 child flags --persona + --stop-after simulate) → one row.
Journey (SPEC-NOTES: forge new → accept on scripted core; caller: through deploy with FORGE_DEPLOYER=fake).
Closeout: feature README final summary + wiring status complete + NOT RUN list; features index → done. Cross-spec items aimed at closeout: S01 Q01 docs/README.md row (not owned), 06-contracts ValidateSpec row (RFC), S08 two decode-error patterns (code, not owned) → recorded, not fixed.
