# S43 cases (summary; full text in the spec)
Go compat: unknown endpoint, self edge, duplicate edge, control edge (no binding) → skipped, missing out schema, undeclared schema,
missing field, step into array/non-object, field without type, optional field → warn, nested required path ok.
Service: no edges → unknown; compat fail → TS not run; node unavailable → data edges error_infra; harness write fails → error_infra;
edge file write fails → that edge error_infra; ctx cancel; combine warn+pass; failures NodeID = consumer; JSON literal injection-safe.
TS harness: seeded deterministic samples (typical/minimal/maximal), validate type/required/enum/length/format(date-time, uri, email),
producer error → fail; producer output violates schema → fail; consumer error → fail; consumer output violates schema → fail;
eval entry missing/garbled/timeout → [forge-infra].
Open: eval-node case/output shape (S34/S40), simulate mode guarantee, control-edge status, samples count, all-control spec → unknown.
