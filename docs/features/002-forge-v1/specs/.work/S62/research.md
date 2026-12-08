# S62 research (2026-11-28)
1. Search "automated program repair LLM agent loop repeated identical patch detection" → https://arxiv.org/html/2506.18824v1 (Understanding SWE agents)
   and https://arxiv.org/pdf/2510.18327 (InspectCoder), read 2026-11-28. Failed repair trajectories show repeated identical actions; InspectCoder keeps a
   history of earlier patches and stops on pass or max attempts. ADOPT: keep a hash of every body tried per node (including the starting body);
   an identical answer stops the loop as `repeated_fix`; hard try cap as backstop.
2. https://www.alphaxiv.org/abs/2607.24604 (Looping Is Not Reliability, read 2026-11-28) — forced extra revisions can lower current correctness;
   feed state-bound evidence. ADOPT: each try gets the failures of the latest report only (state-bound), plus the list of earlier attempts' outcomes.
   REJECT "keep best-so-far body": Forge has no total order between different failures; the blocked report keeps every attempt's hashes instead (Q).
