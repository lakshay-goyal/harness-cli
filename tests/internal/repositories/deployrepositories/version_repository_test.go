package deployrepositories_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"reflect"
	"testing"
	"time"

	deployrepositories "harness_cli/internal/repositories/deployrepositories"

	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// versionRepositoryMetaExample is the §4.3 meta.json example with full 64-hex hashes.
const versionRepositoryMetaExample = `{
  "schema_version": 1,
  "version": "v1.3.0",
  "parent_version": "v1.2.0",
  "bump": "minor",
  "trigger": { "kind": "monitor_alert", "detail": "voice score drifting" },
  "spec_hash": "3f1c0e8a9b7d6c5e4f3a2b1c0d9e8f7a6b5c4d3e2f1a0b9c8d7e6f5a4b3c2d1e",
  "lock_hash": "a1b2c3d4e5f60718293a4b5c6d7e8f90a1b2c3d4e5f60718293a4b5c6d7e8f90",
  "verdict": "pass_with_warnings",
  "files": [
    { "path": "diff.json",        "sha256": "0d4c000000000000000000000000000000000000000000000000000000000001" },
    { "path": "forge.lock",       "sha256": "a1b2c3d4e5f60718293a4b5c6d7e8f90a1b2c3d4e5f60718293a4b5c6d7e8f90" },
    { "path": "prompts/draft.md", "sha256": "77e1000000000000000000000000000000000000000000000000000000000002" },
    { "path": "report.json",      "sha256": "c9a0000000000000000000000000000000000000000000000000000000000003" },
    { "path": "spec.yaml",        "sha256": "5b2e000000000000000000000000000000000000000000000000000000000004" }
  ],
  "content_hash": "e3b0000000000000000000000000000000000000000000000000000000000005",
  "created_at": "2026-11-28T09:00:00Z"
}`

// versionRepositoryIndexExample is the §4.3 index.json example.
const versionRepositoryIndexExample = `{ "schema_version": 1, "versions": [
  { "version": "v1.0.0", "recorded_at": "2026-11-01T09:00:00Z" },
  { "version": "v1.1.0", "recorded_at": "2026-11-10T09:00:00Z" },
  { "version": "v1.2.0", "recorded_at": "2026-11-20T09:00:00Z" },
  { "version": "v1.3.0", "recorded_at": "2026-11-28T09:00:00Z" } ] }`

// versionRepositoryLiveExample is the §4.3 live.json example after promoting v1.3.0 and rolling back.
const versionRepositoryLiveExample = `{ "schema_version": 1, "live_version": "v1.2.0", "updated_at": "2026-11-29T13:05:00Z", "changes": [
  { "at": "2026-11-01T10:00:00Z", "kind": "promote", "to_version": "v1.0.0" },
  { "at": "2026-11-10T10:00:00Z", "kind": "promote", "from_version": "v1.0.0", "to_version": "v1.1.0" },
  { "at": "2026-11-20T10:00:00Z", "kind": "promote", "from_version": "v1.1.0", "to_version": "v1.2.0" },
  { "at": "2026-11-28T10:00:00Z", "kind": "promote", "from_version": "v1.2.0", "to_version": "v1.3.0" },
  { "at": "2026-11-29T13:05:00Z", "kind": "rollback", "from_version": "v1.3.0", "to_version": "v1.2.0",
    "cause": "monitor_trip", "note": "canary success rate 0.60 < 0.95" } ] }`

// versionRepositoryWriteFile puts a file into a memory store and fails the test on an error.
func versionRepositoryWriteFile(t *testing.T, fileStore storage.FileStore, relativePath string, data []byte) {
	t.Helper()

	if err := fileStore.WriteFile(relativePath, data); err != nil {
		t.Fatalf("could not write %s: %v", relativePath, err)
	}
}

