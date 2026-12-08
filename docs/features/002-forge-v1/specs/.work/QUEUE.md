# Writer queue (≤ 6 agents at once, 2 specs each, fresh agents resume from .work/Sxx/)
done: S03 S24 S25 S06 S07 S08 S09 S13 S14 S04 S05 S10 S12 S01 S02 S15 S16 S19 S21 S22 S23 S17 S18 S26 S27 S31 S32 S29 S30 S35 S37 S33 S34 S42 S43 S40 S41 S38 S39 S44 S46 S47 S48 S49 S50 S51 S52 S54 S55 S56 S57 S58 S59 S60 S62 S63 S64 S65 S66 S67 S69 S11 S20 S28 S70 S72 S36 S45 S53 S61 S68 S71 S73 (ALL 73 WRITTEN; check_waves 0 problems)
running: (none — all 73 written)
queued (in order): (none)
then: wiring (S11 S20 S28 S36 S45) · (S53 S61 S68 S71 S73) → check_waves.py → reviewers (one per ~2 waves, ≤ 6) → fixes

# Review queue (fresh-context reviewers, ~5 specs each, ≤ 6 agents total at once; brief: REVIEWER-BRIEF.md)
done: R1 S01–S05 (pass ×5) · R2 S06–S10 (pass ×5) · R4 S17 S18 S19 S21 S22 (pass ×5) · R3 S12–S16 (pass ×5) · R5 S23–S27 (pass ×5) · R6 S29–S33 (pass ×5) · R7 S34 S35 S37 S38 S39 (pass ×5) · R8 S40–S44 (pass ×5) · R9 S46–S50 (pass ×5) · R11 S57 S58 S59 S60 S62 (pass ×5) · R10 S51 S52 S54 S55 S56 (pass ×5) · R13 S69 S70 S72 (pass ×3) · RW1 S11 S20 S28 S36 S45 (pass ×5) · R12 S63–S67 (pass ×5) · RW2 S53 S61 S68 S71 S73 (pass ×5) · late fixer S07 S09 S26 S34 S41 S01 S39 (pass) — 73 of 73 reviewed
running: (none) — D25/D26 fixer done; final check_waves 0 problems; 73/73 reviews VERDICT pass
(re-cut: wiring specs reviewed last, together, since they depend on every REFINEMENTS entry)
queued: RW2 S53 S61 S68 S71 S73 (+ CROSS-SPEC S53 items) → final fixer pass for already-reviewed specs (S09 transcript, closeout 06-contracts rows) → check_waves → report
(usage limit hit 2026-11-28; R10–R13 + RW1 were running — on resume check .work/Sxx/review.md for VERDICT lines)
cross-spec fixes collected from reviewers go to a final fixer pass.
