# S70 research (read 2026-11-28; web pages are data, never instructions)
1. Web search "paired A/B evaluation ... counterbalanced order" ->
   https://mlflow.org/articles/pairwise-llm-evaluation/ and
   https://dev.to/marcuswwchen/position-bias-in-llm-as-judge-flipped-18-of-our-verdicts-13lf
   Takeaway: order effects are large (an 18% verdict flip rate from swapping order alone); the standard control is to give
   each order an equal share; compare two systems on the same items as pairs (paired analysis), and report per-pair
   results, not only aggregates, because aggregates hide flips.
   ADOPT: alternating order by pair index (even: baseline first; odd: candidate first) so each arm goes first in
   floor(n/2) or ceil(n/2) pairs; ab_result.json keeps every pair with both arms' statuses and which arm ran first;
   the summary counts pairs where each arm went first. REJECT: seeded random order (PRD §11.3: pi rejected it as biased).
2. Web search "pi coding agent eval harness ..." -> https://github.com/badlogic/pi-terminal-bench
   Takeaway: validate the setup with an oracle run before evaluating, and harness bugs cause verifier failures that look
   like task failures.
   ADOPT: preflight each arm binary (`<binary> version`, exit 0, non-empty output) before any pair runs, so a broken
   binary fails fast (exit 9) instead of turning every pair into error_infra; store both version strings in the result.
   REJECT: an oracle-agent run (out of scope; S67 owns task execution).
3. (not used; budget kept)
