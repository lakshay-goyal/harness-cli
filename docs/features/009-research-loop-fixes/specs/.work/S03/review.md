# S03 review (spec-reviewer, fresh context) · round 1 · VERDICT: fix (2 major, 7 minor) · all fixed
- F01 major: zero verified claims with no judge failure had invented advice. Now decision D09 / D1732 (source: PRD "must not use from_scratch to recover", D1713), named as an R14 exception; the count-0 cause text may stay inside the agent error.
- F02 major: E14/T09 were not checkable. E14 is now exact: after removing "without from_scratch" and "Never use from_scratch", no advice holds "from_scratch"; every advice except noVerifiedClaimsAdvice holds "without from_scratch".
- F03: LoadOrAnalyzeGaps(ctx, input.FromScratch) stated; T03 asserts refresh true.
- F04: network-only advice replaced by quoteCheckStoppedAdvice; the cause text names the network or run-id reason.
- F05: R13 names claims saved only when the facets are done.
- F06: StartPhase/GetIntent/claim-count errors returned bare (D10).
- F07: claimsSaved and claimsTheJudgeCouldNotCheck defined.
- F08: T06/E05 assert calls (S01 T17 proves no researcher call); T13 asserts "Forget all research" never appears.
- F09: T02-T05 name the R15 row they prove.
Round 2: VERDICT pass. F10 test renamed; F11 kept (rows named in tests); F12 accepted by D09.
