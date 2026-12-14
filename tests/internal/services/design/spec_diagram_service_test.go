package design_test

import (
	"bytes"
	"errors"
	"log/slog"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	design "harness_cli/internal/services/design"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// specDiagramRecordingStore counts every read of the store it wraps.
type specDiagramRecordingStore struct {
	types.FileStore
	readCount int
}

// ReadFile counts the read and passes it on.
func (store *specDiagramRecordingStore) ReadFile(relativePath string) ([]byte, error) {
	store.readCount++
	return store.FileStore.ReadFile(relativePath)
}

// FileExists counts the check as a read and passes it on.
func (store *specDiagramRecordingStore) FileExists(relativePath string) (bool, error) {
	store.readCount++
	return store.FileStore.FileExists(relativePath)
}

// specDiagramFakeSpecService is a real SpecService whose SpecHash can be made to fail.
type specDiagramFakeSpecService struct {
	types.SpecService
	hashError error
}

// SpecHash returns the canned error, or the real hash when there is none.
func (service *specDiagramFakeSpecService) SpecHash(spec *designmodels.WorkflowSpec) (string, error) {
	if service.hashError != nil {
		return "", service.hashError
	}
	return service.SpecService.SpecHash(spec)
}

// specDiagramFixture is a diagram service on a Forge store (spec files) and a project store (--out).
type specDiagramFixture struct {
	service      types.SpecDiagramService
	forgeStore   *specDiagramRecordingStore
	projectStore *storage.MemoryFileStore
	logOutput    *bytes.Buffer
}

// specDiagramHashPattern is a SHA-256 as 64 lowercase hex characters.
var specDiagramHashPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

// newSpecDiagramFixture builds a fixture whose Forge store holds the given files (path to testdata name).
func newSpecDiagramFixture(t *testing.T, files map[string]string) *specDiagramFixture {
	t.Helper()
	memoryStore := storage.NewMemoryFileStore()
	for path, testdataName := range files {
		if err := memoryStore.WriteFile(path, testutil.SpecTestdata(t, testdataName)); err != nil {
			t.Fatalf("could not write %s: %v", path, err)
		}
	}
	return newSpecDiagramFixtureOnStore(&specDiagramRecordingStore{FileStore: memoryStore}, nil)
}

// newSpecDiagramFixtureOnStore builds a fixture on any Forge store; a nil spec service means the real one.
func newSpecDiagramFixtureOnStore(forgeStore *specDiagramRecordingStore, specService types.SpecService) *specDiagramFixture {
	fixture := &specDiagramFixture{forgeStore: forgeStore, projectStore: storage.NewMemoryFileStore(), logOutput: &bytes.Buffer{}}
	logger := slog.New(slog.NewTextHandler(fixture.logOutput, nil))
	if specService == nil {
		specService = newTestSpecService(forgeStore)
	}
	fixture.service = design.NewSpecDiagramService(specService, designrepositories.NewVariantRepository(forgeStore), fixture.projectStore, nil, logger)
	return fixture
}

// specDiagramPickedSpecFiles is a Forge store with the picked spec.
func specDiagramPickedSpecFiles() map[string]string {
	return map[string]string{designmodels.DefaultSpecPath: "x_posting_valid.yaml"}
}

// T14 (R12, E19): a bad variant is exit 2 on the field variant, and nothing is read.
func TestRenderDiagramRejectsABadVariantBeforeReading(t *testing.T) {
	for _, variant := range []string{"x", "A", "", "ab", "../a"} {
		t.Run("variant "+variant, func(t *testing.T) {
			fixture := newSpecDiagramFixture(t, specDiagramPickedSpecFiles())

			_, err := fixture.service.RenderDiagram(types.SpecDiagramOptions{Variant: variant, VariantGiven: true})

			var invalidInput *sharederrors.ErrInvalidInput
			if !errors.As(err, &invalidInput) || invalidInput.Field != "variant" {
				t.Fatalf("want ErrInvalidInput on variant, got %v", err)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput || fixture.forgeStore.readCount != 0 {
				t.Errorf("exit = %d, reads = %d", sharederrors.ExitCodeFor(err), fixture.forgeStore.readCount)
			}
		})
	}
}

// T15 (R15, E20, E31, E32): a bad --out is exit 2 on the field out, the spec is not read, nothing is written.
func TestRenderDiagramRejectsBadOutputPaths(t *testing.T) {
	badPaths := []string{"/etc/x.mmd", "../x.mmd", "a/../../x.mmd", "a.txt", "", "   ", "diagram", ".mmd", "dir/.mmd", `\x.mmd`, `a\..\x.mmd`}
	for _, outputFile := range badPaths {
		t.Run("out "+outputFile, func(t *testing.T) {
			fixture := newSpecDiagramFixture(t, specDiagramPickedSpecFiles())

			_, err := fixture.service.RenderDiagram(types.SpecDiagramOptions{OutputFile: outputFile, OutputFileGiven: true})

			var invalidInput *sharederrors.ErrInvalidInput
			if !errors.As(err, &invalidInput) || invalidInput.Field != "out" {
				t.Fatalf("want ErrInvalidInput on out, got %v", err)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput || fixture.forgeStore.readCount != 0 {
				t.Errorf("exit = %d, reads = %d", sharederrors.ExitCodeFor(err), fixture.forgeStore.readCount)
			}
			files, _ := fixture.projectStore.ListFiles("")
			if len(files) != 0 {
				t.Errorf("nothing may be written, found %v", files)
			}
		})
	}
}

// T16 (R11, R14): the picked spec is read, hashed and drawn; the source is the golden diagram.
func TestRenderDiagramReadsThePickedSpec(t *testing.T) {
	fixture := newSpecDiagramFixture(t, specDiagramPickedSpecFiles())

	result, err := fixture.service.RenderDiagram(types.SpecDiagramOptions{})

	if err != nil {
		t.Fatalf("RenderDiagram returned an error: %v", err)
	}
	if result.SpecPath != designmodels.DefaultSpecPath || result.SpecID != "x-scheduled-posts" {
		t.Errorf("path = %q, id = %q", result.SpecPath, result.SpecID)
	}
	if !specDiagramHashPattern.MatchString(result.SpecHash) {
		t.Errorf("hash = %q, want 64 hex characters", result.SpecHash)
	}
	if result.Source != specDiagramGoldenText || result.OutputPath != "" || result.DisplayPath != "" {
		t.Errorf("source or output paths are wrong: %+v", result)
	}
	if len(result.Nodes) != 6 || len(result.Connections) != 6 {
		t.Errorf("nodes = %d, connections = %d, want 6 and 6", len(result.Nodes), len(result.Connections))
	}
}

// T17 (R11): variant b is read through VariantSpecPath.
func TestRenderDiagramReadsTheNamedVariant(t *testing.T) {
	variantPath := designrepositories.NewVariantRepository(storage.NewMemoryFileStore()).VariantSpecPath(designmodels.VariantLetterB)
	fixture := newSpecDiagramFixture(t, map[string]string{variantPath: "x_posting_valid.yaml"})

	result, err := fixture.service.RenderDiagram(types.SpecDiagramOptions{Variant: "b", VariantGiven: true})

	if err != nil {
		t.Fatalf("RenderDiagram returned an error: %v", err)
	}
	if result.SpecPath != variantPath || variantPath != "variants/b/spec.yaml" {
		t.Errorf("spec path = %q, want %q", result.SpecPath, variantPath)
	}
	if result.Source != specDiagramGoldenText {
		t.Errorf("source differs from the golden diagram")
	}
}

// T18 (R13, E18, E23, E30): load errors come back unchanged, with their own exit codes.
func TestRenderDiagramReturnsLoadErrorsUnchanged(t *testing.T) {
	malformedStore := storage.NewMemoryFileStore()
	if err := malformedStore.WriteFile(designmodels.DefaultSpecPath, testutil.SpecTestdata(t, "broken_not_yaml.yaml")); err != nil {
		t.Fatalf("could not write: %v", err)
	}
	cases := []struct {
		name     string
		store    types.FileStore
		options  types.SpecDiagramOptions
		wantExit int
	}{
		{"missing variant", storage.NewMemoryFileStore(), types.SpecDiagramOptions{Variant: "b", VariantGiven: true}, sharederrors.ExitCodeNotFound},
		{"no forge folder", storage.NewMemoryFileStore(), types.SpecDiagramOptions{}, sharederrors.ExitCodeNotFound},
		{"malformed spec", malformedStore, types.SpecDiagramOptions{}, sharederrors.ExitCodeInvalidInput},
		{"unreadable spec", testutil.UnreadableSpecFileStore{FileStore: storage.NewMemoryFileStore()}, types.SpecDiagramOptions{}, sharederrors.ExitCodeInternalError},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			recordingStore := &specDiagramRecordingStore{FileStore: testCase.store}
			fixture := newSpecDiagramFixtureOnStore(recordingStore, nil)
			_, wantError := newTestSpecService(testCase.store).GetSpec(specDiagramSpecPathFor(testCase.options))

			_, err := fixture.service.RenderDiagram(testCase.options)

			if err == nil || wantError == nil || err.Error() != wantError.Error() {
				t.Fatalf("error = %v, want the spec service error %v unchanged", err, wantError)
			}
			if sharederrors.ExitCodeFor(err) != testCase.wantExit {
				t.Errorf("exit = %d, want %d", sharederrors.ExitCodeFor(err), testCase.wantExit)
			}
		})
	}
}

// specDiagramSpecPathFor returns the path RenderDiagram must read for the options.
func specDiagramSpecPathFor(options types.SpecDiagramOptions) string {
	if !options.VariantGiven {
		return ""
	}
	return "variants/" + options.Variant + "/spec.yaml"
}

// T19 (R14): a hash failure is returned unchanged with exit 2.
func TestRenderDiagramReturnsHashErrors(t *testing.T) {
	forgeStore := &specDiagramRecordingStore{FileStore: storage.NewMemoryFileStore()}
	if err := forgeStore.WriteFile(designmodels.DefaultSpecPath, testutil.SpecTestdata(t, "x_posting_valid.yaml")); err != nil {
		t.Fatalf("could not write: %v", err)
	}
	hashError := designerrors.NewErrSpecUnhashable(errors.New("cannot hash"))
	fakeSpecService := &specDiagramFakeSpecService{SpecService: newTestSpecService(forgeStore), hashError: hashError}
	fixture := newSpecDiagramFixtureOnStore(forgeStore, fakeSpecService)

	_, err := fixture.service.RenderDiagram(types.SpecDiagramOptions{})

	if !errors.Is(err, hashError) {
		t.Fatalf("want the hash error unchanged, got %v", err)
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput {
		t.Errorf("exit = %d, want 2", sharederrors.ExitCodeFor(err))
	}
}

// T20 (R16, E22, E33, E34): the file is written to the project store; running twice gives the same bytes.
func TestRenderDiagramWritesTheOutputFileAtomically(t *testing.T) {
	fixture := newSpecDiagramFixture(t, specDiagramPickedSpecFiles())
	options := types.SpecDiagramOptions{OutputFile: "out/my dir/a b.mmd", OutputFileGiven: true}

	first, err := fixture.service.RenderDiagram(options)
	if err != nil {
		t.Fatalf("first RenderDiagram returned an error: %v", err)
	}
	firstBytes, readError := fixture.projectStore.ReadFile(options.OutputFile)
	second, err := fixture.service.RenderDiagram(options)
	if err != nil {
		t.Fatalf("second RenderDiagram returned an error: %v", err)
	}
	secondBytes, _ := fixture.projectStore.ReadFile(options.OutputFile)

	if readError != nil || string(firstBytes) != specDiagramGoldenText || !bytes.Equal(firstBytes, secondBytes) {
		t.Fatalf("the file is missing, wrong, or changed on the second run (read error %v)", readError)
	}
	wantDisplayPath := filepath.Join(fixture.projectStore.RootDirectory(), options.OutputFile)
	if first.OutputPath != options.OutputFile || first.DisplayPath != wantDisplayPath || second.DisplayPath != wantDisplayPath {
		t.Errorf("output path = %q, display path = %q, want %q", first.OutputPath, first.DisplayPath, wantDisplayPath)
	}
	for _, want := range []string{"level=INFO", "spec_path=spec.yaml", "spec_hash=" + first.SpecHash, "output="} {
		if !strings.Contains(fixture.logOutput.String(), want) {
			t.Errorf("the log lacks %q: %s", want, fixture.logOutput.String())
		}
	}
}

// T21 (R16, E21): a failing write is ErrSavingDiagram (exit 1) with the cause kept, and it is logged.
func TestRenderDiagramReturnsSavingErrorWhenWriteFails(t *testing.T) {
	fixture := newSpecDiagramFixture(t, specDiagramPickedSpecFiles())
	logger := slog.New(slog.NewTextHandler(fixture.logOutput, nil))
	service := design.NewSpecDiagramService(newTestSpecService(fixture.forgeStore), designrepositories.NewVariantRepository(fixture.forgeStore), testutil.FailingFileStore{}, nil, logger)

	_, err := service.RenderDiagram(types.SpecDiagramOptions{OutputFile: "d.mmd", OutputFileGiven: true})

	var savingError *designerrors.ErrSavingDiagram
	if !errors.As(err, &savingError) {
		t.Fatalf("want ErrSavingDiagram, got %v", err)
	}
	if !errors.Is(err, testutil.ErrDiskFull) || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
		t.Errorf("cause kept = %v, exit = %d", errors.Is(err, testutil.ErrDiskFull), sharederrors.ExitCodeFor(err))
	}
	if !strings.Contains(fixture.logOutput.String(), "level=ERROR") {
		t.Errorf("the failure was not logged: %s", fixture.logOutput.String())
	}
}

// T22 (R18): nothing but the --out file is ever written.
func TestRenderDiagramWritesNothingElse(t *testing.T) {
	variantPath := "variants/b/spec.yaml"
	fixture := newSpecDiagramFixture(t, map[string]string{designmodels.DefaultSpecPath: "x_posting_valid.yaml", variantPath: "x_posting_valid.yaml"})
	beforeRoot, _ := fixture.forgeStore.ListFiles("")
	beforeVariants, _ := fixture.forgeStore.ListFiles("variants/b")

	if _, err := fixture.service.RenderDiagram(types.SpecDiagramOptions{}); err != nil {
		t.Fatalf("RenderDiagram without --out failed: %v", err)
	}
	projectAfterPrint, _ := fixture.projectStore.ListFiles("")
	if _, err := fixture.service.RenderDiagram(types.SpecDiagramOptions{Variant: "b", VariantGiven: true, OutputFile: "d.mmd", OutputFileGiven: true}); err != nil {
		t.Fatalf("RenderDiagram with --out failed: %v", err)
	}

	afterRoot, _ := fixture.forgeStore.ListFiles("")
	afterVariants, _ := fixture.forgeStore.ListFiles("variants/b")
	projectAfterWrite, _ := fixture.projectStore.ListFiles("")
	if !reflect.DeepEqual(beforeRoot, afterRoot) || !reflect.DeepEqual(beforeVariants, afterVariants) {
		t.Errorf("the Forge store changed: %v -> %v, %v -> %v", beforeRoot, afterRoot, beforeVariants, afterVariants)
	}
	if len(projectAfterPrint) != 0 || !reflect.DeepEqual(projectAfterWrite, []string{"d.mmd"}) {
		t.Errorf("project store files: %v then %v", projectAfterPrint, projectAfterWrite)
	}
}

// T23 (R09): a loaded spec with an edge to ghost is exit 2 ErrDiagramSpecInvalid.
func TestRenderDiagramReturnsInvalidSpecError(t *testing.T) {
	fixture := newSpecDiagramFixture(t, map[string]string{designmodels.DefaultSpecPath: "broken_edge_unknown_node.yaml"})

	_, err := fixture.service.RenderDiagram(types.SpecDiagramOptions{})

	var invalidSpec *designerrors.ErrDiagramSpecInvalid
	if !errors.As(err, &invalidSpec) || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput {
		t.Fatalf("want ErrDiagramSpecInvalid with exit 2, got %v", err)
	}
}

// T39 (R15, E32): a path with spaces in a nested folder is allowed, and the bare .mmd name is not.
func TestRenderDiagramAcceptsNestedOutputPathsWithSpaces(t *testing.T) {
	fixture := newSpecDiagramFixture(t, specDiagramPickedSpecFiles())

	result, err := fixture.service.RenderDiagram(types.SpecDiagramOptions{OutputFile: "my dir/deep/a b.mmd", OutputFileGiven: true})

	if err != nil {
		t.Fatalf("a valid nested path was refused: %v", err)
	}
	exists, _ := fixture.projectStore.FileExists("my dir/deep/a b.mmd")
	if !exists || result.OutputPath != "my dir/deep/a b.mmd" {
		t.Errorf("the nested file was not written: %+v", result)
	}
}

// T40 (R12, R15, E35): both flags are checked before any read; the variant is checked first.
func TestRenderDiagramChecksVariantThenOutputBeforeReading(t *testing.T) {
	cases := []struct {
		name      string
		options   types.SpecDiagramOptions
		wantField string
	}{
		{"good variant, bad out", types.SpecDiagramOptions{Variant: "a", VariantGiven: true, OutputFile: "x.txt", OutputFileGiven: true}, "out"},
		{"bad variant, bad out", types.SpecDiagramOptions{Variant: "z", VariantGiven: true, OutputFile: "x.txt", OutputFileGiven: true}, "variant"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newSpecDiagramFixture(t, specDiagramPickedSpecFiles())

			_, err := fixture.service.RenderDiagram(testCase.options)

			var invalidInput *sharederrors.ErrInvalidInput
			if !errors.As(err, &invalidInput) || invalidInput.Field != testCase.wantField {
				t.Fatalf("want ErrInvalidInput on %s, got %v", testCase.wantField, err)
			}
			if fixture.forgeStore.readCount != 0 {
				t.Errorf("reads = %d, want 0", fixture.forgeStore.readCount)
			}
		})
	}
}
