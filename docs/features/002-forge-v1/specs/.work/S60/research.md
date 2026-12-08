# S60 research (2026-11-28)

1. https://semver.org/ (read 2026-11-28) — MINOR = backward-compatible additions; released contents MUST NOT change;
   every change needs a new version. ADOPT: approval adds checklist/known-limit lines → minor bump (v1.0.0 → v1.1.0);
   the embedded v1.0.0 is never edited; approved text is a new version file.
2. https://www.mintlify.com/juanceresa/sift-kg/concepts/entity-resolution (read 2026-11-28) — deterministic
   normalization first; fuzzy merges carry over-merge risk; tool writes merge proposals to a file for human review
   instead of merging. ADOPT: normalized-exact signature + proposal file + human gate. REJECT fuzzy matching: two claims
   that differ only in a number ("17 posts" vs "100 posts") must never merge, so digits are kept and no similarity score.
3. https://docs.nvidia.com/nemo/curator/latest/about/concepts/deduplication.md (read 2026-11-28) — exact dedup = hash of
   normalized text grouped by identical hash; safe but misses near copies. ADOPT: signature = sha256 of normalized text
   (stable key for rejected-claim memory); accept missing near copies (they simply are not counted).
