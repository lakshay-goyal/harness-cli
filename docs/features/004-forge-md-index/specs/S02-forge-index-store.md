# S02 · FORGE.md store: model, errors, repository and header asset

- **Feature:** 004-forge-md-index · **Tier:** deep · **Wave:** 1 · **Depends on:** none (S03 depends on this spec)
- **Requirements covered:** R04, R06, R12
- **Amended:** 2026-12-11 for D28 (no FORGE.md read through a symbolic link): R04.8–R04.12, the storage link check, E25–E35, T23–T31, OQ8–OQ12
- **Amended again:** 2026-12-11 for D29 (no write through a link at the temporary path; resolves D45 / OQ12): R04.13–R04.17, `LocalFileStore.WriteFile`, E35–E46, T32–T36, OQ13–OQ17
- **Implementation style:** beginner-first. Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action, checks in their own homes, no per-step file splits. That rule wins over the file split in section 5.

## 1. Problem
Nothing in Forge reads or writes a Markdown file at the project root today. The only project-root writer
is the build output, and the only "keep the user's lines" logic is the `.forge/.gitignore` helper
(`internal/repositories/sharedrepositories/credentials_repository.go:76-95`). FORGE.md needs one place
that loads and saves it. That place must split the file into the user's text and Forge's marked block
(D06, D13), render the block in one fixed format, and never change a byte the user wrote. It also needs the
embedded 15-line header that `forge init` starts from (D16) and the two typed errors the service raises.
S03 (`ForgeIndexService`) builds every FORGE.md behaviour on this store. This spec adds no service, no
command and no wiring.

A cloned or adopted repo can ship FORGE.md as a symbolic link to `.forge/credentials.json`, `.forge/judge/**`
or a file outside the project (S05 E17, D72). `LocalFileStore.ReadFile` is `os.ReadFile`
(`internal/storage/local_file_store.go:38-39`) and follows it, so the prompt decorator would inline the target
and the phase decorator would copy it into a regular FORGE.md. D28 closes this here: the store never reads
FORGE.md through a link, using a small optional storage capability (`IsSymbolicLink`).

Writing has the same hole one file over. `LocalFileStore.WriteFile` writes the fixed temporary path `<file>.tmp` with
`os.WriteFile` (`internal/storage/local_file_store.go:51-52`), which opens with create + truncate and follows a link.
A repo that ships `FORGE.md.tmp` as a link to `~/.bashrc` gets FORGE.md's text written into `~/.bashrc` (a missing
target is created), and then the rename moves the link onto FORGE.md. A stale `FORGE.md.tmp` the user cannot write,
or a folder of that name, makes every save fail. D29 closes this here. `WriteFile` creates its temporary file under a
new random name with exclusive create (`os.OpenFile` with `O_CREATE|O_EXCL`), which never opens an entry that already
exists. That is the same idea as `WriteSecretFile`'s `os.CreateTemp` (`local_file_store.go:59-81`). `WriteFile` keeps the
create mode `filePermission`, so the kernel still applies the umask exactly as `os.WriteFile` does today. The atomic
rename and the `*.tmp` suffix that `ListFiles` skips are kept. The fix applies to every caller of the store, not only
FORGE.md.

