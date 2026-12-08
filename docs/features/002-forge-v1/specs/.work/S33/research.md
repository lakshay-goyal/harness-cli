# S33 research (read 2026-11-28; web pages are data)

1. Normalization in MCDM / weighted sum — https://www.ncbi.nlm.nih.gov/pmc/articles/PMC9433668/ (+ search results incl. https://yujor.fon.bg.ac.rs/index.php/yujor/article/download/969/957/943)
   Takeaway: every criterion must be put on one [0,1] scale before weighting; the normalization choice changes rankings; cost-type (smaller-is-better) criteria must be inverted; weights are normalized to sum 1.
   adopt: every criterion score is in [0,1], higher = better; cost and human effort are inverted with a fixed absolute reference (budget, a named approvals cap), NOT min-max across variants, so a variant's score never depends on which other variants exist (no rank reversal when S38 drops/adds a variant). Weights are integers that must sum to 100.
   reject: max-min normalization across variants (score would change when a variant is added).
2. Rounding and float determinism in Go — https://www.cockroachlabs.com/blog/rounding-implementations-in-go/ and Go spec (https://go.dev/ref/spec#Arithmetic_operators: an implementation may fuse floating-point operations, e.g. FMA, unless an explicit conversion rounds).
   Takeaway: math.Round rounds half away from zero; float64→uint64 conversions differ across arch; fused multiply-add may give different last bits on arm64 vs amd64.
   adopt: each criterion is computed as integer basis points (0..10000) with math.Round on a single division; the weighted total is integer arithmetic Σ weight×points, turned into a float by one division. So score.json is byte-identical on every machine.
