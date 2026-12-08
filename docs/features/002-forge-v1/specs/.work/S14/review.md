# S14 review (fresh context)

Checked against 05 §3/§6/§7/§8, 06-contracts §1 (`forge recipes list|show`), §2 (`forge.lock` *(root)*), §3 and §5 S14,
08-workflow S14 row (wave 2, dep S04 wave 1), REFINEMENTS S14 and S02 (REVIEW FLAG: yaml.v3 used directly), S02 §4
(`decodeYAMLStrict`, `encodeYAML`, `ErrEmptyYAMLDocument`), S05 §4 hash form, and CROSS-SPEC.md (S14 line from R1).
§5 stays inside Owns (+ built note). Matcher hand-checked on the three PRD §12 requests: each scores 4 for its own recipe and 0 for the others.

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F01 | major | R07, D13, §4.1, §4.4, §4.6, T03 | Hash form `sha256:<hex>` differs from S04, S05 and S27 (bare 64 lowercase hex). CROSS-SPEC R1 settled on bare hex. | `ContentHash` and `forge.lock` `hash` are now bare lowercase hex, with no prefix. The lock example, the `show` layout and T03 are updated. |
| F02 | major | D02, §4.4, §5 #6 and #8, E03, T15 | REVIEW FLAG (S02): S14 called yaml.v3 directly (`KnownFields(true)`) and wrote with its 4-space default, which duplicates S02's codec and breaks "one way". | Front matter and lock now use S02's `decodeYAMLStrict`. The lock is written with `encodeYAML` (2-space), and the §4.4 example is re-indented. E03 covers empty front matter (`ErrEmptyYAMLDocument`). T15 asserts the 2-space shape. |
| F03 | minor | D08, D09 | Cites S25 (a later wave) as a source. S14 does not depend on it; S25 must accept S14's leverage range 0–89 and the `intent_field` shape. | Left. No dependency inversion: the rule is S14's own. |
| F04 | minor | R15 | A new Forge build that changes a recipe's bytes without bumping its version makes every existing pin a conflict (exit 4). This fails closed, but authors must bump the version on every content change. | Left; S56 and S60 own updates. Worth one line in the built note. |

VERDICT: pass
