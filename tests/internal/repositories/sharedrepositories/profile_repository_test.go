package sharedrepositories_test

import (
	"errors"
	"io/fs"
	"reflect"
	"testing"

	sharedrepositories "harness_cli/internal/repositories/sharedrepositories"

	"harness_cli/internal/assets"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// validBuilderOverrideYAML is a full builder profile as a project would put it in .forge/profiles/builder.yaml.
const validBuilderOverrideYAML = `schema_version: 1
name: builder
model: claude-test-model
system_prompt_file: builder.md
mode: build
allowed_tools: [Read, Glob, Grep, Write, Edit]
write_allowlist:
  - src/nodes/*/body.ts
read_denylist:
  - .forge/judge/**
max_turns: 5
token_budget: 5000
external_writes: capture
`

// T01 (R09): the embedded catalog holds the eight SDK tools of spec §4.5, with their effects and path fields.
func TestFindToolCatalogReturnsTheEmbeddedSDKTools(t *testing.T) {
	repository := sharedrepositories.NewProfileRepository(storage.NewMemoryFileStore(), assets.ProfileFiles)

	catalog, err := repository.FindToolCatalog()

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if catalog.SchemaVersion != sharedmodels.CurrentToolCatalogSchemaVersion {
		t.Errorf("expected schema_version %d, got %d", sharedmodels.CurrentToolCatalogSchemaVersion, catalog.SchemaVersion)
	}
	expectedCatalog := testutil.TestToolCatalog()
	if len(catalog.Tools) != len(expectedCatalog.Tools) {
		t.Fatalf("expected %d tools, got %d: %+v", len(expectedCatalog.Tools), len(catalog.Tools), catalog.Tools)
	}
	for toolIndex, expectedTool := range expectedCatalog.Tools {
		foundTool := catalog.Tools[toolIndex]
		if foundTool.Name != expectedTool.Name || foundTool.Effect != expectedTool.Effect {
			t.Errorf("tool %d: expected %s/%s, got %s/%s", toolIndex, expectedTool.Name, expectedTool.Effect, foundTool.Name, foundTool.Effect)
		}
		if foundTool.PathField != expectedTool.PathField || foundTool.PathOptional != expectedTool.PathOptional {
			t.Errorf("tool %s: expected path field %q optional %v, got %q optional %v",
				expectedTool.Name, expectedTool.PathField, expectedTool.PathOptional, foundTool.PathField, foundTool.PathOptional)
		}
		if len(foundTool.PatternFields) != len(expectedTool.PatternFields) {
			t.Errorf("tool %s: expected pattern fields %v, got %v", expectedTool.Name, expectedTool.PatternFields, foundTool.PatternFields)
		}
		if len(expectedTool.PatternFields) > 0 && !reflect.DeepEqual(foundTool.PatternFields, expectedTool.PatternFields) {
			t.Errorf("tool %s: expected pattern fields %v, got %v", expectedTool.Name, expectedTool.PatternFields, foundTool.PatternFields)
		}
	}
}

// T02 (R01): without an override, FindProfile returns the embedded profile, marked embedded.
func TestFindProfileReturnsEmbeddedProfileWhenNoOverride(t *testing.T) {
	repository := sharedrepositories.NewProfileRepository(storage.NewMemoryFileStore(), assets.ProfileFiles)

	profile, err := repository.FindProfile(sharedmodels.ProfileBuilder)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if profile.Name != sharedmodels.ProfileBuilder {
		t.Errorf("expected name builder, got %q", profile.Name)
	}
	if profile.Source != sharedmodels.ProfileSourceEmbedded {
		t.Errorf("expected source %q, got %q", sharedmodels.ProfileSourceEmbedded, profile.Source)
	}
}

// T03 (R03): an override file in .forge/profiles/ replaces the embedded profile, marked override.
func TestFindProfileReturnsOverrideWhenFileExists(t *testing.T) {
	forgeFileStore := storage.NewMemoryFileStore()
	if err := forgeFileStore.WriteFile("profiles/builder.yaml", []byte(validBuilderOverrideYAML)); err != nil {
		t.Fatalf("arrange: %v", err)
	}
	repository := sharedrepositories.NewProfileRepository(forgeFileStore, assets.ProfileFiles)

	profile, err := repository.FindProfile(sharedmodels.ProfileBuilder)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if profile.Source != sharedmodels.ProfileSourceOverride {
		t.Errorf("expected source %q, got %q", sharedmodels.ProfileSourceOverride, profile.Source)
	}
	if profile.Model != "claude-test-model" || profile.MaxTurns != 5 {
		t.Errorf("expected the override values, got %+v", profile)
	}
	if len(profile.ReadDenylist) != 1 {
		t.Errorf("expected the whole profile replaced (one deny pattern), got %v", profile.ReadDenylist)
	}
}

// T04 (R04): an override with an unknown key is a ProfileDecodeError that names the override file.
func TestFindProfileWithUnknownKeyReturnsDecodeError(t *testing.T) {
	forgeFileStore := storage.NewMemoryFileStore()
	typoYAML := "schema_version: 1\nname: builder\nallowed_tool: [Read]\n"
	if err := forgeFileStore.WriteFile("profiles/builder.yaml", []byte(typoYAML)); err != nil {
		t.Fatalf("arrange: %v", err)
	}
	repository := sharedrepositories.NewProfileRepository(forgeFileStore, assets.ProfileFiles)

	_, err := repository.FindProfile(sharedmodels.ProfileBuilder)

	var decodeError *sharedrepositories.ProfileDecodeError
	if !errors.As(err, &decodeError) {
		t.Fatalf("expected *ProfileDecodeError, got %v", err)
	}
	if decodeError.Source != ".forge/profiles/builder.yaml" {
		t.Errorf("expected source .forge/profiles/builder.yaml, got %q", decodeError.Source)
	}
	if decodeError.Cause == nil || !errors.Is(errors.Unwrap(decodeError), decodeError.Cause) {
		t.Errorf("expected Unwrap to return the cause, got %v", errors.Unwrap(decodeError))
	}
}

// T05 (R05): a name with neither an override nor an embedded file is fs.ErrNotExist.
func TestFindProfileWithUnknownNameReturnsNotExist(t *testing.T) {
	repository := sharedrepositories.NewProfileRepository(storage.NewMemoryFileStore(), assets.ProfileFiles)

	_, err := repository.FindProfile("hacker")

	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("expected fs.ErrNotExist, got %v", err)
	}
}

