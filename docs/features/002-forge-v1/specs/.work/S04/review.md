# S04 review (fresh context, stage 6)

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F01 | major | §3 D02, §5 row 6 | The repository described its own yaml.v3 decoder (`Decoder.KnownFields(true)`, second `Decode` must be `io.EOF`, empty input check). S02 (a dependency, wave 0) already provides exactly this as the unexported `decodeYAMLStrict` / `encodeYAML` in the same package (`internal/repositories/yaml_codec.go`). Two ways to decode YAML breaks "there is no second way" (AGENTS.md §5) and the codec's alias-bomb and empty/multi-document errors would be re-implemented. | D02 now says decode with `decodeYAMLStrict` and write with `encodeYAML` (2-space indent, matches R02), wrapping every codec error in `IntentDecodeError`; §5 row 6 names `yaml_codec.go` (S02) under "copies". |
| F02 | minor (decided) | §3 D07, §4.3, R18–R19 | REFINEMENTS hash flag: S04/S05 use bare 64-char lowercase hex; S14 (recipes, `forge.lock`), S60 (`BaseHash`) and the S21 report example (`"spec_hash": "sha256:9f2c"`) use `sha256:<hex>`. S27 Q09 already picked bare hex. | Kept bare hex in S04 (matches S05, S27, S29 R30/R33). cross-spec: S14 must store `ContentHash` and the `forge.lock` hash as bare hex (and S60 `BaseHash` follows S14); S21's example `spec_hash` must be bare hex. |
| F03 | minor | §4.3 | `canonicalIntentJSON` (S04) and `canonicalSpecJSON` (S05) are the same algorithm written twice in `internal/services` (same wave, so they cannot share yet). Names differ, so it compiles. | Left; a later clean-up may extract one `canonicalJSON` helper. Same for `intentPrintableText` vs S03 `statusPrintableText`. |
| F04 | minor | §3 D17 | Control characters are replaced in `--json` output too (in the mapper), so JSON consumers never see the stored bytes. Safe (05 §8.2) but differs from S03 D21 (JSON escapes, no replacement). | Left; both are fail-safe. Noted for docs consistency. |

Checked and consistent: models refine 06-contracts §5 S04 with the declared additions (irreversible_actions, `StorageLocation`, `DescribeIntent`, `CheckIntent`, `IntentHash`); `IntentService.ValidateIntent() ([]models.ValidationProblem, error)` signature unchanged; REFINEMENTS items (budget > 0, failure policy required, L3 needs `irreversible_actions` assumption `assumed: false`, schedule text shape-only, `intentPrintableText`) present in R12–R16 / V13–V29; exit codes 1/2/3 per 06-contracts §3; errors only in `apperrors/intent_errors.go`; §5 files within the S04 Owns cell; `yaml:"-"` on `Inputs`/`Outputs` avoids an inline key clash with the file document; rubric paths are relative without `..` (05 §8.5 judge isolation); S29 uses `IntentHash`/`CheckIntent` with these signatures.

check_spec: ok

VERDICT: pass
