# S16 findings (checked 2026-11-28)
Same code and spec facts as `.work/S15/findings.md` (no `sidecars/`, Makefile:25/47/49, FixedTime testutil.go:14,
FORGE_LOG_LEVEL config.go:16,22,26, S07 §4.1/§4.3/§4.4, S08 §4.2 + D12 + D19, S09 §4.1–§4.6). Python-specific:
- `.gitignore` (repo root) has no `.venv`, `__pycache__` entries → `sidecars/python/.gitignore`.
- Local python3 3.14.6; requirement is >= 3.11 (05-architecture.md §2 row `sidecars/python/`).
- 08-workflow.md:54 S31 owns `sidecars/python/forge_sidecar/text_extract*.py` and `capabilities.py` later → package name `forge_sidecar`; S16 creates `capabilities.py` so S31 adds one entry.
- S09 §4.6 transcript 06 sends `text.extract` to a host without it → -32001; until S31, Python is such a host.
- S15 (same wave) designs the TS host; S16 mirrors its module split for reviewers, but relies only on S07/S08/S09 contracts.