// T06 (R07, E06): an override profile's prompt is read from .forge/profiles/ first, then from the embedded files;
// an embedded profile's prompt only from the embedded files.
func TestFindSystemPromptPrefersOverrideFolderThenEmbedded(t *testing.T) {
	embeddedFiles := testutil.TestProfileFiles(map[string]string{
		"my.md":      "embedded my prompt",
		"builder.md": "embedded builder prompt",
	})
	overrideProfile := testutil.TestAgentProfile(sharedmodels.ProfileBuilder, sharedmodels.ProfileModeBuild, nil, nil, nil)
	overrideProfile.Source = sharedmodels.ProfileSourceOverride
	overrideProfile.SystemPromptFile = "my.md"
	embeddedProfile := testutil.TestAgentProfile(sharedmodels.ProfileBuilder, sharedmodels.ProfileModeBuild, nil, nil, nil)
	missingPromptProfile := overrideProfile
	missingPromptProfile.SystemPromptFile = "missing.md"

	testCases := []struct {
		name           string
		overrideFiles  map[string]string
		profile        sharedmodels.AgentProfile
		expectedPrompt string
		expectNotExist bool
	}{
		{name: "override profile, prompt in override folder", overrideFiles: map[string]string{"profiles/my.md": "override my prompt"}, profile: overrideProfile, expectedPrompt: "override my prompt"},
		{name: "override profile, prompt only embedded", overrideFiles: map[string]string{}, profile: overrideProfile, expectedPrompt: "embedded my prompt"},
		{name: "embedded profile ignores the override folder", overrideFiles: map[string]string{"profiles/builder.md": "override builder prompt"}, profile: embeddedProfile, expectedPrompt: "embedded builder prompt"},
		{name: "prompt nowhere", overrideFiles: map[string]string{}, profile: missingPromptProfile, expectNotExist: true},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			forgeFileStore := storage.NewMemoryFileStore()
			for filePath, text := range testCase.overrideFiles {
				if err := forgeFileStore.WriteFile(filePath, []byte(text)); err != nil {
					t.Fatalf("arrange: %v", err)
				}
			}
			repository := sharedrepositories.NewProfileRepository(forgeFileStore, embeddedFiles)

			prompt, err := repository.FindSystemPrompt(testCase.profile)

			if testCase.expectNotExist {
				if !errors.Is(err, fs.ErrNotExist) {
					t.Fatalf("expected fs.ErrNotExist, got prompt %q err %v", prompt, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if prompt != testCase.expectedPrompt {
				t.Errorf("expected %q, got %q", testCase.expectedPrompt, prompt)
			}
		})
	}
}

// T26 (R03; finder E02, E03, E05): override names are bare *.yaml file names, sorted; other files,
// sub-folders and a missing folder give nothing.
func TestListOverrideFileNamesReturnsBareYAMLNamesOnly(t *testing.T) {
	testCases := []struct {
		name          string
		overrideFiles []string
		expectedNames []string
	}{
		{name: "missing folder", overrideFiles: nil, expectedNames: []string{}},
		{
			name: "mixed folder",
			overrideFiles: []string{
				"profiles/judge.yaml", "profiles/builder.yaml", "profiles/notes.txt", "profiles/builder.yml",
				"profiles/builder.yaml.bak", "profiles/readme.md", "profiles/sub/verifier.yaml", "state.json",
			},
			expectedNames: []string{"builder.yaml", "judge.yaml"},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			forgeFileStore := storage.NewMemoryFileStore()
			for _, filePath := range testCase.overrideFiles {
				if err := forgeFileStore.WriteFile(filePath, []byte("x")); err != nil {
					t.Fatalf("arrange: %v", err)
				}
			}
			repository := sharedrepositories.NewProfileRepository(forgeFileStore, assets.ProfileFiles)

			names, err := repository.ListOverrideFileNames()

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if len(names) != len(testCase.expectedNames) {
				t.Fatalf("expected %v, got %v", testCase.expectedNames, names)
			}
			for nameIndex := range names {
				if names[nameIndex] != testCase.expectedNames[nameIndex] {
					t.Errorf("expected %v, got %v", testCase.expectedNames, names)
				}
			}
		})
	}
}

