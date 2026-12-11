# S02 spec review (spec-reviewer, fresh context)

VERDICT: pass (0 block, 0 major, 11 minor)

| id | severity | resolution |
|---|---|---|
| F01 | minor | fixed: §4 says the tokens are literal text; S03 names its own constants |
| F02 | minor | fixed: R12.4 states the literal "already blank" rule; T17 gains `"\n"`, `"a\r\n\r\n"`, whitespace-only rows; E24 |
| F03 | minor | fixed: R04.7 + T04b (FileExists error path), E23 |
| F04 | minor | fixed: T10 adds a counting wrapper (one WriteFile, no AppendFile) |
| F05 | minor | recorded in D40: the two extra test files of owned files sit outside the 08-workflow Owns cell; feature-workflow should add them |
| F06 | minor | fixed: raw-errors source is project_repository.go:46-50; D18 kept only for init exit 1 |
| F07 | minor | fixed: copies cites agent_profile.go:8-9 |
| F08 | minor | fixed: OQ1/OQ4 name the limit; E22 + a T20 case pin it |
| F09 | minor | fixed: R12.7 in EARS form |
| F10 | minor | fixed: R12.3 precondition (paths hold no `` `: ``) |
| F11 | minor | fixed: E16 no longer claims an on-disk property T08 cannot show |

No block/major finding, so no second review round was needed; check_spec.sh re-run after the fixes: ok.

## Amendment review · D28 (2026-12-11, spec-reviewer, fresh context, one round)
Verdict before fixes: fail (0 block, 1 major, 6 minor). D41 (raw cause) and D43 (accepted gap) judged sound.

| id | severity | resolution |
|---|---|---|
| F01 | major | `FORGE.md.tmp` link followed by `WriteFile` (local_file_store.go:51-52): R04.10 narrowed to the FORGE.md link, E35 + OQ12 added, left OPEN for the human (D45) as the reviewer advised; fix is in `WriteFile`, outside the Owns entry |
| F02 | minor | fixed: D28 row says "error wording refined by D41"; D41 appended as "refines D28" |
| F03 | minor | fixed: §8 says S05 E17/OQ2/§8 are stale and must be re-specified; real-services test asked of S05 |
| F04 | minor | fixed: R04.8 covers a failed link check on the finds; T29 maps to R04.8 too |
| F05 | minor | fixed: T27 maps to R04.12 (fake given to the constructor as a plain FileStore) |
| F06 | minor | fixed: T31 e2e row handed to S06 |
| F07 | minor | fixed: cites local_file_store_test.go:198-200 |

check_spec.sh re-run after the fixes: ok. No second review round (one round requested).

## Amendment 2 review · D29 (2026-12-11, spec-reviewer, fresh context, two rounds)
Round 1 verdict: fix (0 block, 1 major, 7 minor). Round 2 verdict: pass (0 block, 0 major, 4 minor, all fixed).

| id | severity | resolution |
|---|---|---|
| R1-F01 | major | fixed: `os.CreateTemp` + `Chmod` ignored the umask (against D29 "file mode"); now exclusive `os.OpenFile(..., O_WRONLY\|O_CREATE\|O_EXCL, filePermission)` on a `crypto/rand.Text` name, so the umask applies as today (D46) |
| R1-F02 | minor | fixed: T33 compares with a reference file created with `filePermission`, so it holds under any umask |
| R1-F03 | minor | fixed: T35 closed-file row; the untested step-3 removal recorded (E46, D47) |
| R1-F04 | minor | fixed: R04.14 excludes the target itself (T09 writes `claims.jsonl.tmp`) |
| R1-F05 | minor | fixed: D46–D49 appended; row 12 points at the callers paragraph |
| R1-F06 | minor | fixed: OQ17 + D49 OPEN (`AppendFile` link at a log path) |
| R1-F07 | minor | fixed: "40 non-test files incl. memory store + 2 fakes"; :187-218 |
| R1-F08 | minor | fixed: skip rows listed; T34 never skips |
| R2-F01 | minor | fixed: the temp name is `.write-<rand.Text()>.tmp`, independent of the target's name, so long adopted or copied names are not cut short (E44) |
| R2-F02 | minor | fixed: D47 records that the step-3 removal has no disk test; T35 says what the closed-file row proves |
| R2-F03 | minor | fixed: T35 asserts `*os.LinkError` (rename) and `fs.ErrPermission` + `*fs.PathError` Op "open" (exclusive open) |
| R2-F04 | minor | fixed: D49 split. D48 = Owns widening (source D29); D49 = AppendFile OPEN |

check_spec.sh re-run after each round: ok.
