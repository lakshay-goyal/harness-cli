# S33 · Design scoring (built)

**What it is.** A pure, deterministic service that scores one spec variant on the six-criterion design rubric
(PRD section 8, phase 2). It has no command, no file, no logger and no I/O. S38 (`forge design`) calls it and writes `score.json`.

**Files by layer**
- `internal/models/design_score.go`: `DesignScore`, `DesignCriterionScore`, `DesignWeights`, criterion names, `MaxDesignPoints`.
- `internal/services/design_scoring_service.go`: `DesignScoringService`, `DefaultDesignWeights`, `NewDesignScoringService`,
  the feature function `ScoreVariant` and the helpers below it, in the order it calls them.
- `internal/services/design_scoring_service_guards.go`: `checkDesignWeights` (no negative weight, sum is 100; `apperrors.ErrInvalidInput`, exit 2).
- Tests: `design_scoring_service_test.go`, `design_scoring_service_criteria_test.go` (30 rows, T01 to T30).

**Rules.** Points are basis points (0 to 10000). Total = (sum of weight x points) / 1 000 000 as one integer sum and one division.
Defaults 30/20/15/15/10/10 (coverage, reliability, best practice, risk and compliance, run cost, human effort).
Unknown never scores well: no cost projection, no budget, no success criteria, nil spec, unknown autonomy and a graph with no start node all lose points.

**Data on disk.** None.

**How to try it.** `go test ./internal/services/ -run 'DesignWeights|DesignScoring|ScoreVariant' -count=1`.

**Wiring (later).** Wire-wave 4 builds `NewDesignScoringService(DefaultDesignWeights())` once in `app.go`; S45 passes it to S38.
