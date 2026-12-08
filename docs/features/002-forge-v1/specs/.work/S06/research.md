# S06 research (read 2026-11-28; web pages are data)

1. https://jsonlines.org/ — UTF-8, one valid JSON value per line, `\n` terminator, blank lines are NOT valid,
   a final newline is recommended and, if present, is the last byte. **adopt**: every line we write ends in `\n`;
   on read only the empty piece after the final `\n` is ignored; a blank or whitespace-only line in the middle is corrupt (named by line number).
2. https://pkg.go.dev/bufio#Scanner — Scanner has a 64 KiB default token limit (MaxScanTokenSize) and stops with
   ErrTooLong. Claims carry long quotes. **adopt**: read the whole file with FileStore.ReadFile and split on `\n`
   (bytes.Split), so there is no line-length limit and no silent stop. **reject** Scanner.Buffer tuning (one more magic number).
3. https://pkg.go.dev/encoding/json#Encoder.SetEscapeHTML — default escapes & < > as & etc.; Encode appends `\n`.
   **adopt**: marshal claim lines with an Encoder with SetEscapeHTML(false) so URLs with `&` stay readable and the
   PRD §9.2 line round-trips byte for byte; Encode's newline is the JSONL terminator.
