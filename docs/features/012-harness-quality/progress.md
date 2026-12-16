# Progress: feature 012 (append only)

Live spend running total: see the last line that says `live spend`.

- 2026-12-17 · setup · done · branch, docs commit, `npm ci` in sidecars/typescript, Python 3.12 venv at ../harness-cli-worktrees/.venv-012 (put its bin first in PATH for every check)
- 2026-12-17 · ledger · done · rows extracted from S01 to S11 by three reader agents
- 2026-12-17 · slice-01 · done · true cost: run and session cost from tokens and list prices, unknown and legacy cost kept apart, price list downloaded at login; live proof not run (validator)
- 2026-12-17 · slice-01 · validation fixes · 7 findings handled: real cost from OpenRouter's answers, cost of early ends, span prices and the new monitor limit (D40), unknown for a missing session record; five live runs within 1.3 percent, a repeated page read 23 percent too low (D52)
- 2026-12-17 · slice-01 · live spend · about 0.003 USD