// T08 (R15, §4.3, §4.6; finder E26): the §4.3 files decode and come back equal after a save; a missing index is an
// empty version-1 index, a missing live pointer is nil, a missing meta is fs.ErrNotExist, bad JSON is a
// *VersionDecodeError naming the file, and the repository checks nothing else.
func TestVersionRepositoryRoundTripsIndexLiveAndMeta(t *testing.T) {
	t.Run("meta", func(t *testing.T) {
		forgeStore := storage.NewMemoryFileStore()
		versionRepositoryWriteFile(t, forgeStore, "versions/v1.3.0/meta.json", []byte(versionRepositoryMetaExample))
		repository := deployrepositories.NewVersionRepository(forgeStore, storage.NewMemoryFileStore())

		meta, err := repository.FindVersionMeta("v1.3.0")

		if err != nil {
			t.Fatalf("expected the example to decode, got %v", err)
		}
		if meta.SchemaVersion != 1 || meta.Version != "v1.3.0" || meta.ParentVersion != "v1.2.0" || meta.Bump != "minor" || meta.Verdict != "pass_with_warnings" {
			t.Errorf("unexpected meta %+v", meta)
		}
		if meta.Trigger != (deploymodels.VersionTrigger{Kind: "monitor_alert", Detail: "voice score drifting"}) || len(meta.Files) != 5 || meta.Files[2].Path != "prompts/draft.md" {
			t.Errorf("unexpected trigger or files %+v", meta)
		}
		if !meta.CreatedAt.Equal(time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)) {
			t.Errorf("unexpected created_at %v", meta.CreatedAt)
		}
		if err := repository.SaveVersionMeta(meta); err != nil {
			t.Fatalf("expected the save to work, got %v", err)
		}
		reloaded, err := repository.FindVersionMeta("v1.3.0")
		if err != nil || !reflect.DeepEqual(reloaded, meta) {
			t.Errorf("expected the same meta after a save, got %+v (%v)", reloaded, err)
		}
		exists, err := repository.VersionMetaExists("v1.3.0")
		if err != nil || !exists {
			t.Errorf("expected meta to exist, got %v (%v)", exists, err)
		}
	})

	t.Run("index", func(t *testing.T) {
		forgeStore := storage.NewMemoryFileStore()
		versionRepositoryWriteFile(t, forgeStore, "versions/index.json", []byte(versionRepositoryIndexExample))
		repository := deployrepositories.NewVersionRepository(forgeStore, storage.NewMemoryFileStore())

		index, err := repository.FindVersionIndex()

		if err != nil || index.SchemaVersion != 1 || len(index.Versions) != 4 || index.Versions[3].Version != "v1.3.0" {
			t.Fatalf("expected the four example versions, got %+v (%v)", index, err)
		}
		if err := repository.SaveVersionIndex(index); err != nil {
			t.Fatalf("expected the save to work, got %v", err)
		}
		reloaded, err := repository.FindVersionIndex()
		if err != nil || !reflect.DeepEqual(reloaded, index) {
			t.Errorf("expected the same index after a save, got %+v (%v)", reloaded, err)
		}
	})

	t.Run("live", func(t *testing.T) {
		forgeStore := storage.NewMemoryFileStore()
		versionRepositoryWriteFile(t, forgeStore, "versions/live.json", []byte(versionRepositoryLiveExample))
		repository := deployrepositories.NewVersionRepository(forgeStore, storage.NewMemoryFileStore())

		pointer, err := repository.FindLivePointer()

		if err != nil || pointer == nil || pointer.LiveVersion != "v1.2.0" || len(pointer.Changes) != 5 {
			t.Fatalf("expected the example pointer, got %+v (%v)", pointer, err)
		}
		lastChange := pointer.Changes[4]
		if lastChange.Kind != "rollback" || lastChange.FromVersion != "v1.3.0" || lastChange.Cause != "monitor_trip" || lastChange.Note != "canary success rate 0.60 < 0.95" {
			t.Errorf("unexpected rollback change %+v", lastChange)
		}
		if pointer.Changes[0].FromVersion != "" {
			t.Errorf("expected no from_version on the first promote, got %q", pointer.Changes[0].FromVersion)
		}
		if err := repository.SaveLivePointer(pointer); err != nil {
			t.Fatalf("expected the save to work, got %v", err)
		}
		reloaded, err := repository.FindLivePointer()
		if err != nil || !reflect.DeepEqual(reloaded, pointer) {
			t.Errorf("expected the same pointer after a save, got %+v (%v)", reloaded, err)
		}
		storedData, err := forgeStore.ReadFile("versions/live.json")
		if err != nil || bytes.Count(storedData, []byte(`"from_version"`)) != 4 {
			t.Errorf("expected from_version left out of the first change only, got %s", storedData)
		}
	})

	t.Run("missing files", func(t *testing.T) {
		repository := deployrepositories.NewVersionRepository(storage.NewMemoryFileStore(), storage.NewMemoryFileStore())

		index, indexError := repository.FindVersionIndex()
		pointer, pointerError := repository.FindLivePointer()
		_, metaError := repository.FindVersionMeta("v1.0.0")
		exists, existsError := repository.VersionMetaExists("v1.0.0")

		if indexError != nil || index == nil || index.SchemaVersion != 1 || len(index.Versions) != 0 {
			t.Errorf("expected an empty version-1 index, got %+v (%v)", index, indexError)
		}
		if pointerError != nil || pointer != nil {
			t.Errorf("expected nil, nil for a missing live.json, got %+v (%v)", pointer, pointerError)
		}
		if !errors.Is(metaError, fs.ErrNotExist) {
			t.Errorf("expected fs.ErrNotExist for a missing meta, got %v", metaError)
		}
		if existsError != nil || exists {
			t.Errorf("expected no meta, got %v (%v)", exists, existsError)
		}
	})

	decodeCases := []struct {
		name     string
		path     string
		findFile func(repository deployrepositories.VersionRepository) error
	}{
		{name: "index", path: "versions/index.json", findFile: func(repository deployrepositories.VersionRepository) error {
			_, err := repository.FindVersionIndex()
			return err
		}},
		{name: "live", path: "versions/live.json", findFile: func(repository deployrepositories.VersionRepository) error {
			_, err := repository.FindLivePointer()
			return err
		}},
		{name: "meta", path: "versions/v1.0.0/meta.json", findFile: func(repository deployrepositories.VersionRepository) error {
			_, err := repository.FindVersionMeta("v1.0.0")
			return err
		}},
	}
	for _, testCase := range decodeCases {
		t.Run("bad JSON in "+testCase.name, func(t *testing.T) {
			forgeStore := storage.NewMemoryFileStore()
			versionRepositoryWriteFile(t, forgeStore, testCase.path, []byte("{"))
			repository := deployrepositories.NewVersionRepository(forgeStore, storage.NewMemoryFileStore())

			err := testCase.findFile(repository)

			var decodeError *deployrepositories.VersionDecodeError
			if !errors.As(err, &decodeError) || decodeError.Path != testCase.path {
				t.Fatalf("expected *VersionDecodeError for %s, got %v", testCase.path, err)
			}
			if decodeError.Error() == "" || errors.Unwrap(decodeError) == nil {
				t.Errorf("expected a message and the decode cause, got %v", decodeError)
			}
		})

		t.Run("storage failure in "+testCase.name, func(t *testing.T) {
			repository := deployrepositories.NewVersionRepository(versionRepositoryUnreadableStore{storage.NewMemoryFileStore()}, storage.NewMemoryFileStore())

			err := testCase.findFile(repository)

			if !errors.Is(err, testutil.ErrDiskFull) {
				t.Errorf("expected the raw storage error, got %v", err)
			}
		})
	}

	t.Run("schema version is not checked here", func(t *testing.T) {
		forgeStore := storage.NewMemoryFileStore()
		versionRepositoryWriteFile(t, forgeStore, "versions/index.json", []byte(`{"schema_version": 2, "versions": []}`))
		repository := deployrepositories.NewVersionRepository(forgeStore, storage.NewMemoryFileStore())

		index, err := repository.FindVersionIndex()

		if err != nil || index.SchemaVersion != 2 {
			t.Errorf("expected schema_version 2 returned for the service to check, got %+v (%v)", index, err)
		}
	})
}

