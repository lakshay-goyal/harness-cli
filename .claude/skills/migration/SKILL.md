---
name: migration
description: Changes the format of a file Forge stores (.forge/state.json, intent.yaml, spec.yaml…) safely — bumps the schema version, adds a versioned up-migration that upgrades old files on load, updates the model and the new-project default. Never runs against real user data. Use whenever a stored model's shape changes.
argument-hint: "<which file/model changes and how>"
---

# migration: change a stored file format

Forge has no database. Its "schema" is the set of files in `.forge/`. Each model has a `SchemaVersion` constant
(for example `sharedmodels.CurrentProjectStateSchemaVersion`).

## Steps (all in one change)
1. **Model.** Change the struct in `internal/models/<phase>models/<thing>.go` and bump its `Current…SchemaVersion` by 1.
2. **Up-migration.** Add `internal/migrations/<thing>_v<old>_to_v<new>.go`. It holds one function that turns
   old JSON into new JSON (a `map[string]any`), sets defaults for new fields, and sets the new version.
   (The first migration also creates `internal/migrations/` and a small `Upgrade<Thing>(data []byte) ([]byte, error)`
   that applies the steps in order.)
3. **Repository.** The repository calls `Upgrade<Thing>` on load, before `json.Unmarshal`. A newer version than the
   code knows → a typed error (`ErrUnsupportedSchemaVersion`, exit 1).
4. **New-project default.** Update the mapper that creates new instances, so new files start at the new version.
5. **Fixtures.** Add `tests/fixtures/<thing>_v<old>.json` (a real old file) and a test that loads it and gets the new shape.
6. **Docs.** Update the "Data" section of the feature README and record the change in `decisions.md`.

## Rules
- A migration is **never** removed or edited once merged. Add a new one instead.
- Only write files for review. Never run a migration against a user's real `.forge/` folder.
- Down-migrations aren't needed (it's a local CLI). Undo by restoring the old binary and file.

## Checks
```bash
go test ./internal/migrations/... ./internal/repositories/...
make verify
```
