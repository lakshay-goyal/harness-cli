# Brief · S02 forge-index-store

## Task row (08-workflow.md)
| id | slug | requirements | depends on | wave | tier | files (from 05-architecture) |
|---|---|---|---|---|---|---|
| S02 | forge-index-store | R04, R06, R12 | — | 1 | deep | `internal/models/sharedmodels/forge_index.go`, `internal/apperrors/sharederrors/forge_index_errors.go`, `internal/repositories/sharedrepositories/forge_index_repository{,_test}.go`, `internal/assets/forgeindex/forge_md_header.md`, `internal/assets/forge_index_assets.go` |

Wave 1 runs in parallel with S01 (git-runner); no shared file. S03 (forge-index-service) depends on S02.

## R-cards
- **R04 · Init writes FORGE.md at the project root** (must): `FORGE.md` next to `.forge/`, written atomically, listed in init's output. Test: memory project store holds `FORGE.md`.
- **R06 · FORGE.md is an index: where to look, where to change** (must): fixed sections that point to files, one line each, plus a "where changes go" section. Test: golden-file test of the rendered template.
- **R12 · Forge adds index points as the project grows** (must): add or update one index line per produced file, no duplicates, without going past 100 lines (guidance, D07). Test: after the phase, FORGE.md has its line exactly once.

## Related answers and decisions
- Q03/D03 existing FORGE.md at init is kept untouched.
- Q05b/D06 Forge edits only its own marked block; user lines kept.
- Q06/D07 100 lines is guidance only, no check, no truncation.
- D13 Forge block = lines between `<!-- forge:index:start -->` and `<!-- forge:index:end -->`; inside: one heading and points ``- `<path>`: <description>``, one per path; any other line inside is dropped when Forge rewrites; lines outside kept byte for byte.
- D16 init FORGE.md = fixed 15-line template (embedded asset); goal one line, line breaks → spaces; empty goal → D04 placeholder line.
- D18 FORGE.md write failure at init is a typed error, exit 1; read failure before an agent run is logged only.
- D19 FORGE.md missing when a phase completes → nothing written.
- D20 paths written as seen from the project root (`.forge` by default).
- D24 index points never name denylisted paths.

## Architecture rows for these files (05-architecture.md, 06-contracts.md)
- repositories: `forge_index_repository.go` (FORGE.md ⇄ `ForgeIndex`, on the project store) + test — R04, R06, R12.
- models: `forge_index.go` (`ForgeIndex`, `ForgeIndexPoint`, `ForgeIndexWriteResult`).
- apperrors: `forge_index_errors.go` (`ErrWritingForgeIndex{Path, Err}` exit 1 `forge_index_write_failed`; `ErrReadingForgeIndex{Path, Err}` exit 1 `forge_index_read_failed`).
- assets: `forgeindex/forge_md_header.md`, `forge_index_assets.go` (`var ForgeIndexHeaderTemplate string`).

```go
const ForgeIndexFileName = "FORGE.md"
type ForgeIndexRepository interface {
	ForgeIndexExists() (bool, error)
	FindForgeIndexText() (string, error)               // raw text; an fs.ErrNotExist error when missing
	FindForgeIndex() (*sharedmodels.ForgeIndex, error) // split into user text and the Forge block (D13)
	SaveForgeIndex(index sharedmodels.ForgeIndex) error // rendered, written atomically
	StorageLocation() string                           // FORGE.md's path, for messages
}
func NewForgeIndexRepository(projectFileStore storage.FileStore) ForgeIndexRepository
type ForgeIndexPoint struct{ Path, Description string }
type ForgeIndex struct {
	TextBeforeBlock string // every byte above the start marker, kept as is
	HasForgeBlock   bool
	Points          []ForgeIndexPoint
	TextAfterBlock  string // every byte below the end marker, kept as is
}
type ForgeIndexWriteResult struct {
	Status    string // ForgeIndexWritten = "written" | ForgeIndexKept = "kept"
	Path      string
	LineCount int
}
var ForgeIndexHeaderTemplate string // //go:embed forgeindex/forge_md_header.md
```

Init FORGE.md (05 "Data & files"), always 15 lines:
```markdown
# FORGE.md · demo

Start here. Forge and its agents read this file first. It points to files; it does not copy them.
Keep it under 100 lines. Edit anything outside the Forge block; Forge rewrites only that block.

## Goal
post to X

## Where changes go
- Change the workflow through Forge (`forge update "<change>"`); never hand-edit `.forge/`.

<!-- forge:index:start -->
## Index (kept by Forge)
- `.forge/state.json`: phases and gates of this project.
<!-- forge:index:end -->
```
Empty goal → line 7 is ``No goal yet. Write it here, or set it with `forge intake "<goal>"`.`` `.forge` is the D20 forge folder path.
Reuse: project_repository.go (shape), credentials_repository.go:76 (keep user lines), project_errors.go:41-56 (error shape), profile_assets.go:1-8 (embed), local_file_store.go WriteFile (atomic).
Risk 7: read-modify-write; phase methods run one at a time.

## Amendment · D28 (2026-12-11)
The Owns cell now also lists `internal/storage/link_check{,_test}.go` and one link-check method in
`internal/storage/local_file_store.go` (D28), plus `forge_index_errors_test.go` and `forge_index_assets_test.go` (D27).
D28: Forge never reads FORGE.md through a symbolic link; init keeps a linked FORGE.md untouched (D03). Threat: S05 E17, OQ2, D72.