## 2. Requirements
| id | EARS requirement |
|---|---|
| R04.1 | WHEN `SaveForgeIndex(index)` is called THE SYSTEM SHALL render `index` (R06.2, R12.4) and write the text to `FORGE.md` at the root of the project file store with exactly one `FileStore.WriteFile` call, so on disk the write is atomic (`internal/storage/local_file_store.go:44-56`). |
| R04.2 | IF `WriteFile` fails THEN `SaveForgeIndex` SHALL return the store's error unchanged (not wrapped), so S03 can wrap it in `ErrWritingForgeIndex`. |
| R04.3 | WHEN `ForgeIndexExists()` is called THE SYSTEM SHALL return the result of `FileStore.FileExists("FORGE.md")`, and its error unchanged. |
| R04.4 | WHEN `FindForgeIndexText()` is called THE SYSTEM SHALL return the file's bytes as a string, unchanged. IF the file is missing THEN it SHALL return an error for which `errors.Is(err, fs.ErrNotExist)` is true. IF reading fails for any other reason THEN it SHALL return the store's error unchanged. |
| R04.5 | WHEN `StorageLocation()` is called THE SYSTEM SHALL return `filepath.Join(<project store root>, "FORGE.md")`. |
| R04.6 | THE SYSTEM SHALL provide `ErrWritingForgeIndex{Path, Err}` (exit 1, error code `forge_index_write_failed`) and `ErrReadingForgeIndex{Path, Err}` (exit 1, error code `forge_index_read_failed`). Each message names the path and the cause, and `errors.Is` / `errors.As` reach the cause through `Unwrap`. |
| R06.1 | THE SYSTEM SHALL embed `internal/assets/forgeindex/forge_md_header.md` as `assets.ForgeIndexHeaderTemplate`. It is exactly 11 lines (10 text lines plus a final blank line) and holds each of `{{project_name}}`, `{{goal}}` and `{{forge_folder}}` exactly once, and no Forge block marker. With the three tokens replaced by `demo`, `post to X` and `.forge` and the result saved with the one point (`.forge/state.json`, `phases and gates of this project.`), FORGE.md SHALL equal the 15-line init file in `05-architecture.md` "Data & files" byte for byte. |
| R04.7 | IF `FileExists` fails THEN `ForgeIndexExists` SHALL return `false` and the store's error unchanged. |
| R06.2 | WHEN the repository renders the Forge block THE SYSTEM SHALL write, each ending in `\n`: the line `<!-- forge:index:start -->`, the line `## Index (kept by Forge)`, one line ``- `<Path>`: <Description>`` per point in the given order, and the line `<!-- forge:index:end -->`. An empty `Points` list SHALL give a block with the heading only. |
| R12.1 | WHEN `FindForgeIndex()` reads a file with a Forge block (R12.5) THE SYSTEM SHALL return `TextBeforeBlock` = every byte before the start-marker line, `HasForgeBlock` = true, `Points` = the point lines inside the block in file order, and `TextAfterBlock` = every byte after the end-marker line's line break. |
| R12.2 | WHEN a line inside the block is not a point line (R12.7), such as the heading, a blank line or free text, THE SYSTEM SHALL leave it out of `Points`, so the next save drops it (D13). WHEN two point lines inside the block have the same `Path` THE SYSTEM SHALL keep only the first. |
| R12.3 | WHEN a file whose block is already in the rendered form of R06.2, and whose point paths hold no `` `: ``, is read with `FindForgeIndex` and saved again with `SaveForgeIndex` unchanged THE SYSTEM SHALL write exactly the bytes it read. Saving the same index twice SHALL give the same bytes both times. |
| R12.4 | WHEN a file has no Forge block THE SYSTEM SHALL return `HasForgeBlock` = false, `TextBeforeBlock` = the whole text, empty `Points` and empty `TextAfterBlock`. WHEN `SaveForgeIndex` is called with `HasForgeBlock` = false and a non-empty `TextBeforeBlock` THE SYSTEM SHALL write `TextBeforeBlock`, then a `\n` if it does not end in `\n`, then one more `\n` unless the text (with that `\n` added) is exactly `\n` or ends in `\n\n` or `\n\r\n`, then the block. A whitespace-only last line such as `"  \n"` is not blank. With an empty `TextBeforeBlock` the block SHALL be the first line. With `HasForgeBlock` = true it SHALL only add a missing final `\n`. `TextAfterBlock` SHALL be written unchanged right after the block. |
| R12.5 | WHEN the text holds marker lines THE SYSTEM SHALL take as the Forge block the **last** start-marker line that has an end-marker line somewhere below it, closed by the first end-marker line below that start. A line is a marker line when, after trimming spaces, tabs, `\r` and `\n` on both sides, it equals the marker exactly (case-sensitive). Every other marker line, such as a start with no end, an end with no start or an earlier pair, SHALL stay in the user text unchanged. |
| R12.6 | WHEN `SaveForgeIndex` renders a point whose `Path` or `Description` holds `\r` or `\n` THE SYSTEM SHALL write each of those characters as one space, so every point stays one line. |
| R12.7 | WHEN `FindForgeIndex` reads a line inside the block THE SYSTEM SHALL treat it as a point line only when, after trimming surrounding whitespace, it starts with ``- ` `` (a dash, a space and a backtick) and has a non-empty path followed by `` `: ``. `Path` is the text between the first backtick and the first `` `: ``, and `Description` is the rest of the line with surrounding whitespace trimmed. It may be empty. |
| R12.8 | THE SYSTEM SHALL apply no line or size limit when reading or writing: a 300-line FORGE.md is read and written whole (D07). |
| R04.8 | IF FORGE.md is a symbolic link (to a file, to a folder, or to nothing) THEN `FindForgeIndexText` SHALL return `""` and `FindForgeIndex` SHALL return `nil`, each with an error for which `errors.Is(err, storage.ErrSymbolicLink)` is true and `errors.Is(err, fs.ErrNotExist)` is false, without reading the target. The link check SHALL run on every call, before `ReadFile`. The error is the raw cause; S03 wraps it in `ErrReadingForgeIndex` exactly once, so the decorators warn and do nothing (D28, D41). IF the link check itself fails THEN both finds SHALL return `""` / `nil` and the check's error unchanged, without calling `ReadFile`. |
| R04.9 | WHEN `ForgeIndexExists()` is called and FORGE.md is a symbolic link, also one whose target is missing, THE SYSTEM SHALL return `true` and a nil error without following the link and without calling `FileExists`, so init keeps the link untouched (D03, D42). IF the link check fails THEN it SHALL return `false` and the check's error unchanged (as R04.7). |
| R04.10 | WHEN `SaveForgeIndex` is called and FORGE.md is a symbolic link THE SYSTEM SHALL replace the link itself with a regular file holding the rendered text and SHALL leave the target's bytes unchanged. This is `WriteFile`'s temp file + rename (`local_file_store.go:44-56`, kept by R04.13). A link at a temporary path is R04.14. |
| R04.11 | THE SYSTEM SHALL provide `storage.LinkCheckingFileStore` (a `FileStore` with `IsSymbolicLink`) and `storage.AsLinkCheckingFileStore`. `AsLinkCheckingFileStore` SHALL return a store that already has `IsSymbolicLink` unchanged, and wrap any other store (`MemoryFileStore`, test fakes) so `IsSymbolicLink` returns `false, nil` (D44). `LocalFileStore.IsSymbolicLink(path)` SHALL call `os.Lstat` on the full path and return `true` for a symbolic link, `false, nil` for a missing path, `false, nil` for any other file or folder, and any other `Lstat` error unchanged. It checks only the last path element, so a project folder reached through a linked parent folder is not refused. The `FileStore` interface does not change. |
| R04.12 | WHEN `NewForgeIndexRepository(store)` is called THE SYSTEM SHALL wrap `store` once with `storage.AsLinkCheckingFileStore` and use it for every call. The constructor's signature stays the same, so the wiring in S04 and S06 does not change. |
| R04.13 | WHEN `LocalFileStore.WriteFile(relativePath, data)` is called THE SYSTEM SHALL create the missing folders, then open a new temporary file at `temporaryFilePath(<full path>)` with `os.OpenFile(path, os.O_WRONLY\|os.O_CREATE\|os.O_EXCL, filePermission)`, write `data` to it, close it, and rename it onto the target. The write stays atomic: a reader sees the old file or the new one, never a part. Exclusive create fails on any entry that already exists, a link included, so no existing entry is ever opened or followed (D29, D46). |
| R04.14 | IF a regular file, a folder or a symbolic link (also a dangling one) already exists at `<file>.tmp` or at any other name ending in `.tmp` in the target's folder, other than the target itself, THEN `WriteFile` SHALL neither open, follow, write, rename nor remove it, and SHALL still succeed. A link's target SHALL keep its bytes, and a missing target SHALL not be created (D29, D47). |
| R04.15 | WHEN `WriteFile` succeeds THE SYSTEM SHALL leave the target with the permission bits of a file newly created with `filePermission` (0644 minus the process umask, as `os.WriteFile` gives today). The mode of the file it replaces and the mode of a stale temporary file SHALL not change it (D46). |
| R04.16 | IF writing, closing or renaming the temporary file fails THEN `WriteFile` SHALL remove the temporary file and return the step's error joined (`errors.Join`) with any remove error, as `WriteSecretFile` does (`local_file_store.go:74-79`). IF `MkdirAll` or the exclusive `OpenFile` fails THEN it SHALL return that error unchanged, having created no file. Errors stay raw; no new error type (D47). |
| R04.17 | THE SYSTEM SHALL build the temporary path as `filepath.Join(filepath.Dir(fullPath), temporaryFilePrefix + rand.Text() + temporaryFileSuffix)`, with `temporaryFilePrefix = ".write-"` (`crypto/rand.Text`, Go 1.24, `go.mod:3`). Each call gives a new name that cannot be guessed, so neither a stale file nor a planted link can sit at it. Its length does not depend on the target's name. It ends in `.tmp`, `isTemporaryFileName` is true for it, and `ListFiles` (`local_file_store.go:156`) keeps skipping a temporary file left by a crash (D46). |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D03 | An existing FORGE.md is never overwritten at init. That check is S03's; the store just saves what it is given | 03-answers.json Q03 / decisions.md D03 |
| D06 | Forge edits only its own marked block; user lines outside are kept | 03-answers.json Q05b / decisions.md D06 |
| D07 | No line cap, check or truncation anywhere in the store | 03-answers.json Q06 / decisions.md D07 |
| D13 | Block markers, the single heading, the point line form; other lines inside the block are dropped on rewrite; outside lines kept byte for byte | decisions.md D13 |
| D16 | The init file is a fixed 15-line template, from an embedded asset | decisions.md D16 |
| — | The store returns raw errors; the service wraps them in the typed errors defined here | `internal/repositories/sharedrepositories/project_repository.go:46-50` (repositories load and save only, AGENTS.md §3) |
| D18 | A FORGE.md write failure at init is a typed error, exit 1 (`ErrWritingForgeIndex`) | decisions.md D18 |
| D20 | The forge folder in the header is a token (`{{forge_folder}}`); its value is S03's | decisions.md D20 |
| D40 | S02 format defaults OQ1–OQ7 (section 9): marker pairing, append separator, duplicate paths, marker matching, header tokens, line breaks in points, point line parsing | default (recorded in decisions.md D40) |
| D28 | Forge never reads FORGE.md through a symbolic link; the decorators warn and do nothing; init keeps the link (D03); S02 owns the check with a small storage addition (error wording refined by D41) | decisions.md D28 (answers S05 OQ2 / D72) |
| D41 | The repository returns the link refusal as the raw cause `storage.ErrSymbolicLink`; S03 wraps it in `ErrReadingForgeIndex` | default, OQ8 (recorded in decisions.md D41) |
| D42 | `ForgeIndexExists` reports a link, even a dangling one, as existing, without following it | default, OQ9 (decisions.md D42) |
| D43 | The gap between the link check and the read is accepted | default, OQ10 (decisions.md D43) |
| D44 | Stores without `IsSymbolicLink` report no links; hard links are not detected | default, OQ11 (decisions.md D44) |
| D45 | Was OPEN: a symbolic link at the temporary path `FORGE.md.tmp` is followed by `WriteFile`. Resolved by D29 | decisions.md D45 → D29 |
| D29 | `LocalFileStore.WriteFile` never writes through a link or file at its temporary path. S02 changes how the temporary file is created and keeps the atomic rename, `filePermission` and the `*.tmp` names `ListFiles` skips. This applies to every store caller and is flagged at the RFC gate | decisions.md D29 (resolves D45) |
| D46 | Temporary file: exclusive `os.OpenFile` on `<target folder>/.write-<rand.Text()>.tmp` with create mode `filePermission`. The name does not depend on the target's name. The mode is unchanged from today (the umask applies), and a stale temp file's mode no longer leaks in. Not `os.CreateTemp`, which forces 0600 and would need a `Chmod` that ignores the umask | default, OQ13, OQ14 (decisions.md D46); D29 "keeping … file mode" |
| D47 | Stale `*.tmp` entries are never touched, followed or cleaned up. A failed write removes its own temporary file and joins the errors. The removal after a write or close failure has no disk test, like `WriteSecretFile`'s | default, OQ15, OQ16 (decisions.md D47); `local_file_store.go:74-79` |
| D48 | Owns gains `WriteFile` (with `temporaryFilePath` and `writeAndCloseFile`) and `local_file_store_test.go` (T32–T36), like D27 | D29 ("S02 … changes the temporary-file creation"); decisions.md D48 |
| D49 | OPEN for the human, no default: `AppendFile` follows a link at a log path the same way; not fixed here | OQ17 (decisions.md D49) |

