# S02 cases

## EARS (feature requirement ids, sub-numbered per behaviour)
- R04.1 WHEN SaveForgeIndex(index) is called THE SYSTEM SHALL write the rendered text to `FORGE.md` at the project store root with one `FileStore.WriteFile` (atomic on disk, local_file_store.go:44-56).
- R04.2 IF WriteFile fails THEN SaveForgeIndex SHALL return the raw store error (S03 wraps it, 06-contracts Errors).
- R04.3 ForgeIndexExists → `FileExists("FORGE.md")`; its error raw.
- R04.4 FindForgeIndexText → text; missing → error matching fs.ErrNotExist; other read error raw.
- R04.5 StorageLocation → filepath.Join(RootDirectory(), "FORGE.md").
- R04.6 ErrWritingForgeIndex / ErrReadingForgeIndex: exit 1, codes, message names path + cause, Unwrap.
- R06.1 Header asset: 11 lines (last blank), each placeholder once, no markers; filled + Save with the state.json point == 05's 15-line template byte for byte.
- R06.2 Block rendering: start marker, fixed heading, one point line each in order, end marker; empty Points → heading only.
- R12.1 FindForgeIndex splits into TextBeforeBlock / Points / TextAfterBlock / HasForgeBlock.
- R12.2 Non-point lines inside the block are dropped; duplicate path → first kept.
- R12.3 Find then Save unchanged → same bytes when the block is already in Forge's rendered form; user bytes outside always identical.
- R12.4 No block → HasForgeBlock false, all text in TextBeforeBlock, Points empty; Save appends the block: a missing final "\n" is added, then a blank line unless one is already there; empty text → block at top.
- R12.5 Pairing: last start-marker line that has an end-marker line below it, closed by the first end-marker line below it; stray markers stay user text.
- R12.6 Marker lines match after trimming surrounding whitespace (spaces, tabs, "\r"); exact case.
- R12.7 Line breaks in Path/Description written as spaces.
- R12.8 No size cap (D07): a 300-line file is read and written whole.

## Edge cases (checklist)
E01 empty file · E02 whitespace-only file · E03 no final newline · E04 CRLF user text · E05 marker with spaces/CRLF · E06 dangling start · E07 dangling end · E08 two blocks · E09 end before start · E10 unicode text (`·`, emoji) · E11 long file > 100 lines · E12 duplicate path · E13 point line variants (indent, no description, missing colon) · E14 missing FORGE.md · E15 read error · E16 write error · E17 project folder with spaces (LocalFileStore) · E18 line breaks in a point · E19 empty Points · E20 idempotent save (twice → same bytes) · E21 relative vs absolute FORGE_DIR: not S02 (path prefix is S03, D20) · E22 time: none.

## Test plan (TDD order) — see spec §7 (T01–T22).

## Open questions (safe defaults) → recorded as D40
OQ1 block pairing with stray markers → last start marker that has an end marker below it, first end below it.
OQ2 separator when appending a block to text without one → ensure a final "\n", then one blank line unless already present.
OQ3 duplicate path inside the block → first kept.
OQ4 marker match → trimmed line equals the marker exactly (case-sensitive); fenced code is not special.
OQ5 header placeholders → `{{project_name}}`, `{{goal}}`, `{{forge_folder}}`, each once; filled by plain replacement in S03 (not S02).
OQ6 line breaks in a point at save → spaces.
OQ7 point line parse → trimmed line starting "- `", path up to the first "`:", description = rest trimmed; empty path → not a point.

## Amendment · D28 (no FORGE.md read through a symbolic link)

Threat (S05 E17, OQ2, D72): a cloned or adopted repo ships `FORGE.md` as a symbolic link to
`.forge/credentials.json`, `.forge/judge/**` or a file outside the project. `LocalFileStore.ReadFile` is
`os.ReadFile` (local_file_store.go:38-39) and follows it: the profile decorator would inline the target into
builder prompts, and the phase decorator would copy it into a regular 0644 FORGE.md. D03 keeps the link at init.

