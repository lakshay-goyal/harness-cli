package benchrepositories_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	benchrepositories "harness_cli/internal/repositories/benchrepositories"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/researcherrors"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/repositories/researchrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// proposalEvidenceStores hands out one memory store per folder, like OpenLocalFileStore does for real folders.
type proposalEvidenceStores struct {
	stores map[string]*storage.MemoryFileStore
}

// open returns the store of a folder, creating an empty one the first time.
func (holder *proposalEvidenceStores) open(rootDirectory string) types.FileStore {
	if holder.stores[rootDirectory] == nil {
		holder.stores[rootDirectory] = storage.NewMemoryFileStore()
	}
	return holder.stores[rootDirectory]
}

// proposalEvidenceNewStores returns an empty holder.
func proposalEvidenceNewStores() *proposalEvidenceStores {
	return &proposalEvidenceStores{stores: map[string]*storage.MemoryFileStore{}}
}

// T11 (R02, R04, E04, E05, E13): state.json missing gives nil, nil; a missing lock is flagged; lock and claims are read;
// a missing or empty claims file means no claims; the state.json content is not read.
func TestFindProjectEvidenceReadsClaimsAndPins(t *testing.T) {
	claim := testutil.NewTestClaim("C1", "platform", "must")
	lockLine := "schema_version: 1\nrecipes:\n  - id: social/x-posting\n    version: v1.0.0\n    hash: " + strings.Repeat("a", 64) + "\nconnectors: []\nprompts: []\n"
	testCases := []struct {
		name            string
		stateJSON       string
		lockText        string
		appendClaim     bool
		claimsFileEmpty bool
		expectNil       bool
		expectLockGone  bool
		expectedPins    int
		expectedClaims  int
	}{
		{name: "no state.json", expectNil: true},
		{name: "state.json only", stateJSON: "{}", expectLockGone: true},
		{name: "corrupt state.json is accepted without being read", stateJSON: "not json at all", expectLockGone: true},
		{name: "lock without claims file", stateJSON: "{}", lockText: lockLine, expectedPins: 1},
		{name: "lock and claims", stateJSON: "{}", lockText: lockLine, appendClaim: true, expectedPins: 1, expectedClaims: 1},
		{name: "empty claims file", stateJSON: "{}", lockText: lockLine, claimsFileEmpty: true, expectedPins: 1},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			holder := proposalEvidenceNewStores()
			forgeStore := holder.open("/work/a/.forge")
			projectStore := holder.open("/work/a")
			if testCase.stateJSON != "" {
				_ = forgeStore.WriteFile("state.json", []byte(testCase.stateJSON))
			}
			if testCase.lockText != "" {
				_ = projectStore.WriteFile("forge.lock", []byte(testCase.lockText))
			}
			if testCase.appendClaim {
				if err := researchrepositories.NewResearchRepository(forgeStore).AppendClaims([]researchmodels.Claim{claim}); err != nil {
					t.Fatalf("seeding claims failed: %v", err)
				}
			}
			if testCase.claimsFileEmpty {
				_ = forgeStore.WriteFile("research/claims.jsonl", []byte{})
			}

			evidence, err := benchrepositories.NewProjectEvidenceRepository(holder.open).FindProjectEvidence("/work/a", "/work/a/.forge")

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if testCase.expectNil {
				if evidence != nil {
					t.Fatalf("expected nil evidence, got %+v", evidence)
				}
				return
			}
			if evidence == nil {
				t.Fatalf("expected evidence")
			}
			if evidence.Directory != "/work/a" || evidence.LockMissing != testCase.expectLockGone ||
				len(evidence.PinnedRecipes) != testCase.expectedPins || len(evidence.Claims) != testCase.expectedClaims {
				t.Errorf("unexpected evidence: %+v", evidence)
			}
		})
	}
}

// T12 (R03): a corrupt claims line returns the S06 corrupt-file error raw, so errors.As finds it.
func TestFindProjectEvidenceReturnsCorruptClaimsErrorRaw(t *testing.T) {
	holder := proposalEvidenceNewStores()
	_ = holder.open("/work/a/.forge").WriteFile("state.json", []byte("{}"))
	_ = holder.open("/work/a/.forge").WriteFile("research/claims.jsonl", []byte("{not json}\n"))

	_, err := benchrepositories.NewProjectEvidenceRepository(holder.open).FindProjectEvidence("/work/a", "/work/a/.forge")

	var corruptError *researcherrors.ErrResearchFileCorrupt
	if !errors.As(err, &corruptError) {
		t.Fatalf("expected ErrResearchFileCorrupt, got %v", err)
	}
}

// T45 (R03, E15): a corrupt forge.lock is an error, not a skipped project.
func TestFindProjectEvidenceReturnsAnErrorForACorruptLock(t *testing.T) {
	holder := proposalEvidenceNewStores()
	_ = holder.open("/work/a/.forge").WriteFile("state.json", []byte("{}"))
	_ = holder.open("/work/a").WriteFile("forge.lock", []byte("schema_version: [broken"))

	evidence, err := benchrepositories.NewProjectEvidenceRepository(holder.open).FindProjectEvidence("/work/a", "/work/a/.forge")

	if err == nil || evidence != nil {
		t.Errorf("expected an error and no evidence, got %+v and %v", evidence, err)
	}
}

// T11b (R02, F01): a --from path that is a plain file holds no state.json, so the answer is nil, nil (not a raw error).
func TestFindProjectEvidenceTreatsAPlainFileAsNotAProject(t *testing.T) {
	plainFile := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(plainFile, []byte("just notes"), 0o600); err != nil {
		t.Fatalf("seeding the plain file failed: %v", err)
	}

	evidence, err := benchrepositories.NewProjectEvidenceRepository(benchrepositories.OpenLocalFileStore).FindProjectEvidence(plainFile, filepath.Join(plainFile, ".forge"))

	if err != nil || evidence != nil {
		t.Errorf("expected nil, nil for a plain file, got %+v and %v", evidence, err)
	}
}