## 4. Contracts
The only place in this spec where signatures, formats and exit codes are defined. It refines
`06-contracts.md` by adding the marker and heading constants. The three header tokens are fixed literal
text (below). S03 names its own constants for them. Nothing there is renamed.

```go
// internal/models/sharedmodels/forge_index.go
package sharedmodels

// ForgeIndexWritten and ForgeIndexKept are the values of ForgeIndexWriteResult.Status.
const (
	ForgeIndexWritten = "written"
	ForgeIndexKept    = "kept"
)

// ForgeIndexPoint is one index line of FORGE.md: a path seen from the project root and what it holds.
type ForgeIndexPoint struct {
	Path        string
	Description string
}

// ForgeIndex is FORGE.md split into the user's text and Forge's block.
type ForgeIndex struct {
	TextBeforeBlock string // every byte above the start-marker line, kept as is
	HasForgeBlock   bool   // true when the file held a Forge block
	Points          []ForgeIndexPoint
	TextAfterBlock  string // every byte below the end-marker line, kept as is
}

// ForgeIndexWriteResult says what CreateForgeIndex did with FORGE.md (filled by S03).
type ForgeIndexWriteResult struct {
	Status    string // ForgeIndexWritten | ForgeIndexKept
	Path      string
	LineCount int
}
```

```go
// internal/repositories/sharedrepositories/forge_index_repository.go
package sharedrepositories

// ForgeIndexFileName is the project index file at the project root.
const ForgeIndexFileName = "FORGE.md"

// The fixed lines of the Forge block (D13).
const (
	ForgeIndexStartMarker = "<!-- forge:index:start -->"
	ForgeIndexEndMarker   = "<!-- forge:index:end -->"
	ForgeIndexHeading     = "## Index (kept by Forge)"
)

// ForgeIndexRepository loads and saves FORGE.md on the project file store.
type ForgeIndexRepository interface {
	// ForgeIndexExists reports whether FORGE.md exists; a symbolic link counts as existing and is not followed (R04.9).
	ForgeIndexExists() (bool, error)
	// FindForgeIndexText returns FORGE.md's raw text; a missing file is an fs.ErrNotExist error,
	// a symbolic link is storage.ErrSymbolicLink and is never read (R04.8).
	FindForgeIndexText() (string, error)
	// FindForgeIndex returns FORGE.md split into user text and the Forge block (R12.1–R12.7, R04.8).
	FindForgeIndex() (*sharedmodels.ForgeIndex, error)
	// SaveForgeIndex renders the index and writes FORGE.md atomically (R04.1, R06.2, R12.4, R12.6).
	SaveForgeIndex(index sharedmodels.ForgeIndex) error
	// StorageLocation returns FORGE.md's path, for messages.
	StorageLocation() string
}

// NewForgeIndexRepository builds the repository on the project file store (not the forge store).
// It wraps the store once with storage.AsLinkCheckingFileStore (R04.12).
func NewForgeIndexRepository(projectFileStore storage.FileStore) ForgeIndexRepository
```
`FindForgeIndex` on a missing file returns `nil` and the same `fs.ErrNotExist` error as `FindForgeIndexText`.
On a read error it returns `nil` and the store's error unchanged. When there are no points, `Points` is an
empty, non-nil slice. The repository struct keeps the wrapped store as a `storage.LinkCheckingFileStore`.
Steps of the two read paths, in order:

```go
// ForgeIndexExists:   1. IsSymbolicLink (error → false, err; link → true, nil)  2. FileExists
// FindForgeIndexText: 1. IsSymbolicLink (error → "", err; link → "", storage.ErrSymbolicLink)  2. ReadFile
// FindForgeIndex:     1. FindForgeIndexText (so the link check runs once per call)  2. splitForgeIndexText
```
Unexported helpers (`splitForgeIndexText`, `findForgeBlockLines`, `parseIndexPointLine`,
`renderForgeIndexText`) sit below the methods in the same file, in the order the methods call them.

```go
// internal/storage/link_check.go
package storage

// ErrSymbolicLink is returned for a file that is a symbolic link where the caller refuses to follow links.
var ErrSymbolicLink = errors.New("storage: the file is a symbolic link, and Forge does not read files through links")

// LinkCheckingFileStore is a FileStore that can tell whether a path is a symbolic link.
// Only the FORGE.md repository needs it, so the plain FileStore stays small.
type LinkCheckingFileStore interface {
	FileStore
	// IsSymbolicLink reports whether the path itself is a symbolic link, without following it.
	// A missing path is (false, nil).
	IsSymbolicLink(relativePath string) (bool, error)
}

// AsLinkCheckingFileStore returns the store itself when it can check links (LocalFileStore). Any other store
// (MemoryFileStore, test fakes) is wrapped so IsSymbolicLink reports no link: such stores hold no links.
func AsLinkCheckingFileStore(fileStore FileStore) LinkCheckingFileStore

// noLinksFileStore is a FileStore that holds no symbolic links (unexported).
type noLinksFileStore struct {
	FileStore
}

// IsSymbolicLink always reports no link.
func (noLinksFileStore) IsSymbolicLink(string) (bool, error) // returns false, nil
```

```go
// internal/storage/local_file_store.go (one new method)

// IsSymbolicLink reports whether the path itself is a symbolic link. Lstat, not Stat: Stat would follow the link.
func (store *LocalFileStore) IsSymbolicLink(relativePath string) (bool, error)
// os.Lstat(store.fullPath(relativePath)): fs.ErrNotExist → false, nil · other error → false, err unchanged ·
// otherwise → fileInfo.Mode()&fs.ModeSymlink != 0
```

```go
// internal/storage/local_file_store.go (WriteFile changed, D29; signature and doc promise unchanged)

// WriteFile saves data safely: it writes a new temporary file first and then renames it, so a crash never leaves a
// half-written file behind. The temporary file is created new (O_EXCL) under a random name, so an existing file or
// link is never opened or followed.
func (store *LocalFileStore) WriteFile(relativePath string, data []byte) error
// steps, in order (R04.13, R04.16):
//   1. os.MkdirAll(filepath.Dir(fullPath), folderPermission)                                  error → returned unchanged
//   2. temporaryPath := temporaryFilePath(fullPath)
//      os.OpenFile(temporaryPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, filePermission)          error → returned unchanged
//   3. writeAndCloseFile(temporaryFile, data)                       error → errors.Join(err, os.Remove(temporaryPath))
//   4. os.Rename(temporaryPath, fullPath)                           error → errors.Join(err, os.Remove(temporaryPath))

// temporaryFilePrefix starts the name of WriteFile's temporary file (next to secretTemporaryPattern).
const temporaryFilePrefix = ".write-"

// temporaryFilePath returns a new temporary path in fullPath's folder:
// temporaryFilePrefix + rand.Text() + temporaryFileSuffix, for example ".write-7GQ2M4K3XW5ZB6YH2C4DNLJ3RA.tmp" (R04.17).
// The name does not contain the target's name, so its length never depends on it.
func temporaryFilePath(fullPath string) string

// writeAndCloseFile writes data and closes the file, returning the write error joined with any close error,
// or the close error.
func writeAndCloseFile(file *os.File, data []byte) error
```
`temporaryFileSuffix` (`storage_errors.go:13`, `.tmp`) and `isTemporaryFileName` (`local_file_store.go:209-212`) do not
change; their doc comment ("ends the name of the file WriteFile writes") stays true. `filePermission` (0o644) stays
the create mode, so the umask applies as with today's `os.WriteFile` (D46). `WriteSecretFile` and
`writeAndCloseSecretFile` (`local_file_store.go:59-92`) do not change: the secret write needs its `Chmod`, and the
plain write must not have one. The `FileStore` interface, `MemoryFileStore` (no temporary files) and `ReadFile`,
`AppendFile`, `ListFiles`, `DeleteFile` and `FileExists` do not change.
`ErrSymbolicLink` sits in `link_check.go`, not `storage_errors.go`, because only `link_check.go` is in the Owns
cell; it keeps the `storage:` message prefix of `storage_errors.go`. A user who sees the S03 warning reads
`could not read FORGE.md at <path>: storage: the file is a symbolic link, and Forge does not read files through links`.