### EARS
- R04.8 IF FORGE.md is a symbolic link (to a file, a folder, or nothing) THEN `FindForgeIndexText` and `FindForgeIndex` SHALL return `storage.ErrSymbolicLink` (not an `fs.ErrNotExist` match) and `""` / `nil`, checked before every read, so the target is never read. S03 wraps it in `ErrReadingForgeIndex` once (D41).
- R04.9 WHEN `ForgeIndexExists` is called and FORGE.md is a symbolic link (also a dangling one) THE SYSTEM SHALL return `true, nil` without following it, so init keeps it untouched (D03, D42). IF the link check fails THEN `false` and the error unchanged (as R04.7).
- R04.10 WHEN `SaveForgeIndex` is called and FORGE.md is a symbolic link THE SYSTEM SHALL replace the link itself with a regular file and leave the target's bytes unchanged (existing `WriteFile` rename; pinned by a test).
- R04.11 THE SYSTEM SHALL provide `storage.LinkCheckingFileStore` (`FileStore` + `IsSymbolicLink`) and `storage.AsLinkCheckingFileStore`: a store with the method comes back unchanged; any other store is wrapped to report no links (D44). `LocalFileStore.IsSymbolicLink` uses `os.Lstat` on the full path: link → true; missing → `false, nil`; other error unchanged. Only the last path element is checked.
- R04.12 `NewForgeIndexRepository` wraps its store with `AsLinkCheckingFileStore` once; its signature is unchanged, so S04/S06 wiring does not change.

### Check-then-read gap (D43)
Lstat then ReadFile leaves a window. To use it, a process must swap FORGE.md for a link during the read. It runs as
the user with write access to the project folder, so it can read `.forge/credentials.json` itself; the race gives
it nothing new. Agent file tools (tool gate) write regular files and cannot create links; an agent with a shell can
read the secret directly. Closing the window needs `O_NOFOLLOW` (Unix-only `syscall`) or open + Fstat + Lstat +
`os.SameFile` (a second read method on every store). Simplest safe choice: one Lstat check per read, gap accepted.

### Edge cases (new)
E25 link to a secret file · E26 dangling link · E27 link to a folder · E28 project folder reached through a linked
parent (macOS `t.TempDir` under `/var` → `/private/var`) is not refused · E29 Lstat fails (ENOTDIR) · E30 store with
no link check (fake, memory) → no link · E31 link swapped in between check and read → accepted gap (D43) · E32 save
over a link → link replaced, target unchanged · E33 hard link to a secret → not detected (git stores no hard links;
known limit, D44) · E34 host without symlink support → `t.Skipf` as local_file_store_test.go:198.

### Test rows (new; existing fakes T04b, T07 now also report no link through the fallback)
T23 R04.11 TestLocalFileStoreIsSymbolicLinkSeesTheLinkItself (link_check_test.go) · T24 R04.11
TestLocalFileStoreIsSymbolicLinkReturnsOtherLstatErrors · T25 R04.11
TestAsLinkCheckingFileStoreKeepsLinkCheckersAndReportsNoLinkForOthers · T26 R04.8
TestForgeIndexRepositoryRefusesToReadFORGEmdThroughALink · T27 R04.8
TestForgeIndexRepositoryChecksForALinkBeforeEveryRead · T28 R04.9
TestForgeIndexRepositoryReportsALinkedFORGEmdAsExistingWithoutFollowingIt · T29 R04.9
TestForgeIndexRepositoryReturnsTheLinkCheckError · T30 R04.10 TestForgeIndexRepositorySaveReplacesALinkAndKeepsItsTarget.

### Open questions (safe defaults) → D41–D44
OQ8 repository error for a link → raw `storage.ErrSymbolicLink`; S03 wraps it in `ErrReadingForgeIndex` (D41).
OQ9 `ForgeIndexExists` on a link → true, not followed (D42).
OQ10 check-then-read gap → accepted, reason above (D43).
OQ11 stores without the method → report no links (fail open; only `LocalFileStore` is a production store, app.go:163-164); hard links not detected (D44).

