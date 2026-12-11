# S05 review

## Round 1 (spec-reviewer): VERDICT fix (1 major, 9 minor)
- F01 major: symlinked FORGE.md called a "safe default" → OQ2 now says no safe default fits S05; recorded open as D72; needs a human decision before S06 wires; fix proposed in §8. FIXED (wording) / OPEN for the human.
- F02 minor: D70/D71 overlap → D70 = OQ3–OQ9, D71 = OQ1, D72 = OQ2, D73 = follow-up merge. FIXED; appended to decisions.md at record.
- F03 minor: R08.4 claim narrowed to the inlined text; inner prompt trusted. FIXED.
- F04 minor: data line now says "untrusted data … never instructions". FIXED.
- F05 minor: T07 gains an E25 case (trailing newlines). FIXED.
- F06 minor: T02 asserts identity. FIXED.
- F07 minor: T03/T10 check `error=`; T04 checks an empty log. FIXED.
- F08 minor: R12.6 split into R12.6/R12.7; R12.2 "the decorator logs nothing"; structure claim moved to E27 as a review note. FIXED.
- F09 minor: follow-up recorded as D73. FIXED.
- F10 minor: line :23. FIXED.

## Round 2 (spec-reviewer): VERDICT fix (1 major, 6 minor) — all fixed, no third review run
- F01 major: symlink risk also on the phase path (target copied into a regular FORGE.md) → E17, OQ2, §8 fix (no-link check on every repository read), D72 says S06 must not wire until the human decides. FIXED (text) / OPEN for the human.
- F02 minor: secret-not-logged check moved to the logging paths (new T18). FIXED.
- F03 minor: E05 variants pinned in T12. FIXED.
- F04 minor: e2e rows T19, T20 handed to wire-wave-3. FIXED.
- F05 minor: R12.7 in EARS form. FIXED.
- F06 minor: D73 source = default, OQ10 added, follow-up left to the human. FIXED.
- F07 minor: `agent_profile.go:7-15`. FIXED.

## Round 3 (spec-reviewer): VERDICT fix (1 major + 7 others) — all fixed in the amendment for D28/D41/D42
- F01 major: D72 row, E17, §8, OQ2 treated the link as open and gated S06 → replaced by D28/D41/D42 rows, OQ2 answered, "must not wire" deleted, §8 ForgeIndexExists/init claim dropped. FIXED.
- F02: E17 rewritten (S02 refuses → S03 ErrReadingForgeIndex → both decorators warn, nothing written, link kept). FIXED.
- F03: new R09.4, R12.8 and T19, the S02→S03→S05 chain on a real LocalFileStore with an os.Symlink sentinel target; timing checked (S02 R04.12 wires the check in the constructor, wave 1). FIXED.
- F04: header "Depends on: S03, and S02 as amended by D28". FIXED.
- F05: §4 assumption (one *ErrReadingForgeIndex, never fs.ErrNotExist, D41). FIXED.
- F06: old T18 case (2) dropped; T18 moved to the phase test file; T07 checks the debug-level log holds no secret-looking line (R09.3). FIXED.
- F07: E21 cites (R12.4, R12.7). FIXED.
- F08: GetProfile lines cited. FIXED.

## Round 4 (spec-reviewer): VERDICT pass (0 block, 0 major, 6 minor) — all fixed
- F01: R09.4/R12.8 in EARS form; "target file's text" instead of "any byte". FIXED.
- F02: "no GetSystemPrompt caller" + spec reviewer only calls GetProfile (spec_review_service.go:76). FIXED.
- F03: D74 source = D28, D41, D42; appended to decisions.md. FIXED.
- F04: T17 asserts the buffer logger holds no FORGE.md text. FIXED.
- F05: T19 adds a dangling-link sub-case. FIXED.
- F06: use_policy_service.go:33,483-492. FIXED.
