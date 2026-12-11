# S05 cases

## EARS (feature requirement ids, sub-numbered)
Phase decorator (R12):
- R12.1 WHEN CompletePhase(phase) is called THE SYSTEM SHALL call inner.CompletePhase(phase) once, first.
- R12.2 IF inner fails THEN return the same error value, no index call, no log.
- R12.3 WHEN inner succeeds THE SYSTEM SHALL call AddIndexPointsForPhase(phase) once, then return nil.
- R12.4 IF AddIndexPointsForPhase fails THEN one warn log (const, phase, error), return nil (D18).
- R12.5 Other 7 methods pass through unchanged, no index call, no log.
- R12.6 With the real PhaseService + real ForgeIndexService: intake completed → intent point in FORGE.md once; no FORGE.md → none created (D19); FORGE.md store failing → phase passed in state.json, nil, warn.
Profile decorator (R08, R09, R07):
- R08.1 inner first; inner error → ("", same error), no read.
- R08.2 four names (exact, case-sensitive constants) + non-blank text → prompt + "\n\n" + open tag + "\n" + neutralised + "\n" + close tag + "\n" + data line (D21 literal).
- R08.3 other names → inner prompt, no read.
- R08.4 neutralise: ToValidUTF8 then one left-to-right pass replacing `<project_index` / `</project_index` (ASCII any case, lowerCaseASCII) with `[tag removed]`; final prompt holds one open and one close tag.
- R08.5 GetProfile, ListProfiles, GetToolCatalog pass through.
- R08.6 read on every call; no state beyond the three fields.
- R09.1 "" or whitespace-only text → inner prompt byte for byte.
- R09.2 read error → one warn (const, profile, error), inner prompt, nil.
- R07.1 no length check, warning or truncation (300 lines, 1 MiB inlined whole).

## Edge cases (checklist: empty/blank/long/unicode; missing/unreadable; twice; failure halfway; unknown values; wrong state; exit codes; paths; time)
Safety (prompt injection through a user-edited FORGE.md): early close tag; case/attribute/space-after variants; `<project_indexes>` over-match; nested rebuild attempts; whitespace-inside, fullwidth, zero-width variants (not covered by D21 → OQ1); fake data line / "ignore the instructions above" / `<system>` text (data, not filtered; Risk 1); non-ASCII letters with different lowercase byte length before a tag (İ, Ⱥ, Kelvin K); invalid UTF-8; symlinked FORGE.md pointing at a denied or secret file (OQ2); secrets pasted in FORGE.md (never logged).
Other: missing / empty / whitespace / unreadable FORGE.md; 300 lines and 1 MiB; CRLF; non-builder profile names incl. "" and "Builder"; inner prompt error; edit between two runs; inner phase errors (not running, gate, unknown, save); index read or write failure; missing FORGE.md at phase; monitor phase; same phase twice; parallel agent runs (stateless); interviewer has no tools but gets the file; prompt ending in "\n"; update-workspace App (S06); time: none.

## Test plan → spec §7 T01–T17.

## Open questions → spec §9 OQ1–OQ9, recorded as D70 (defaults) and D71 (safety limits for the human).