### After review (amendment round)
E35 `FORGE.md.tmp` shipped as a link: `WriteFile` follows it (local_file_store.go:51-52) → OQ12, open for the human (D45), no default.
T31 e2e handed to S06: a linked FORGE.md is neither inlined nor rewritten with the production store.
R04.8 also covers a failed link check on the finds (T29); T27 also proves R04.12.

## Amendment 2 · D29 (no write through a link at the temporary path; resolves D45 / OQ12)

Threat (E35, review F01): `LocalFileStore.WriteFile` writes the fixed path `<file>.tmp` with `os.WriteFile`
(local_file_store.go:51-52). That opens with O_CREATE|O_TRUNC and follows a link. A repo that ships `FORGE.md.tmp` → `~/.bashrc`
gets FORGE.md's text written into `~/.bashrc` (a missing target is created), then the rename moves the link onto
FORGE.md. A stale `FORGE.md.tmp` the user cannot write (mode 0444) or a folder of that name makes every save fail today.
Precedents: `WriteSecretFile` (local_file_store.go:59-81, `os.CreateTemp` + errors.Join cleanup) and
`writeFileAtomically` / `fillTemporaryFile` (internal/adapters/deployadapters/deployer.go:118-151, pattern
`"."+base+".*.tmp"`, explicit Chmod). `os.CreateTemp` opens with O_CREATE|O_EXCL. A link or file that already
exists at the picked name makes it pick another name, so it never opens an existing entry.

### EARS
- R04.13 WHEN `LocalFileStore.WriteFile(path, data)` is called THE SYSTEM SHALL create its temporary file with `os.CreateTemp` in the target's folder (pattern `.<base>.*.tmp`), write `data`, set the mode to `filePermission` on the open file, close it, and rename it onto the target.
- R04.14 IF a file, folder or symbolic link (also a dangling one) already exists at `<file>.tmp` or at any other `*.tmp` name in the folder THEN `WriteFile` SHALL neither open, follow, write, rename nor remove it, and SHALL still succeed. A link's target keeps its bytes, and a missing target is not created.
- R04.15 THE SYSTEM SHALL give the written file exactly `filePermission` (0644). The process umask and the mode of an earlier file or stale temp file do not change it.
- R04.16 IF writing, chmod, closing or renaming the temporary file fails THEN `WriteFile` SHALL remove the temporary file and return the step's error joined with any remove error. IF `MkdirAll` or `CreateTemp` fails THEN it SHALL return that error unchanged, having created no file.
- R04.17 THE SYSTEM SHALL name the temporary file so that `isTemporaryFileName` is true (suffix `temporaryFileSuffix`), so `ListFiles` keeps skipping a file left by a crash.

