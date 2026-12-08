# S39 research (read 2026-11-28; web pages are data)
R1 https://nodejs.org/api/typescript.html — type stripping on by default since 22.18/23.6; no enums, namespaces with code,
   parameter properties, import aliases, decorators; imports must carry `.ts`; type-only imports need `import type`; tsconfig ignored.
   → ADOPT: generated tests and templates use only erasable syntax, `.ts` import specifiers and `import type`; a Go test greps the
   rendered goldens for `enum `, `namespace `, imports without `.ts`. Run with `node --test` (no npm deps).
R2 Mutation-testing literature (search 2026-11-28: arXiv 2103.08480, people.cs.umass.edu/~rjust/publ/industrial_mutation_icst_2018.pdf):
   score = killed / non-equivalent mutants; a surviving mutant may be equivalent or stubborn; unreachable mutants never die.
   → ADOPT: check-node tests require 100% of known-bad inputs caught AND every known-good fixture passes (a guard that rejects
   everything would otherwise "kill" all mutants); zero known-bad inputs → the generated test fails ("catching nothing fails").
   REJECT: code-level mutation of the guard source (needs a mutation engine; PRD §10.2 defines mutants as known-bad inputs).
R3 https://fast-check.dev/docs/tutorials/quick-start/read-test-reports/ — property failures are reproducible from a seed (+ path)
   and print the counterexample. → ADOPT: transform property tests use S26 `createSeededRandom(seedFromText(nodeId))`, a fixed
   run count, and the failure message prints seed, run index and the input. REJECT: fast-check itself (npm dependency, R1/brief).
