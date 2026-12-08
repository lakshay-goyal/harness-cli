# S06 cases (compact; the spec §2/§6/§7 is the full form)

## EARS (→ spec R01–R18)
append claims (one AppendFile, HTML not escaped, schema_version 1) · empty append = no write · append failure raw, no partial ·
find claims in file order, missing version → 1, final empty piece ignored, CRLF ok · missing file → empty list ·
corrupt line (blank, bad JSON, not object, null, blank id, negative version) → ErrResearchFileCorrupt with line number, never skip ·
version > 1 → ErrUnsupportedResearchVersion · other read failure raw · replace = one atomic WriteFile, empty → empty file ·
PRD §9.2 line round-trips byte for byte · reference/gaps save pretty JSON v1, [] for nil lists, caller value unchanged, find, missing → fs.ErrNotExist ·
corrupt/unsupported reference/gaps · nil save → ErrInvalidInput · brief bytes atomic · write failure raw, old file kept ·
typed errors exit codes · testutil fixtures round-trip.

## Edge cases (edge-case-finder checklist)
empty/unicode/very long (200 KB quote) · missing file · corrupt JSON, BOM, `null`, `[]`, blank middle line, CRLF, no final newline ·
old/new schema version (0/missing on claims ok, missing on gaps corrupt, 2 unsupported, 1.5 corrupt) · same append twice = duplicates kept
(ID uniqueness belongs to S30) · append failure halfway → no partial (AppendFile contract S02) · write failure → previous file kept ·
nil save argument · URL with & < > · time: CheckedAt RFC 3339 UTC round-trip with testutil.FixedTime · paths: fixed relative names, no user input.

## Open questions
Q01 nil Save argument → ErrInvalidInput (no panic). Q02 duplicate claim ids not checked by repo (S30/S31 own ids).
Q03 research_errors_test.go is not in Owns → error-method tests live in internal/repositories/research_repository_errors_test.go.
Q04 unknown JSON fields are ignored on read (encoding/json default), not corrupt.
