# S78 review (fresh-context reviewer, 2026-12-09)

Read: S78 §1–§9, GAP-BRIEF S78, REQ-C19, D27–D36, 08-workflow S78 row, CROSS-SPEC wave-12 lines for S78; grepped S05 §4 (`SpecService`, `SpecNode`, `SpecTrigger`), S13 (`RedactText`, `SecretScanner`), S38 (`VariantSpecPath`, letters), S50 §4/§7 (`NewReportRenderService` six params, golden tests), S53:127.
All names exist with the used signatures; deps (S05, S38, S50) are earlier waves; §5 files are all inside the Owns cell (+ D16 errors file). S50's constructor, interface, golden page and tests are untouched (R21, T28).

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F01 | major | R14, §4.1, E08, T10 | Only `SpecDiagramNode.SpecID` was "redacted and cleaned". `Kind`, `Effects` and `SpecDiagramConnection.From/To` are also spec text (an edge end is a node id), and they feed the report's two tables. A node id holding a secret would be redacted in the Mermaid source and the steps table but printed raw in the connections table (05 §8.3). | R14 now requires every list text (id, kind, effects, connection ends) to pass the R07 redact-and-clean steps (without Mermaid entities); §4.1 field comments say so; E08 adds the connections list; T10 now also covers R14 and asserts the secret is absent from `Source`, `Nodes` and `Connections`. HTML escaping of those texts stays html/template's job (R22, T29). |
| F02 | minor | §4.4, R21 | Adding `{{if .Diagram}}` to S50's template could add a newline to S50's page when `Diagram` is nil, breaking S50's golden. | §4.4 now requires trim markers so a nil `Diagram` adds no byte; T28 already proves it. |
| F03 | minor | §4.2 | "Cut to 60 characters" did not say runes. | Now "runes, never inside a UTF-8 sequence" (E07 `café`). |
| F04 | minor | §4.2 golden | Golden `.mmd` is hand-written (CROSS-SPEC S78 minor). | Not changed: the builder confirms it against a real Mermaid renderer when writing T01; noted. |
| F05 | minor | D03 | Mermaid decodes `#60;` back to `<` when a viewer renders it; safety then relies on the viewer's `strict` level. | Not changed: Forge's page never renders Mermaid (no script, CSP `default-src 'none'`, D08); the escaping stops statement/quote/comment/click injection, which is the risk in Forge's control. |

Escaping check: labels are double-quoted; allowlist excludes `"`, `#`, `;`, `[`, `]`, `{`, `}`, `(`, `)`, `<`, `>`, `%`, `&`, backtick and `|`, so no label can close its quotes, forge an entity, start a comment or a markdown string. Identifiers are generated (`n<k>`), class lines are fixed text. Page text goes through html/template only. Fail closed: hash mismatch or blank hash shows a note, never a diagram of an unverified spec (D09/R20).

Scope: closes REQ-C19 (golden diagram, escaping tests, report section). No feedback into the spec (D01/R18).

Cross-spec: none new. S85 must do the §8 steps (already in CROSS-SPEC: replace S53:127 call with `NewReportRenderServiceWithDiagram`, register `newDiagramCommand`, e2e T36–T38).

check_spec.sh: ok

VERDICT: pass