// versionRepositoryUnreadableStore says every file exists but fails every read and listing.
type versionRepositoryUnreadableStore struct {
	*storage.MemoryFileStore
}

// FileExists always says yes, so the repository goes on to read.
func (versionRepositoryUnreadableStore) FileExists(string) (bool, error) { return true, nil }

// ReadFile always fails.
func (versionRepositoryUnreadableStore) ReadFile(string) ([]byte, error) {
	return nil, testutil.ErrDiskFull
}

// ListFiles always fails.
func (versionRepositoryUnreadableStore) ListFiles(string) ([]string, error) {
	return nil, testutil.ErrDiskFull
}

// T09 (R07, R08; finder E11, E12, E13): spec and report come from the forge store, forge.lock and prompts from the
// project store; a missing lock is found=false, an empty lock is found with no bytes, a missing prompts folder is
// empty, and only files directly in prompts/ are returned (no *.tmp, no sub-folder).
func TestVersionRepositoryReadsSourcesFromBothStores(t *testing.T) {
	forgeStore := storage.NewMemoryFileStore()
	projectStore := storage.NewMemoryFileStore()
	versionRepositoryWriteFile(t, forgeStore, "spec.yaml", []byte("forge spec"))
	versionRepositoryWriteFile(t, forgeStore, "reports/verify 1.json", []byte("forge report"))
	versionRepositoryWriteFile(t, projectStore, "spec.yaml", []byte("project spec must not be read"))
	versionRepositoryWriteFile(t, projectStore, "forge.lock", []byte("lock bytes"))
	versionRepositoryWriteFile(t, projectStore, "prompts/draft.md", []byte("draft\x00\xff"))
	versionRepositoryWriteFile(t, projectStore, "prompts/a b.md", []byte("spaced"))
	versionRepositoryWriteFile(t, projectStore, "prompts/draft.md.tmp", []byte("leftover"))
	versionRepositoryWriteFile(t, projectStore, "prompts/sub/nested.md", []byte("nested"))
	repository := deployrepositories.NewVersionRepository(forgeStore, projectStore)

	specData, specError := repository.ReadSpecSource("spec.yaml")
	reportData, reportError := repository.ReadReportSource("reports/verify 1.json")
	lockData, lockFound, lockError := repository.ReadLockSource()
	prompts, promptsError := repository.ReadPromptSources()

	if specError != nil || string(specData) != "forge spec" {
		t.Errorf("expected the forge spec, got %q (%v)", specData, specError)
	}
	if reportError != nil || string(reportData) != "forge report" {
		t.Errorf("expected the forge report, got %q (%v)", reportData, reportError)
	}
	if lockError != nil || !lockFound || string(lockData) != "lock bytes" {
		t.Errorf("expected the project lock, got %q %v (%v)", lockData, lockFound, lockError)
	}
	wantPrompts := []deploymodels.VersionSourceFile{{Path: "prompts/a b.md", Data: []byte("spaced")}, {Path: "prompts/draft.md", Data: []byte("draft\x00\xff")}}
	if promptsError != nil || !reflect.DeepEqual(prompts, wantPrompts) {
		t.Errorf("expected %+v, got %+v (%v)", wantPrompts, prompts, promptsError)
	}

	t.Run("missing sources", func(t *testing.T) {
		emptyRepository := deployrepositories.NewVersionRepository(storage.NewMemoryFileStore(), storage.NewMemoryFileStore())

		_, specError := emptyRepository.ReadSpecSource("spec.yaml")
		_, reportError := emptyRepository.ReadReportSource("reports/x.json")
		lockData, lockFound, lockError := emptyRepository.ReadLockSource()
		prompts, promptsError := emptyRepository.ReadPromptSources()

		if !errors.Is(specError, fs.ErrNotExist) || !errors.Is(reportError, fs.ErrNotExist) {
			t.Errorf("expected fs.ErrNotExist for missing spec and report, got %v and %v", specError, reportError)
		}
		if lockError != nil || lockFound || lockData != nil {
			t.Errorf("expected nil, false, nil for a missing lock, got %q %v (%v)", lockData, lockFound, lockError)
		}
		if promptsError != nil || len(prompts) != 0 {
			t.Errorf("expected no prompts, got %+v (%v)", prompts, promptsError)
		}
	})

	t.Run("empty lock", func(t *testing.T) {
		emptyLockStore := storage.NewMemoryFileStore()
		versionRepositoryWriteFile(t, emptyLockStore, "forge.lock", []byte{})

		lockData, lockFound, lockError := deployrepositories.NewVersionRepository(storage.NewMemoryFileStore(), emptyLockStore).ReadLockSource()

		if lockError != nil || !lockFound || len(lockData) != 0 {
			t.Errorf("expected an empty lock that is found, got %q %v (%v)", lockData, lockFound, lockError)
		}
	})

	t.Run("prompts is a file", func(t *testing.T) {
		fileProjectStore := storage.NewMemoryFileStore()
		versionRepositoryWriteFile(t, fileProjectStore, "prompts", []byte("not a folder"))

		_, err := deployrepositories.NewVersionRepository(storage.NewMemoryFileStore(), fileProjectStore).ReadPromptSources()

		if !errors.Is(err, storage.ErrNotDirectory) {
			t.Errorf("expected the raw ErrNotDirectory, got %v", err)
		}
	})
}

