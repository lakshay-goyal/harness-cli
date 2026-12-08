# S47 research (read 2026-11-28)
1. https://swehb.nasa.gov/display/SWEHBVB/SWE-059+-+Bidirectional+Traceability+Between+Software+Requirements+and+Software+Design
   Takeaway: traces are bidirectional; unlinked items (orphans) are flagged for a human decision, never dropped.
   adopt: a node `covers` entry naming no intent criterion is reported as a note with `warn`, not silently ignored.
2. https://swehb.nasa.gov/x/7QL7 — start the matrix early, unique ids, keep it current.
   adopt: BuildMatrix writes the matrix at design/build time (all unknown); ScoreMatrix rebuilds from the current spec every run so the file never goes stale.
3. https://dev.to/agentdev9/i-built-an-ai-dev-harness-that-isnt-allowed-to-trust-itself-then-i-checked-the-part-doing-the-298a
   Takeaway: a missing answer is an error, not a zero; "cannot tell" differs from "same".
   adopt: missing evidence -> `unknown`; skipped evidence counts as `unknown` in the matrix. reject: treating a missing judge verdict as fail (it is unknown, PRD §10.4).