// unreadableProfileFileStore says every override file exists, then fails to read it, like a broken disk.
type unreadableProfileFileStore struct {
	testutil.FailingFileStore
}

func (unreadableProfileFileStore) FileExists(string) (bool, error) { return true, nil }

// R01, R03, R06: ListProfiles gives the seven profiles in name order, an override marked as one,
// and a storage failure unchanged.
func TestListProfilesReturnsTheSevenProfilesInNameOrder(t *testing.T) {
	t.Run("embedded profiles and one override", func(t *testing.T) {
		forgeFileStore := storage.NewMemoryFileStore()
		if err := forgeFileStore.WriteFile("profiles/builder.yaml", []byte(validBuilderOverrideYAML)); err != nil {
			t.Fatalf("arrange: %v", err)
		}
		repository := sharedrepositories.NewProfileRepository(forgeFileStore, assets.ProfileFiles)

		profiles, err := repository.ListProfiles()

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		expectedNames := []string{"architect", "builder", "interviewer", "judge", "researcher", "spec_reviewer", "verifier"}
		if len(profiles) != len(expectedNames) {
			t.Fatalf("expected %d profiles, got %d", len(expectedNames), len(profiles))
		}
		for profileIndex, profile := range profiles {
			expectedSource := sharedmodels.ProfileSourceEmbedded
			if profile.Name == sharedmodels.ProfileBuilder {
				expectedSource = sharedmodels.ProfileSourceOverride
			}
			if profile.Name != expectedNames[profileIndex] || profile.Source != expectedSource {
				t.Errorf("profile %d: expected %s from %s, got %s from %s",
					profileIndex, expectedNames[profileIndex], expectedSource, profile.Name, profile.Source)
			}
		}
	})

	t.Run("storage failure", func(t *testing.T) {
		repository := sharedrepositories.NewProfileRepository(unreadableProfileFileStore{}, assets.ProfileFiles)

		profiles, err := repository.ListProfiles()

		if !errors.Is(err, testutil.ErrDiskFull) {
			t.Errorf("expected the storage error, got %v", err)
		}
		if profiles != nil {
			t.Errorf("expected no profiles, got %v", profiles)
		}
	})
}