```go
// internal/apperrors/sharederrors/forge_index_errors.go
package sharederrors

type ErrWritingForgeIndex struct {
	Path string
	Err  error
}
func NewErrWritingForgeIndex(path string, err error) error // returns *ErrWritingForgeIndex
// Error(): `could not write FORGE.md at <Path>: <Err>` · Unwrap() = Err · ExitCode() = ExitCodeInternalError (1) · ErrorCode() = "forge_index_write_failed"

type ErrReadingForgeIndex struct {
	Path string
	Err  error
}
func NewErrReadingForgeIndex(path string, err error) error // returns *ErrReadingForgeIndex
// Error(): `could not read FORGE.md at <Path>: <Err>` · Unwrap() = Err · ExitCode() = ExitCodeInternalError (1) · ErrorCode() = "forge_index_read_failed"
```

```go
// internal/assets/forge_index_assets.go
package assets

import _ "embed"

// ForgeIndexHeaderTemplate is the user part of the FORGE.md that forge init writes (11 lines, three tokens).
//
//go:embed forgeindex/forge_md_header.md
var ForgeIndexHeaderTemplate string
```

`internal/assets/forgeindex/forge_md_header.md` holds exactly these 11 lines. The file ends with `\n` after line 10
and one more `\n` for the blank line 11:
```markdown
# FORGE.md · {{project_name}}

Start here. Forge and its agents read this file first. It points to files; it does not copy them.
Keep it under 100 lines. Edit anything outside the Forge block; Forge rewrites only that block.

## Goal
{{goal}}

## Where changes go
- Change the workflow through Forge (`forge update "<change>"`); never hand-edit `{{forge_folder}}/`.

```
Tokens are plain text, filled by plain string replacement (S03). The asset file holds no other `{{`.

Rendered Forge block (R06.2), for points `p1 … pn`:
```text
<!-- forge:index:start -->
## Index (kept by Forge)
- `<p1.Path>`: <p1.Description>
- `<pn.Path>`: <pn.Description>
<!-- forge:index:end -->
```
Whole file = `TextBeforeBlock` (+ separator per R12.4) + block + `TextAfterBlock`.

| command | args | flags | output | exit codes |
|---|---|---|---|---|
| — (no command in this spec) | — | — | — | `ErrWritingForgeIndex` 1, `ErrReadingForgeIndex` 1 (raised by S03; a linked FORGE.md reaches it as cause `storage.ErrSymbolicLink`) |

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | internal/models/sharedmodels/forge_index.go | new | model | `ForgeIndexPoint`, `ForgeIndex`, `ForgeIndexWriteResult`, status constants | internal/models/sharedmodels/agent_profile.go:8-9 (untyped string constants) |
| 2 | internal/apperrors/sharederrors/forge_index_errors.go | new | errors | `ErrWritingForgeIndex`, `ErrReadingForgeIndex` | internal/apperrors/sharederrors/project_errors.go:40-56 |
| 3 | internal/apperrors/sharederrors/forge_index_errors_test.go | new | test | T01–T02 | internal/apperrors/sharederrors/login_errors_test.go:10,44 |
| 4 | internal/assets/forgeindex/forge_md_header.md | new | asset | the 11-line header (section 4) | `05-architecture.md` "Data & files" |
| 5 | internal/assets/forge_index_assets.go | new | asset | `ForgeIndexHeaderTemplate` embed | internal/assets/report_assets.go:1-8 |
| 6 | internal/assets/forge_index_assets_test.go | new | test | T03 | internal/assets/edge_template_assets_test.go:12 |
| 7 | internal/storage/link_check.go | new | storage | `ErrSymbolicLink`, `LinkCheckingFileStore`, `AsLinkCheckingFileStore`, `noLinksFileStore` | internal/storage/file_store.go:34-62 (`SecretFileStore`, `AsSecretFileStore`, `noSecretWritesFileStore`) |
| 8 | internal/storage/local_file_store.go | changed | storage | new method `IsSymbolicLink` (Lstat). `WriteFile` uses an exclusive `os.OpenFile` on `temporaryFilePath` + `writeAndCloseFile` + rename, with cleanup (R04.13–R04.17). New constant `temporaryFilePrefix`, two new helpers `temporaryFilePath` and `writeAndCloseFile`; import `crypto/rand`. Nothing else changes | :170-176 (Lstat in `DeleteFile`), :95-104 (`FileExists` errors), :59-92 (`WriteSecretFile` cleanup and `writeAndCloseSecretFile`), :18 (`secretTemporaryPattern`, a fixed dot prefix + `.tmp`) |
| 9 | internal/storage/link_check_test.go | new | test | T23–T25 | internal/storage/local_file_store_test.go:187-200 (`os.Symlink` + `t.Skipf`) |
| 10 | internal/repositories/sharedrepositories/forge_index_repository.go | new | repository | constants, interface, constructor (wraps the store, R04.12), 5 methods with the link check on the read paths, split/parse/render helpers | project_repository.go:12-72; trailing-newline rule from credentials_repository.go:90 |
| 11 | internal/repositories/sharedrepositories/forge_index_repository_test.go | new | test | T04–T22, T26–T30 | project_repository_test.go:1-16; failing read store as in profile_repository_test.go:241-246 |
| 12 | internal/storage/local_file_store_test.go | changed | test | T32–T36 added. Existing tests are not changed (see "Callers and tests of `WriteFile` checked" below) | local_file_store_test.go:187-218 (`os.Symlink` + `t.Skipf`), :252-270 (read-only folder), :301-312 (`assertNoTemporaryFilesLeft`) |

Owns (S02 row of `08-workflow.md`, widened by D27, D28, D29 and D48): `internal/models/sharedmodels/forge_index.go`,
`internal/apperrors/sharederrors/forge_index_errors{,_test}.go`,
`internal/repositories/sharedrepositories/forge_index_repository{,_test}.go`,
`internal/assets/forgeindex/forge_md_header.md`, `internal/assets/forge_index_assets{,_test}.go`,
`internal/storage/link_check{,_test}.go`, `internal/storage/local_file_store.go` (the `IsSymbolicLink` method, and
`WriteFile` with its two helpers), and `internal/storage/local_file_store_test.go` (T32–T36). Every row above is in that list.
No other file changes: not `file_store.go` (the `FileStore` interface stays as it is), not `memory_file_store.go` or
`storage_errors.go`, not `file_store_test.go`, not `app.go` (S04 and S06 wire the repository, and R04.12 keeps the
constructor signature), and no service, repository caller or command. `08-workflow.md` S02 Owns cell still lists only the
one link-check method; `feature-workflow` updates it (D48).

