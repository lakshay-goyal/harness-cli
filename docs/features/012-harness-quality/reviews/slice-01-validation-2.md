# Second validation of slice 1 (ac20584): 1 blocker, 1 major, 6 minors

Worktree `../harness-cli-worktrees/012-01-true-cost`. Live cost of the validation: 0.0242 USD.
Pass: S08-004, 005, 013, 079. Partial: S08-007 (search fees missing from the explanation). Fail: S08-076.

| Id | Severity | Problem | Evidence | Fix |
|---|---|---|---|---|
| V01 | blocker | The fee of a web search (about 0.007 USD each) is missing from the cost | Forge / OpenRouter: 0.000430 / 0.007435, 0.000869 / 0.014914, 0.000363 / 0.007319 | D66 |
| V02 | major | Page reads miss the 5 percent goal in 5 of 7 runs: the helper call has no cost field and is estimated | -39.5 percent once (helper at another provider), about -5 percent four times, +4.1 and -0.6 percent | D66 |
| V03 | minor | A known cost under half a cent prints "$0.00" (`cost_text.go`) | normal case with cheap models | "<$0.01" |
| V04 | minor | Cost 0 for a paid model is taken as real | fake server | Treat as not reported, unless the list price is 0 |
| V05 | minor | After one run with unknown cost, every later run of the session shows unknown for itself | fake server | The run keeps its own cost; only the session total stays unknown |
| V06 | minor | Estimate, then real: the session total contains the estimate but says `openrouter_cost` | fake server | The total keeps the estimate mark |
| V07 | minor | A finished answer that passes the token budget only with its last numbers is reported as a budget stop | fake server | Keep the finished answer, record the overrun |
| V08 | minor | Agent SDK products still make the paid title call | product run | Set the same variable in the product |

Not reachable today: two models in one main loop put all tokens under one model. Keep a unit test that gives "unknown" there.
Not run: lint, race, cover, a full research run.
