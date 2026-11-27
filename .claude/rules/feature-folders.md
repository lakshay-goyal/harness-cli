---
paths:
  - "docs/features/**"
---

# Feature folder rules (the hand-over contract between skills)

- Each file in `docs/features/<NNN>-<slug>/` is **owned by one skill** (see `docs/features/README.md`).
  Only that skill writes it. Other skills read it.
- A file that still contains `PLACEHOLDER` has not been written yet. A stage is done when its file has no marker.
  Check with `.claude/scripts/stage_status.sh <folder>`.
- `progress.md` is **append-only**. Every skill adds one line when it finishes:
  `- YYYY-MM-DD HH:MM · <skill> · done|blocked|skipped · <one-line summary>`
- `decisions.md` is **append-only**. Every decision or assumed default gets an id:
  `- D<nn> · YYYY-MM-DD · <decision> · source: <answers.json Qn | default | RFC | code path:line> · by: <skill>`
- Every fact about current code is cited as `path:line`. Something without a source is an open question, never an invented decision.
- IDs: requirements `R01…` (02-requirements.md), questions `Q01…`, specs `S01…`, test rows `T01…`, findings `F01…`.
- Never hand-edit a spec after `feature-spec` wrote it, or a test manifest after `feature-tdd` wrote it. Re-run the owning skill instead.