Callers and tests of `WriteFile` checked for the D29 change. None of their expectations change, because none
asserts the fixed `<file>.tmp` name or a temporary file left after a failed write. Checked:
the 40 non-test files that call `.WriteFile(` on a store (repositories, build/verify services, plus `memory_file_store.go` and the two fakes
`testutil/spec_fakes.go` and `deployadapters/fake_deployer.go`) see only the final file;
`file_store_test.go:262-273` T09 writes `claims.jsonl.tmp` through `WriteFile`, and that final name is still hidden by `ListFiles`;
`local_file_store_test.go:301-312` checks the suffix only; `deployrepositories/version_repository_test.go:250-260` and
`verifyrepositories/report_repository_test.go:372` list names they wrote themselves;
`monitorrepositories/alert_repository_regressions_test.go:125` uses the memory store; `services/monitor/north_star_service_opener_test.go:259-284`
compares folder snapshots with no write; `sidecar/fake_sidecar_test.go:409`, `deployadapters/deployer.go:123` and
`deployer_run_lock.go:119` write their own temporary files; `services/verify/agent_sdk_eval_runner.go:300-313` walks a
folder and can see a temporary file only during a write or after a crash. No test checks a mode after `WriteFile` (the
`Mode().Perm()` checks in the repo are on 0600 secret files, deployer files and the judge's own `os.WriteFile`), and the
mode stays umask-based anyway (D46). What users can see change: a crash now leaves `.write-<random>.tmp`, not
`<file>.tmp`; a failed write or rename now removes its temporary file; and a stale temp file's mode no longer leaks in.

Test fakes. The failing read store of T07 and the failing-exists store of T04b have no `IsSymbolicLink`, so the
fallback reports no link and their `testutil.ErrDiskFull` still comes back unchanged. The fakes of T27 and T29
wrap a `storage.NewMemoryFileStore()` and add their own `IsSymbolicLink` (true, or `testutil.ErrDiskFull`) and a
`ReadFile` / `FileExists` call counter. S03 T13, S04 T08 and the S05 failing stores also lack the method, so
their errors stay as written (this is why D44 falls back to "no link" and not to an error).
T32–T36 are in package `storage` and use the real disk, `t.TempDir()` and the package's own `filePermission`,
`temporaryFilePath`, `writeAndCloseFile`, `isTemporaryFileName` and `assertNoTemporaryFilesLeft`. A link target sits in
a second `t.TempDir()`, outside the store root, as `~/.bashrc` would. Skips: T33 and T35's read-only-root row skip on
Windows (`runtime.GOOS == "windows"`, as `internal/cli/sharedcommands/terminal_prompter_test.go:449`), where mode bits
are not POSIX. T35's read-only-root row also skips as root (`os.Geteuid() == 0`, as `local_file_store_test.go:50`),
because root ignores folder modes. No other row skips for root or Windows. T34's 0444 row must not skip: the new code
never opens that file, so it passes as root too. T32 skips only when `os.Symlink` fails.
Symbolic link tests on the real disk create the link with `os.Symlink` and call `t.Skipf` when the host refuses,
as `local_file_store_test.go:198-200` does. A test never asserts on a path under `t.TempDir()` being free of links:
on macOS it sits under `/var`, itself a link (E28). Lint shapes the helpers: `funlen` 60, `gocognit` 15 and `nestif` 4
(`.golangci.yml`). `splitForgeIndexText` therefore calls `findForgeBlockLines` and `parseIndexPointLine`
rather than nesting loops. Lines are split with `strings.SplitAfter(text, "\n")`, so joining them gives
back the exact bytes. Do not use `bufio.Scanner`, which has a line-length limit
(`internal/repositories/simulaterepositories/simulation_repository.go:191`).

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | empty FORGE.md | `HasForgeBlock` false, all fields empty; save writes the block as lines 1–4 |
| E02 | whitespace-only file (`"  \n"`) | kept as user text; save writes `"  \n\n"` + block |
| E03 | user text without a final newline | `\n` added, then a blank line, then the block (R12.4); no other byte changes |
| E04 | CRLF line ends in the user text | user bytes kept with `\r\n`; the block itself is written with `\n` |
| E05 | marker line with leading spaces or `\r\n` | still a marker (R12.5); the line and everything inside the block are replaced by the rendered block on save |
| E06 | start marker with no end marker | no block; the dangling marker stays user text; save appends a new block, and the next read pairs the new block (R12.5), so no user line is ever swallowed |
| E07 | end marker with no start marker | stays user text; no block |
| E08 | two complete blocks | the last one is Forge's; the earlier pair stays user text unchanged |
| E09 | end marker above the start marker only | no block; both stay user text |
| E10 | unicode (`·`, emoji, CJK) in user text and descriptions | bytes kept exactly; no rune or byte limit |
| E11 | file of 300 lines | read and written whole, no warning (D07, R12.8) |
| E12 | the same path twice inside the block | first kept, second dropped (R12.2) |
| E13 | point line variants: indented, empty description, no backtick-colon after the path, empty path (two backticks in a row) | indented and empty description are points; the other two are dropped (R12.7) |
| E14 | FORGE.md missing | `ForgeIndexExists` false; both finds return an `fs.ErrNotExist` error |
| E15 | read fails (disk error) | the store's error comes back unchanged from both finds |
| E16 | write fails (disk full) | `SaveForgeIndex` returns `testutil.ErrDiskFull` unchanged. Leaving the old file untouched on disk is `LocalFileStore`'s atomic rename, already covered by the storage tests, so it is not re-tested here |
| E17 | project folder path with spaces, on the real disk | FORGE.md written in that folder; `StorageLocation` names it |
| E18 | `\n` or `\r` inside a point's path or description | written as spaces; the file re-reads to the same number of points |
| E19 | no points | block = markers + heading (3 lines) |
| E20 | save the same index twice | identical bytes (R12.3) |
| E21 | heading line edited by the user inside the block | dropped and rewritten as the fixed heading on the next save (D13) |
| E22 | the user writes a complete marker pair **below** Forge's block (for example a fenced example) | known limit of OQ1/OQ4: that lower pair becomes Forge's block, its non-point lines are dropped on the next save, and the earlier real block stays as user text. Pinned by a T20 case so the behaviour is visible |
| E23 | `ForgeIndexExists` store error | `false` and the error unchanged (R04.7) |
| E24 | text `"\n"` or CRLF text `"a\r\n\r\n"` without a block | already blank: no extra blank line is added before the block (R12.4) |
| E25 | FORGE.md is a link to `.forge/credentials.json` holding a secret | both finds return `storage.ErrSymbolicLink`; the secret is in neither the result nor the error text (R04.8) |
| E26 | FORGE.md is a dangling link (target missing) | `ForgeIndexExists` true (init keeps it, D42); both finds `ErrSymbolicLink`, not `fs.ErrNotExist`, so S03 warns instead of treating FORGE.md as missing |
| E27 | FORGE.md is a link to a folder | same as E25: `ErrSymbolicLink` from both finds; `ForgeIndexExists` true |
| E28 | the project folder is reached through a linked parent folder (macOS `t.TempDir()` under `/var` → `/private/var`) | not refused: `IsSymbolicLink` checks only the last path element (R04.11) |
| E29 | `Lstat` fails with something other than "missing" (a parent path element is a file: ENOTDIR) | `IsSymbolicLink` returns `false` and the error unchanged; the repository returns it unchanged from all three read paths (R04.8, R04.9) |
| E30 | store without `IsSymbolicLink` (`MemoryFileStore`, `testutil.FailingFileStore`) | reports no link; behaviour exactly as before the amendment (D44) |
| E31 | FORGE.md is swapped for a link between the check and the read | not prevented; accepted gap (D43): the racing process already runs as the user and can read the secret directly |
| E32 | `SaveForgeIndex` while FORGE.md is a link | the link is replaced by a regular file; the target keeps its bytes (R04.10) |
| E33 | FORGE.md is a hard link to a secret file | not detected (a hard link is a regular file); git stores no hard links, so a cloned repo cannot ship one. Known limit (D44) |
| E34 | the host refuses to create symbolic links | the disk link tests skip with `t.Skipf` (as `local_file_store_test.go:198-200`); the fake-store tests T27 and T29 still run |
| E35 | the repo ships `FORGE.md.tmp` as a symbolic link (to `~/.bashrc`, `~/.ssh/authorized_keys`, or a missing file) next to a regular or missing FORGE.md | handled (R04.14, D29). `WriteFile` makes its own new temporary file (exclusive create, random name) and never opens `FORGE.md.tmp`. FORGE.md becomes a regular file with the new text, the link's target keeps its bytes, and the link stays where it is, untouched. Today (`local_file_store.go:51-52`) the text is written into the target and the link is moved onto FORGE.md |
| E36 | dangling link at `FORGE.md.tmp` | the missing target is not created (R04.14); the link is left as it is |
| E37 | stale regular `FORGE.md.tmp` from an older Forge's crash, mode 0444 | not opened, so it does not block the save (today `os.WriteFile` fails with permission denied). It is left as it is, bytes and mode (D47) |
| E38 | a folder named `FORGE.md.tmp` | does not block the save (today: "is a directory"); left as it is |
| E39 | a stale temporary file in the new shape (`.write-<random>.tmp`) from an earlier crash | the next write picks a new random name, so it never meets the stale file; the stale file is left and still hidden by `ListFiles` (D47) |
| E40 | rename fails (the target path is a non-empty folder) | `WriteFile` returns the rename error and removes its temporary file; nothing ending in `.tmp` is left (R04.16). Today the temp file stays behind |
| E41 | the target's folder is read-only | the exclusive `OpenFile` fails; its error comes back unchanged and no file is created (R04.16) |
| E42 | the process umask is stricter than 022 (for example 077) | unchanged from today: `filePermission` is the create mode, so the file gets 0644 minus the umask (0600 under 077) (R04.15, D46). T33 compares against a file the test itself creates with `filePermission`, so it holds under any umask |
| E43 | two writes of the same path at the same moment | each has its own temporary file; the last rename wins and the bytes are never mixed (today both share `<file>.tmp`). No test: it follows from the unique names |
| E44 | a target name near the file-name length limit (255 bytes), for example an adopted prompt path (`internal/services/adopt/adopt_service.go:303`) or a user file copied by update (`internal/repositories/monitorrepositories/update_workspace_repository.go:231`) | not a regression: the temporary name is `.write-` + `rand.Text()` + `.tmp`, the same length for every target, so any name that saves today still saves (today the temp name is the target's name + 4 bytes). No test |
| E45 | Windows | `O_EXCL` maps to create-new, so the same guarantee holds; the mode rows skip there (section 5) |
| E46 | a write fails after the temporary file was created (disk full during write, or close fails) | the temporary file is removed and the error is joined with any remove error (R04.16). Not reachable on a real disk in a unit test; accepted untested (D47), as `WriteSecretFile`'s same cleanup (`local_file_store.go:74-76`) has no disk test. The rename row of T35 proves the same remove-and-join shape |

## 7. Test plan (TDD order)
| id | requirement | level (unit/command/e2e) | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R04.6 | unit | TestForgeIndexErrorsHaveTheirExitAndErrorCodes | internal/apperrors/sharederrors/forge_index_errors_test.go | both errors: exit 1, their error codes, message names path and cause |
| T02 | R04.6 | unit | TestWrappingForgeIndexErrorsKeepsTheCause | internal/apperrors/sharederrors/forge_index_errors_test.go | `errors.Is(err, cause)` and `errors.As` to each type with `Path` set |
| T03 | R06.1 | unit | TestForgeIndexHeaderTemplateHasElevenLinesAndEachTokenOnce | internal/assets/forge_index_assets_test.go | 11 `\n`, ends in `\n\n`, each token exactly once, no other `{{`, no marker |
| T04 | R04.3 | unit | TestForgeIndexRepositoryReportsWhetherFORGEmdExists | internal/repositories/sharedrepositories/forge_index_repository_test.go | false on an empty store, true after save (E14) |
| T04b | R04.7 | unit | TestForgeIndexRepositoryReturnsTheStoreExistsError | internal/repositories/sharedrepositories/forge_index_repository_test.go | a local fake store whose `FileExists` returns `testutil.ErrDiskFull` → `false` and `errors.Is(err, testutil.ErrDiskFull)`; the fake has no `IsSymbolicLink`, so the fallback reports no link first (E23, E30) |
| T05 | R04.4 | unit | TestForgeIndexRepositoryFindTextOfAMissingFileIsNotExist | internal/repositories/sharedrepositories/forge_index_repository_test.go | `errors.Is(err, fs.ErrNotExist)` for both finds; `FindForgeIndex` returns nil (E14) |
| T06 | R04.4 | unit | TestForgeIndexRepositoryFindTextReturnsTheBytesUnchanged | internal/repositories/sharedrepositories/forge_index_repository_test.go | text with CRLF, unicode and no final newline comes back identical (E04, E10) |
| T07 | R04.4 | unit | TestForgeIndexRepositoryReturnsTheStoreReadError | internal/repositories/sharedrepositories/forge_index_repository_test.go | `testutil.ErrDiskFull` from both finds via a failing read store with no `IsSymbolicLink` (E15, E30) |
| T08 | R04.2 | unit | TestForgeIndexRepositoryReturnsTheStoreWriteError | internal/repositories/sharedrepositories/forge_index_repository_test.go | `SaveForgeIndex` on `testutil.FailingFileStore{}` returns `ErrDiskFull` (E16) |
| T09 | R04.5 | unit | TestForgeIndexRepositoryStorageLocationNamesFORGEmd | internal/repositories/sharedrepositories/forge_index_repository_test.go | `filepath.Join(root, "FORGE.md")` |
| T10 | R04.1 | unit | TestForgeIndexRepositoryWritesFORGEmdInAProjectFolderWithSpaces | internal/repositories/sharedrepositories/forge_index_repository_test.go | real `LocalFileStore` in `t.TempDir()/my project`: the file exists at the root with the rendered text, no temp file left behind; a counting wrapper around the store sees exactly one `WriteFile` and no `AppendFile` (E17) |
| T11 | R06.1 | unit | TestForgeIndexRepositorySavesTheFifteenLineInitFile | internal/repositories/sharedrepositories/forge_index_repository_test.go | header with tokens filled + one point == the 05 template byte for byte; 15 lines |
| T12 | R06.2 | unit | TestForgeIndexRepositoryRendersEachPointOnItsOwnLineInOrder | internal/repositories/sharedrepositories/forge_index_repository_test.go | markers, heading and three points in the given order, exact text |
| T13 | R06.2 | unit | TestForgeIndexRepositoryWritesTheHeadingOnlyWhenThereAreNoPoints | internal/repositories/sharedrepositories/forge_index_repository_test.go | E19 |
| T14 | R12.1 | unit | TestForgeIndexRepositorySplitsUserTextAndTheForgeBlock | internal/repositories/sharedrepositories/forge_index_repository_test.go | user text before and after, points in order, `HasForgeBlock` true |
| T15 | R12.3 | unit | TestForgeIndexRepositoryRoundTripKeepsEveryByte | internal/repositories/sharedrepositories/forge_index_repository_test.go | find + save of a file with CRLF and unicode user text outside a rendered block → identical bytes; saving twice → same bytes (E20) |
| T16 | R12.4 | unit | TestForgeIndexRepositoryWithoutABlockKeepsAllTextAsUserText | internal/repositories/sharedrepositories/forge_index_repository_test.go | table: empty, whitespace-only and plain text → `HasForgeBlock` false, non-nil empty `Points` (E01, E02) |
| T17 | R12.4 | unit | TestForgeIndexRepositoryAppendsTheBlockAfterOneBlankLine | internal/repositories/sharedrepositories/forge_index_repository_test.go | table: no final `\n`, one final `\n`, already blank (`\n\n`), `"\n"`, `"a\r\n\r\n"`, whitespace-only last line, empty text → exact expected files (E01–E03, E24) |
| T18 | R12.2 | unit | TestForgeIndexRepositoryDropsNonPointLinesAndDuplicatePaths | internal/repositories/sharedrepositories/forge_index_repository_test.go | edited heading, free text, blank line dropped; duplicate path keeps the first (E12, E21) |
| T19 | R12.7 | unit | TestForgeIndexRepositoryParsesPointLineVariants | internal/repositories/sharedrepositories/forge_index_repository_test.go | table of E13 lines → point or not, with path and description |
| T20 | R12.5 | unit | TestForgeIndexRepositoryPairsTheLastStartMarkerWithTheNextEndMarker | internal/repositories/sharedrepositories/forge_index_repository_test.go | table: dangling start, dangling end, two blocks, end above start, marker with spaces and `\r` → expected split; the dangling start case saved then re-read keeps every user line; a user-written pair below Forge's block is taken as the block (E05–E09, E22) |
| T21 | R12.6 | unit | TestForgeIndexRepositoryWritesLineBreaksInAPointAsSpaces | internal/repositories/sharedrepositories/forge_index_repository_test.go | E18: rendered line has spaces; re-read gives the same point count |
| T22 | R12.8 | unit | TestForgeIndexRepositoryKeepsALongFileWhole | internal/repositories/sharedrepositories/forge_index_repository_test.go | 300 user lines + block: find + save keeps all 300 lines and every point (E11) |
| T23 | R04.11 | unit | TestLocalFileStoreIsSymbolicLinkSeesTheLinkItself | internal/storage/link_check_test.go | real disk, table: regular file → false; link to a file, dangling link, link to a folder → true; missing path → false, nil; a file in a store whose root is reached through a linked folder → false (E26–E28) |
| T24 | R04.11 | unit | TestLocalFileStoreIsSymbolicLinkReturnsOtherLstatErrors | internal/storage/link_check_test.go | `IsSymbolicLink("plain/child")` where `plain` is a file → false, non-nil error that is not `fs.ErrNotExist` (E29) |
| T25 | R04.11 | unit | TestAsLinkCheckingFileStoreKeepsLinkCheckersAndReportsNoLinkForOthers | internal/storage/link_check_test.go | a `*LocalFileStore` comes back as the same value; `NewMemoryFileStore()` and a fake declared in the test file with no `IsSymbolicLink` (storage tests cannot import `testutil`) → false, nil, and reads still reach the wrapped store; also `var _ LinkCheckingFileStore = (*LocalFileStore)(nil)` (E30) |
| T26 | R04.8 | unit | TestForgeIndexRepositoryRefusesToReadFORGEmdThroughALink | internal/repositories/sharedrepositories/forge_index_repository_test.go | real `LocalFileStore`, table: link to a `.forge/credentials.json` holding a secret, dangling link, link to a folder → both finds `errors.Is(err, storage.ErrSymbolicLink)`, not `fs.ErrNotExist`, `""` / `nil`, error text without the secret (E25–E27) |
| T27 | R04.8, R04.12 | unit | TestForgeIndexRepositoryChecksForALinkBeforeEveryRead | internal/repositories/sharedrepositories/forge_index_repository_test.go | memory-backed fake holding a FORGE.md whose `IsSymbolicLink` returns true → both finds `ErrSymbolicLink` and the fake's `ReadFile` counter stays 0; a second call is refused again (no cached answer); the fake is given to `NewForgeIndexRepository` as a plain `storage.FileStore`, so the refusal proves the constructor kept the fake's own check (R04.12) |
| T28 | R04.9 | unit | TestForgeIndexRepositoryReportsALinkedFORGEmdAsExistingWithoutFollowingIt | internal/repositories/sharedrepositories/forge_index_repository_test.go | real disk: dangling link and link to a file → true, nil; the T27 fake with a link → true and its `FileExists` counter stays 0 (E26) |
| T29 | R04.8, R04.9 | unit | TestForgeIndexRepositoryReturnsTheLinkCheckError | internal/repositories/sharedrepositories/forge_index_repository_test.go | memory-backed fake whose `IsSymbolicLink` returns `testutil.ErrDiskFull` → `ForgeIndexExists` false + `ErrDiskFull`; both finds `ErrDiskFull`; `ReadFile` and `FileExists` counters stay 0 (E29) |
| T30 | R04.10 | unit | TestForgeIndexRepositorySaveReplacesALinkAndKeepsItsTarget | internal/repositories/sharedrepositories/forge_index_repository_test.go | real disk: FORGE.md links to `target.md`; save → `os.Lstat` shows a regular file with the rendered text; `target.md` bytes unchanged (E32) |
| T32 | R04.13, R04.14 | unit | TestLocalWriteFileNeverWritesThroughALinkAtTheTemporaryPath | internal/storage/local_file_store_test.go | real disk, table: `FORGE.md.tmp` links to a file in a second `t.TempDir()` holding `"keep\n"`, with FORGE.md missing and with FORGE.md present; a dangling `FORGE.md.tmp` link to a missing path in the second folder → `WriteFile("FORGE.md", data)` is nil; `os.Lstat` shows FORGE.md is a regular file holding `data`; the target still holds `"keep\n"`, or is still missing; `FORGE.md.tmp` is still a link with the same `os.Readlink` text; the root holds only FORGE.md and FORGE.md.tmp. Skips when `os.Symlink` fails (E35, E36) |
| T33 | R04.15 | unit | TestLocalWriteFileGivesTheFileTheStoreFileMode | internal/storage/local_file_store_test.go | real disk, table: new file; replacing a file set to 0600 by `os.Chmod`; with a stale regular `x.json.tmp` set to 0666 by `os.Chmod` next to it → `os.Stat(x.json).Mode().Perm()` equals the mode of a reference file the test creates with `os.OpenFile(ref, O_WRONLY\|O_CREATE\|O_EXCL, filePermission)`, so the check holds under any umask. The stale row fails today (`os.WriteFile` reuses the stale file and keeps its 0666). Skips on Windows |
| T34 | R04.14 | unit | TestLocalWriteFileIsNotBlockedByStaleTemporaryFiles | internal/storage/local_file_store_test.go | real disk, table: regular `FORGE.md.tmp` holding `"stale"` with mode 0444; folder `FORGE.md.tmp` holding a file; regular `.write-STALE.tmp` (new shape) → `WriteFile` nil, FORGE.md holds `data`, each stale entry keeps its bytes (and mode), `ListFiles(".")` is `["FORGE.md"]` (E37–E39) |
| T35 | R04.16 | unit | TestLocalWriteFileLeavesNoTemporaryFileWhenItFails | internal/storage/local_file_store_test.go | real disk, table: the target `FORGE.md` is a non-empty folder → `errors.As(err, &linkError)` with `*os.LinkError` (the rename error, joined), folder and its file unchanged, `assertNoTemporaryFilesLeft(root)` (fails today: `FORGE.md.tmp` stays); the root is read-only (0555) → `errors.Is(err, fs.ErrPermission)` and `errors.As` to `*fs.PathError` with `Op == "open"` (unchanged), `os.ReadDir(root)` empty (skips as root and on Windows); `writeAndCloseFile` on an `*os.File` already closed → `errors.Is(err, os.ErrClosed)`. The closed-file row proves only the helper's error, not `WriteFile`'s removal after it: that removal has no disk trigger and is untested by decision (D47, E46) |
| T36 | R04.17 | unit | TestLocalWriteFileTemporaryNamesAreSkippedByListFiles | internal/storage/local_file_store_test.go | `temporaryFilePath(filepath.Join(root, "FORGE.md"))` is in `root`, its base starts with `temporaryFilePrefix` and ends with `.tmp`, `isTemporaryFileName` is true for it, and two calls give different paths; for `filepath.Join(root, "a", "state.json")` the folder is `root/a`; for a 250-byte target name the base is no longer than for `FORGE.md`. A file created at such a path next to a written FORGE.md → `ListFiles(".")` is `["FORGE.md"]` (E44) |
| T31 | R04.12 | e2e (handed to S06) | TestForgeMdLinkedToASecretIsNeitherInlinedNorRewritten | tests/e2e/ (file chosen by S06) | real binary, project whose FORGE.md links to a secret file: the builder prompt holds no secret, FORGE.md is still a link after a phase passes, and a warning is printed; proves the production store keeps the link check (D44) |

## 8. Out of scope
- Filling the header tokens, the goal rules (line breaks → spaces, empty-goal line D04), the per-phase point
  table, replace-by-path when adding points, `LineCount`, and keeping an existing file at init: all S03
  (`ForgeIndexService`, `ToNewForgeIndex`).
- Deciding when to write (FORGE.md missing after a phase → nothing written, D19): S03.
- Logging: repositories do not log (`.golangci.yml` depguard `no-logging-in-repositories`).
- Wiring the repository on `App.ProjectFileStore` in `internal/app/app.go`: S04 and S06.
- Inlining FORGE.md into prompts (R08, R09): S05.
- Concurrent edits by the user during a save (05 Risk 7): last writer wins. No locking is added.
- Closing the gap between the link check and the read (`O_NOFOLLOW`, or open + Fstat + `os.SameFile`): not done (D43).
- Hard links, and links in parent folders of FORGE.md: not checked (D44, E28, E33).
- Wrapping `storage.ErrSymbolicLink` in `ErrReadingForgeIndex`, the warn lines, and what init prints for a kept link:
  S03, S05 and S04, unchanged by this amendment. A linked FORGE.md is reported as kept at init and warned about on
  every later read (D18); an extra init hint for links is not added.
- A link check on `SaveForgeIndex` for `FORGE.md` itself: not needed, the rename replaces the link (R04.10). A link at
  `FORGE.md.tmp` is handled in `LocalFileStore.WriteFile` (R04.14), not in the repository.
- Removing stale `*.tmp` files or links: not done; they are never touched (D47). `WriteSecretFile`'s behaviour, the
  memory store, `AppendFile` (it opens the target itself with `O_APPEND|O_CREATE` and follows a link there) and the
  deployer's own `writeFileAtomically`: unchanged. Its eight callers append Forge's own logs (run index and output, claims,
  alerts, notifications, labels, audit, events), never FORGE.md. A link at one of those paths is the same class of hole:
  OPEN for the human as a follow-up (OQ17, D49).
- Changing the file mode: not done; it stays umask-based as today (D46). Links in a parent folder of the target are
  still followed by `MkdirAll` and the rename, as today (E28).
- S05 is stale on links: its E17, OQ2 (D72) and section 8 propose that `ForgeIndexExists` return an error, and say S06
  must not wire the decorators. Under D28 and D42 that is closed differently; `feature-spec` must re-run S05 to close
  OQ2 and add a real-services test that a linked FORGE.md is neither inlined nor rewritten.
- The e2e proof that production wiring keeps the link check (T31) is handed to S06, the wiring spec (D44).

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| OQ1 | Stray, unpaired or repeated markers: which pair is Forge's block? | The last start marker that has an end marker below it, closed by the first end marker below it. Everything else stays user text, so a dangling marker never swallows user lines (R12.5). Known limit: a complete pair the user writes below Forge's block is taken as the block (E22) |
| OQ2 | How is a block appended to a file that has none? | Add a missing final `\n`, then one blank line unless one is already there. An empty file starts with the block (R12.4) |
| OQ3 | The same path twice inside the block | The first is kept (R12.2) |
| OQ4 | How strict is a marker match? | Exact and case-sensitive after trimming surrounding whitespace. Fenced code is not treated specially, so markers quoted in a code fence count (R12.5, E22) |
| OQ5 | How does the header hold the project name, goal and forge folder? | Plain tokens `{{project_name}}`, `{{goal}}` and `{{forge_folder}}`, each once, filled by string replacement in S03. There is no `text/template`, because the goal is user text (R06.1) |
| OQ6 | A line break inside a point's path or description | Written as a space (R12.6) |
| OQ7 | What counts as a point line inside the block? | A trimmed line ``- `<non-empty path>`: <description>``. The description may be empty. Anything else is dropped (R12.7) |
| OQ8 | D28 says the repository refuses a link "with `ErrReadingForgeIndex`"; which error does the repository itself return? | The raw cause `storage.ErrSymbolicLink`. S03 already wraps every non-missing read error in `ErrReadingForgeIndex` (S03 R04.4, R12.6), so the decorators get `ErrReadingForgeIndex` as D28 wants. Returning the typed error here would be wrapped a second time by S03 (the path printed twice) and break this spec's raw-error rule (section 3). D41 |
| OQ9 | Does `ForgeIndexExists` report a linked FORGE.md? | Yes, true, also for a dangling link, without following it. Init then keeps it untouched (D03) instead of failing or writing over it; later reads refuse it and warn (R04.9). D42 |
| OQ10 | Close the gap between the link check and the read? | No. Only a process that swaps FORGE.md during the read can use it; it runs as the user with write access to the project, so it can read `.forge/credentials.json` itself. Agent file tools write regular files and cannot make links. Closing it needs `O_NOFOLLOW` (Unix-only `syscall`) or a second read method on every store (E31). D43 |
| OQ11 | What does a store without `IsSymbolicLink` report, and are hard links checked? | No link. Memory and fake stores hold no links, and only `LocalFileStore` is a production store (`internal/app/app.go:163-164`); failing closed would change the failing-store errors S03 T13 and S04 T08 assert. Hard links are not checked: git cannot ship them (E33). D44 |
| OQ12 | A symbolic link at the temporary path `FORGE.md.tmp` is followed by `WriteFile` (E35) | **Resolved by D29** (build-feature default, flagged at the RFC gate): S02 changes `WriteFile` so it never opens an existing entry at its temporary path (R04.13–R04.17). It was D45 |
| OQ13 | Which temporary name, and how is it created? | `os.OpenFile(<target folder>/.write-<rand.Text()>.tmp, O_WRONLY\|O_CREATE\|O_EXCL, filePermission)`. Exclusive create never opens an existing entry or link (on Windows Go maps it to create-new without following reparse points). The 26-character random part (`crypto/rand.Text`) cannot be guessed, so a planted entry cannot block it and no retry loop is needed; a clash fails closed with the error. The name leaves out the target's name, so a long target name is not cut short (E44). Kept in the target's folder so the rename stays on one file system and atomic. The fixed dot prefix (as `secretTemporaryPattern`, `local_file_store.go:18`) hides a leftover in `ls`, and the `.tmp` suffix keeps it out of `ListFiles`. Not `os.CreateTemp`: it forces mode 0600 and would need a `Chmod` that ignores the umask (R04.13, R04.17). D46 |
| OQ14 | Which mode does the written file get? | The same as today: `filePermission` is the create mode, so a fresh file is 0644 minus the umask, as with `os.WriteFile`. This keeps D29's "file mode" promise. One difference: a stale `<file>.tmp`'s mode no longer leaks in (today `os.WriteFile` reuses it) (R04.15, E42). D46 |
| OQ15 | What happens to a stale `<file>.tmp`, or to an old temporary file in the new shape? | Never opened, followed, renamed or removed. It does not block a write, and `ListFiles` keeps hiding it. Forge does not clean it up, because removing an entry a repo shipped is a second way to touch files Forge did not make (R04.14). D47 |
| OQ16 | Failure cleanup | On a write, close or rename failure, remove the temporary file and join the errors, as `WriteSecretFile` (`local_file_store.go:74-79`). Errors stay raw. A new `writeAndCloseFile(file, data)` without a `Chmod`; `writeAndCloseSecretFile` stays as it is. The removal after a write or close failure has no disk test (E46) (R04.16). D47 |
| OQ17 | `AppendFile` (`local_file_store.go:115`, `O_APPEND\|O_CREATE`) follows a link at a log path the same way (8 callers, for example `.forge/events.jsonl`, `research/claims.jsonl`). Fix it here? | **Open for the human, no default.** Not fixed here: no repo-shipped project-root file is appended to, and the fix (`O_NOFOLLOW` is Unix-only, or an Lstat check before the open) is its own decision. S02's Owns gains only `WriteFile` and `local_file_store_test.go` (D48). D49 |

## 10. Verification
```bash
go build ./... && go vet ./...
go test ./internal/models/sharedmodels/... ./internal/apperrors/sharederrors/... ./internal/assets/... ./internal/storage/... ./internal/repositories/sharedrepositories/...
make lint
make verify
```
