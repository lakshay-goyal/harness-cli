# S02 review (fresh context, stage 6)

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F01 | minor (cross-spec) | §3 D13, §4.6 | D13 says wave-1 configs "then do not each write a copy". They do: S07 §4.6 has a private `readTrimmedEnvOrDefault` and hand-checks `FORGE_CORE` (duplicates `readChoiceEnvOrDefault`, same "must be one of …" text); S18 has `readTrimmedJudgeEnvOrDefault`; S09 parses `FORGE_SIDECAR_TIMEOUT` itself through an injected `lookupEnvironment` (S02's readers call `os.Getenv` directly, so S09 cannot reuse them). Names differ, so it compiles; behaviour differs (S07/S18 trim spaces, S02 does not). | Not fixed here (other owners). cross-spec: S07 should use `readChoiceEnvOrDefault` for `FORGE_CORE` and drop the "S02 may change" reason (S02 is fixed in wave 0); S18 likewise for `FORGE_JUDGE`; S09 may keep its injected lookup but should match S02's "must be a positive duration such as 30s" reason. Trimming: pick one rule (S02 = no trim) and align S07/S18. |
| F02 | minor (cross-spec) | §4.5 | S14 D02 / §5 row 6 decodes `RECIPE.md` front matter and `forge.lock` with `gopkg.in/yaml.v3` + `KnownFields(true)` directly, and its example says "indentation is yaml.v3's default" (4), while S02's `encodeYAML` uses 2. Same package (`repositories`), so S14 can and should call `decodeYAMLStrict` / `encodeYAML`. S04 D02 and S05 D02 also describe a hand-rolled `KnownFields` decoder (checked in their own reviews). | cross-spec: S14 must decode with `decodeYAMLStrict` (gets empty/multi-document errors for free) and write `forge.lock` with `encodeYAML` (indent 2). |
| F03 | minor | §4.4 | `services.ErrNilTask` is a plain sentinel in `internal/services`, which D16 says never holds typed errors. It is a programming-error sentinel returned raw (like `storage.ErrNotDirectory`), exit 1 through `ExitCodeFor`'s default, and the calling service wraps it. | Left: not a domain failure; acceptable as a raw sentinel. Reviewer of the build should confirm callers wrap it. |
| F04 | minor | §7 T36 | R20 is proven by a manual script run pasted into the built note, not an automated test. | Left: the script is bash and the repo has no shell-test harness; T37 (`make verify`) covers the NOT RUN path automatically. |
| F05 | minor | §4.6 | Shared readers have no injectable lookup, so specs needing fake environments (S09) must use `t.Setenv` or roll their own. | Left; `t.Setenv` works for every reader. |

Checked and consistent: §4 matches 06-contracts §3, §4 (`FORGE_PROJECT_DIR`), §5 S02 (AppendFile/ListFiles/DeleteFile, RunBounded, runCommandForTest, ProjectFileStore); REFINEMENTS item "runCommandForTest passes empty non-nil args" is R19/D16/E26/T30; §5 files are all inside the S02 Owns cell; T39 handed to S11 and S11 R07 lists it; S11 D09 relies on `test-race` (R21/D20) — present; goroutines only in `RunBounded` (ADR 0005, see S01 review F01).

check_spec: ok (unchanged)

VERDICT: pass
