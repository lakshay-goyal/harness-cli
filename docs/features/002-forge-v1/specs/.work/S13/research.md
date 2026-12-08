# S13 research (read 2026-11-28)

1. https://github.com/Yelp/detect-secrets — Base64 entropy limit 4.5, hex 3.0; filters `is_prefixed_with_dollar_sign`, `is_likely_id_string`; templated `${...}` excluded.
   adopt: skip `$NAME`/`!cmd` reference values. reject: hex-entropy rule (would redact sha256 spec hashes Forge logs); 4.5 limit is too high for 32-char tokens (local calibration below).
2. https://pkg.go.dev/log/slog — wrapping handler: WithAttrs returns new handler with attrs; WithGroup("") returns receiver; Handle must Resolve LogValuer values (Value.Resolve); build a fresh record with NewRecord + Record.Attrs rather than mutating a shared one; ReplaceAttr also sees `msg`.
   adopt: NewRecord(time, level, msg, pc) + walk Attrs; redact attrs passed to WithAttrs before forwarding; Resolve before redacting; recurse into groups. reject: ReplaceAttr (only available on built-in handlers; we wrap any handler).
3. https://raw.githubusercontent.com/gitleaks/gitleaks/master/config/gitleaks.toml — prefix rules: anthropic `sk-ant-…`, openai `sk-proj-…`, `ghp_` 36, `github_pat_`, AWS `AKIA|ASIA…[A-Z2-7]{16}`, slack `xox[bpe]-`, GCP `AIza[\w-]{35}`, stripe `(sk|rk)_(test|live|prod)_`, PEM `-----BEGIN … PRIVATE KEY-----`, JWT `ey….ey….…`; generic keyword rule entropy 3.5; allowlist `$VAR`, `{{ }}`, placeholders.
   adopt: prefix list (slightly looser lengths so truncated keys are still caught; fail closed); keyword-assignment rule with `$`/`!` allowlist. reject: per-rule entropy on prefix rules (prefix alone is strong evidence).

Local calibration (python, 2000 random base62 strings): high-entropy rule = run of `[A-Za-z0-9+=]` length ≥ 32 with upper+lower+digit and Shannon entropy ≥ 4.2 bits/char flags 98.9% of 32-char and 99.95% of 40-char random keys, and none of: repo paths, long Go test names, sha256 hex, UUIDs, run ids, model names.