// T10 (R07, R11, R12, §4.6; finder E10): version files land under versions/<version>/ in the forge store, diff.json is
// two-space indented JSON, and locations are the store root plus "/" plus the path.
func TestVersionRepositoryWritesVersionFilesUnderVersionFolder(t *testing.T) {
	forgeStore := storage.NewMemoryFileStore()
	projectStore := storage.NewMemoryFileStore()
	repository := deployrepositories.NewVersionRepository(forgeStore, projectStore)
	promptData := []byte("draft\x00\xff")
	diff := designmodels.SpecDiff{SchemaVersion: 1, AddedNodes: []designmodels.NodeSummary{{ID: "post_linkedin", Kind: "action", Effects: "external_write"}}}

	writeError := repository.WriteVersionFile("v1.0.0", "prompts/draft.md", promptData)
	diffError := repository.SaveVersionDiff("v1.0.0", diff)

	if writeError != nil || diffError != nil {
		t.Fatalf("expected the writes to work, got %v and %v", writeError, diffError)
	}
	storedPrompt, err := forgeStore.ReadFile("versions/v1.0.0/prompts/draft.md")
	if err != nil || !bytes.Equal(storedPrompt, promptData) {
		t.Errorf("expected the prompt at versions/v1.0.0/prompts/draft.md, got %q (%v)", storedPrompt, err)
	}
	readBack, err := repository.ReadVersionFile("v1.0.0", "prompts/draft.md")
	if err != nil || !bytes.Equal(readBack, promptData) {
		t.Errorf("expected ReadVersionFile to return the same bytes, got %q (%v)", readBack, err)
	}
	wantDiff, err := json.MarshalIndent(diff, "", "  ")
	if err != nil {
		t.Fatalf("could not encode the diff: %v", err)
	}
	storedDiff, err := forgeStore.ReadFile("versions/v1.0.0/diff.json")
	if err != nil || !bytes.Equal(storedDiff, wantDiff) {
		t.Errorf("expected two-space indented diff.json, got %s (%v)", storedDiff, err)
	}
	if repository.VersionFilePath("v1.0.0", "prompts/draft.md") != "versions/v1.0.0/prompts/draft.md" {
		t.Errorf("unexpected VersionFilePath %q", repository.VersionFilePath("v1.0.0", "prompts/draft.md"))
	}
	if repository.StorageLocation("versions/v1.0.0/report.json") != forgeStore.RootDirectory()+"/versions/v1.0.0/report.json" {
		t.Errorf("unexpected StorageLocation %q", repository.StorageLocation("versions/v1.0.0/report.json"))
	}
	projectFiles, err := projectStore.ListFiles("")
	if err != nil || len(projectFiles) != 0 {
		t.Errorf("expected nothing written to the project store, got %v (%v)", projectFiles, err)
	}

	t.Run("pointer, index and meta paths", func(t *testing.T) {
		meta := &deploymodels.WorkflowVersionMeta{SchemaVersion: 1, Version: "v1.2.0", Files: []deploymodels.VersionFileRecord{}}

		metaError := repository.SaveVersionMeta(meta)
		indexError := repository.SaveVersionIndex(&deploymodels.VersionIndex{SchemaVersion: 1, Versions: []deploymodels.VersionIndexEntry{}})
		pointerError := repository.SaveLivePointer(&deploymodels.LiveVersionPointer{SchemaVersion: 1, LiveVersion: "v1.2.0", Changes: []deploymodels.LiveVersionChange{}})

		if metaError != nil || indexError != nil || pointerError != nil {
			t.Fatalf("expected the saves to work, got %v, %v, %v", metaError, indexError, pointerError)
		}
		for _, wantPath := range []string{"versions/v1.2.0/meta.json", "versions/index.json", "versions/live.json"} {
			if exists, err := forgeStore.FileExists(wantPath); err != nil || !exists {
				t.Errorf("expected %s in the forge store", wantPath)
			}
		}
	})

	t.Run("local store location", func(t *testing.T) {
		rootDirectory := t.TempDir()
		localRepository := deployrepositories.NewVersionRepository(storage.NewLocalFileStore(rootDirectory), storage.NewLocalFileStore(t.TempDir()))

		location := localRepository.StorageLocation("versions/v1.0.0/report.json")

		if location != rootDirectory+"/versions/v1.0.0/report.json" {
			t.Errorf("expected %s/versions/v1.0.0/report.json, got %q", rootDirectory, location)
		}
	})
}
