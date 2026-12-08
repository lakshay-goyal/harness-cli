# S05 review (fresh context, stage 6)

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F01 | major | §3 D02, §4.2, §5 row 8 | The repository described its own yaml.v3 decoder (`KnownFields(true)`, one-document and empty checks). S02 (dependency, wave 0) already ships `decodeYAMLStrict` / `encodeYAML` in the same package; writing a second decoder breaks "one way to do a thing" and drops S02's alias-bomb guard. | D02 now uses S02's codec for reading and writing; §4.2 maps `errors.Is(err, ErrEmptyYAMLDocument)` → `the file is empty` and `errors.Is(err, ErrMultipleYAMLDocuments)` → `<path> must hold exactly one YAML document`, so the §4.6 expectations for `broken_empty.yaml` / `broken_two_documents.yaml` and E02 are unchanged; §5 row 8 names `yaml_codec.go` (S02). |
| F02 | major | §3 D17, §9 | D17 cited `06-contracts.md` §5 S05 as the source for a separate `SpecValidationProblem`, but that contract says the opposite (`ValidateSpec(path) ([]models.ValidationProblem, error)`, "defined by S04, reused by S05"). The real source is SPEC-NOTES S05 + the no-dependency-inside-a-wave rule. An unrecorded contradiction with 06-contracts. | D17 re-sourced (SPEC-NOTES S05; 05 §3.1) and states it overrides the 06 line; new Q13 records that the 06-contracts row is stale (06 files are not edited by specs). Downstream users (S34, S38, S59, S64) call `CheckSpec` and only read `Path`/`Message`, so they are unaffected. |
| F03 | minor (decided) | §3 D05, §4.3, Q10 | REFINEMENTS hash flag. S05 = bare 64-char lowercase hex (sourced to PRD §10.6); S27 Q09 agrees. | Kept bare hex. cross-spec: S14 (`ContentHash`, `forge.lock`) and S60 (`BaseHash`) must use bare hex; S21's `VerifyReport` example `"spec_hash": "sha256:9f2c"` must be bare hex. |
| F04 | minor | §4.3 | `canonicalSpecJSON` duplicates S04's `canonicalIntentJSON` (same wave). Distinct names, compiles. | Left for a later clean-up. |
| F05 | minor | §2 R22 | `--file` rejects `..` and absolute paths but not a symlink inside `FORGE_DIR` pointing out. | Left: read-only command on the user's own tree; agent writes are gated by S08. |

Checked and consistent: model refines 06-contracts §5 S05 (kinds, effects, `Edges [][2]string`, `NodeVerify.Evals` → `eval_set`) with the declared additions; all 25 testdata files exist in `.work/S05/appendix/testdata/` and every fixture name later specs use (S12, S23, S52 …) is among them; exit codes 1/2/3 match 06-contracts §3; errors only in `apperrors/spec_errors.go`; §5 files within the S05 Owns cell; e2e rows T28/T29 handed to S11 and listed in S11 R07; structural-only validation leaves graph/policy rules to S12/S23 (D07); secrets are names only in the DTO (05 §8.3).

check_spec: ok

VERDICT: pass