### Edge cases (new)
E35 now handled (R04.14) · E36 dangling link at `FORGE.md.tmp` → target not created · E37 stale regular `FORGE.md.tmp`
with mode 0444 → not blocking; left as is · E38 folder named `FORGE.md.tmp` → not blocking · E39 a stale temp file in
the new shape (`.FORGE.md.123.tmp`) → CreateTemp picks another name; the stale file is left · E40 rename fails (the target is a
non-empty folder) → temp removed, error returned · E41 read-only folder → CreateTemp fails, nothing created · E42
umask 077 → the file is now 0644, where today it is 0600 (D47) · E43 two writes of the same path at once → each has its own temp; the last
rename wins, no mixed bytes (no test: goroutines in tests not needed for the guarantee) · E44 base name close to NAME_MAX → the
temp name adds about 15 bytes, not 4; `CreateTemp` fails with the OS error (Forge's names are short; no test) · E45 Windows:
`Chmod` sets only the read-only bit; 0644 leaves the file writable as before (no test; mode test skips on windows).

### Callers and tests checked (expectations that change: none)
The 40 production files that call `FileStore.WriteFile` only see the final file. No test asserts the fixed `<file>.tmp` name.
Checked: file_store_test.go:262-273 (T09 writes `claims.jsonl.tmp` through WriteFile; its final name is unchanged and still hidden),
local_file_store_test.go:301-312 (`assertNoTemporaryFilesLeft`, a suffix check), version_repository_test.go:250-260,
alert_repository_regressions_test.go:125 (memory store), report_repository_test.go:372 (listing names),
north_star_service_opener_test.go:259-284 (a before/after folder snapshot with no write), fake_sidecar_test.go:409,
deployer.go:123 and deployer_run_lock.go:119 (their own temp files, not the store), and agent_sdk_eval_runner.go:300-313 (it walks a
folder and sees a temp file only during a write or after a crash). What users can see: (1) a crash leaves `.<file>.<digits>.tmp`,
not `<file>.tmp`; (2) a failed write removes its temp file, where today it is left behind; (3) the mode no longer follows the
umask or a stale temp's mode (D47).

### Test rows (new, local_file_store_test.go)
T32 R04.13/R04.14 TestLocalWriteFileNeverWritesThroughALinkAtTheTemporaryPath · T33 R04.15
TestLocalWriteFileGivesTheFileTheStoreFileMode · T34 R04.14 TestLocalWriteFileIsNotBlockedByStaleTemporaryFiles ·
T35 R04.16/R04.17 TestLocalWriteFileLeavesNoTemporaryFileWhenItFails · T36 R04.17
TestLocalWriteFileTemporaryNamesAreSkippedByListFiles.

### Open questions (safe defaults) → D46–D49
OQ12 resolved by D29. OQ13 temp name → `os.CreateTemp(folder, "."+base+".*"+temporaryFileSuffix)`, as deployer.go:123 (D46).
OQ14 mode → explicit `Chmod(filePermission)` on the open temp file, as deployer.go:145; the umask no longer narrows it (D47, flagged).
OQ15 stale `*.tmp` entries → never touched or cleaned; a leftover from each crash stays until the user removes it (D48).
OQ16 failure cleanup and Owns → remove the temp file and join the errors as WriteSecretFile:74-79; errors stay raw; `writeAndCloseSecretFile`
becomes `writeAndCloseFile(file, data, permission)` shared by both writes; S02 Owns gains `WriteFile` and `local_file_store_test.go` (D49).

### After review round 1 (amendment 2)
F01 (major) accepted: `os.CreateTemp` + `Chmod` ignored the umask and broke D29's "keep the file mode". Now the temp file is
`os.OpenFile(<folder>/.<base>.<rand.Text()>.tmp, O_WRONLY|O_CREATE|O_EXCL, filePermission)`. Exclusive create, an unguessable name
(no retry loop), and the umask applied as today. `writeAndCloseSecretFile` stays; new `writeAndCloseFile(file, data)`;
helper `temporaryFilePath` replaces `temporaryFilePattern`. D46–D49 re-mapped: D46 name and creation, D47 mode unchanged, D48 stale
untouched + failure cleanup, D49 Owns + OQ17 (`AppendFile` link at a log path, OPEN). T33 compares with a reference file made with
`filePermission` (umask-proof); T35 gains `writeAndCloseFile` on a closed file (E46). R04.14 excludes the target itself. The skip rows are listed.
The citations are fixed (:187-218, 40 non-test files incl. memory store + 2 fakes).

### After review round 2 (amendment 2)
Temp name is now `.write-<rand.Text()>.tmp` (constant `temporaryFilePrefix`), independent of the target's length (E44 no regression).
Final decision map: D46 name + exclusive create + mode (OQ13, OQ14) · D47 stale untouched + failure cleanup, step-3 removal untested
(OQ15, OQ16, E46) · D48 Owns widening (D29) · D49 OPEN AppendFile link (OQ17). T35 asserts the exact error types.
