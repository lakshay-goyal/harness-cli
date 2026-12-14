package intake_test

import (
	"errors"
	"math"
	"regexp"
	"strings"
	"testing"
	"time"

	intake "harness_cli/internal/services/intake"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/intakeerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// testContentHashPattern is the shape of every content hash: 64 lowercase hex characters, no prefix.
var testContentHashPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

// reorderedJobSearchIntentYAML is the fixture contract written another way: keys reordered, comments added,
// block instead of flow style, long-form judge check and 15.0 instead of 15.
const reorderedJobSearchIntentYAML = `# The same contract, written another way.
failure_policy:
  on:
    - auth_error
    - 3_consecutive_failures
  notify: email
budget:
  llm_usd_per_month: 15.0
success_criteria:
  - id: SC1
    text: "≥80% of surfaced jobs match all hard preferences"
    check: deterministic
  - check: deterministic
    id: SC2
    text: no job is surfaced twice
  - id: SC3
    text: cover letters cite 2+ specifics from the posting
    check: judge
    rubric: rubric/cover-letter.md
  - id: SC4
    text: daily digest arrives by 08:30 local
    check: simulated-clock
constraints:
  - never submit an application without my approval
  - max 10 new matches per day
  - only use sources whose terms allow automated access
autonomy: L1
outputs:
  - tracker: google_sheets://Job Search/Applications
  - drafts: per-job tailored resume + cover letter (markdown)
inputs:
  - resume: file://resume.pdf
  - preferences:
      min_salary: ask
      remote: required
      seniority: senior
      roles:
        - backend
        - platform
trigger:
  every: weekday 08:00
  type: schedule
owner_timezone: Europe/Berlin # the owner's zone
goal: Apply to remote senior backend roles that fit me, with tailored materials
schema_version: 1
`

// loadIntentFromYAMLForTest decodes intent.yaml text through the real repository.
func loadIntentFromYAMLForTest(t *testing.T, content string) *intakemodels.IntentContract {
	t.Helper()

	fileStore := storage.NewMemoryFileStore()
	writeIntentFileForServiceTest(t, fileStore, content)
	intent, err := intakerepositories.NewIntentRepository(fileStore).FindIntent()
	if err != nil {
		t.Fatalf("could not load the intent for the test: %v", err)
	}
	return intent
}

// hashIntentForTest hashes a contract and fails the test on an error.
func hashIntentForTest(t *testing.T, intentService types.IntentService, intent *intakemodels.IntentContract) string {
	t.Helper()

	contentHash, err := intentService.IntentHash(intent)
	if err != nil {
		t.Fatalf("expected no hash error, got %v", err)
	}
	return contentHash
}

// T05 (R19, E24, E25, finder E32, E33): equivalent contracts give one hash, 64 lowercase hex,
// and the signature is not part of it.
func TestIntentHashIsTheSameForEquivalentFiles(t *testing.T) {
	intentService := newTestIntentService(storage.NewMemoryFileStore())
	fixtureHash := hashIntentForTest(t, intentService, loadIntentFromYAMLForTest(t, testutil.JobSearchIntentYAML))

	t.Run("hash shape", func(t *testing.T) {
		if !testContentHashPattern.MatchString(fixtureHash) {
			t.Errorf("expected 64 lowercase hex characters, got %q", fixtureHash)
		}
	})

	t.Run("keys reordered, comments, block style, long-form check", func(t *testing.T) {
		reorderedHash := hashIntentForTest(t, intentService, loadIntentFromYAMLForTest(t, reorderedJobSearchIntentYAML))

		if reorderedHash != fixtureHash {
			t.Errorf("expected the same hash %q, got %q", fixtureHash, reorderedHash)
		}
	})

	t.Run("a signature does not change the hash and is not removed", func(t *testing.T) {
		intent := testutil.NewJobSearchIntent()
		intent.Signature = &intakemodels.IntentSignature{SignedBy: "user", SignedAt: testutil.FixedTime, ContentHash: fixtureHash}

		signedHash := hashIntentForTest(t, intentService, intent)

		if signedHash != fixtureHash {
			t.Errorf("expected the same hash %q, got %q", fixtureHash, signedHash)
		}
		if intent.Signature == nil {
			t.Error("expected IntentHash to leave the caller's signature in place")
		}
	})

	t.Run("unicode goal is stable across save and load", func(t *testing.T) {
		fileStore := storage.NewMemoryFileStore()
		intent := testutil.NewJobSearchIntent()
		intent.Goal = "Bewerbungen für Köln ✓"
		hashBeforeSave := hashIntentForTest(t, intentService, intent)
		saveIntentForServiceTest(t, fileStore, intent)

		loadedIntent, err := intakerepositories.NewIntentRepository(fileStore).FindIntent()

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if hashIntentForTest(t, intentService, loadedIntent) != hashBeforeSave {
			t.Error("expected the hash to survive a save and load")
		}
	})

	t.Run("a missing list and an empty list", func(t *testing.T) {
		withoutConstraints := testutil.NewJobSearchIntent()
		withoutConstraints.Constraints = nil
		withEmptyConstraints := testutil.NewJobSearchIntent()
		withEmptyConstraints.Constraints = []string{}

		if hashIntentForTest(t, intentService, withoutConstraints) != hashIntentForTest(t, intentService, withEmptyConstraints) {
			t.Error("expected a nil list and an empty list to hash the same")
		}
	})

	t.Run("5 and 5.0 in settings", func(t *testing.T) {
		withInteger := testutil.NewJobSearchIntent()
		withInteger.Inputs[1].Settings["min_salary"] = 5
		withFloat := testutil.NewJobSearchIntent()
		withFloat.Inputs[1].Settings["min_salary"] = 5.0

		if hashIntentForTest(t, intentService, withInteger) != hashIntentForTest(t, intentService, withFloat) {
			t.Error("expected 5 and 5.0 to hash the same")
		}
	})
}

// T06 (R19): changing any field outside the signature changes the hash.
func TestIntentHashChangesWhenAnyFieldChanges(t *testing.T) {
	testCases := []struct {
		name         string
		changeIntent func(intent *intakemodels.IntentContract)
	}{
		{name: "goal", changeIntent: func(intent *intakemodels.IntentContract) { intent.Goal = "another goal" }},
		{name: "autonomy", changeIntent: func(intent *intakemodels.IntentContract) { intent.Autonomy = intakemodels.AutonomyDraftOnly }},
		{name: "criterion text", changeIntent: func(intent *intakemodels.IntentContract) { intent.SuccessCriteria[1].Text = "no job twice" }},
		{name: "settings value", changeIntent: func(intent *intakemodels.IntentContract) { intent.Inputs[1].Settings["seniority"] = "staff" }},
		{name: "assumption added", changeIntent: func(intent *intakemodels.IntentContract) {
			intent.Assumptions = []intakemodels.Assumption{{Slot: "timezone", Value: "Europe/Berlin", Assumed: true}}
		}},
		{name: "trigger every", changeIntent: func(intent *intakemodels.IntentContract) { intent.Trigger.Every = "weekday 09:00" }},
		{name: "budget", changeIntent: func(intent *intakemodels.IntentContract) { intent.Budget.LLMUSDPerMonth = 16 }},
		{name: "owner time zone", changeIntent: func(intent *intakemodels.IntentContract) { intent.OwnerTimezone = "UTC" }},
	}
	intentService := newTestIntentService(storage.NewMemoryFileStore())
	fixtureHash := hashIntentForTest(t, intentService, testutil.NewJobSearchIntent())

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			intent := testutil.NewJobSearchIntent()
			testCase.changeIntent(intent)

			changedHash := hashIntentForTest(t, intentService, intent)

			if changedHash == fixtureHash {
				t.Errorf("expected the hash to change, it stayed %q", fixtureHash)
			}
		})
	}
}

// T07 (R20, finder E10): settings that canonical JSON cannot encode give ErrIntentUnhashable (exit 2).
func TestIntentHashReturnsUnhashableForNaNSettings(t *testing.T) {
	testCases := []struct {
		name          string
		settingsValue any
	}{
		{name: "NaN", settingsValue: math.NaN()},
		{name: "mapping with a non-text key", settingsValue: map[any]any{1: "a"}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			intent := testutil.NewJobSearchIntent()
			intent.Inputs[1].Settings["limit"] = testCase.settingsValue
			intentService := newTestIntentService(storage.NewMemoryFileStore())

			contentHash, err := intentService.IntentHash(intent)

			var unhashableError *intakeerrors.ErrIntentUnhashable
			if !errors.As(err, &unhashableError) {
				t.Fatalf("expected ErrIntentUnhashable, got %v (hash %q)", err, contentHash)
			}
			if contentHash != "" {
				t.Errorf("expected no hash, got %q", contentHash)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput {
				t.Errorf("expected exit code %d, got %d", sharederrors.ExitCodeInvalidInput, sharederrors.ExitCodeFor(err))
			}
		})
	}
}

// goldenIntentContentHash is the §4.3 hash of the fixture with goal `R&D <x>` and a settings integer above 2^53.
// It was computed once and cross-checked against an independent canonical JSON encoder (sorted keys,
// no HTML escaping, numbers kept exactly). A change here means every intent S29 already signed breaks.
const goldenIntentContentHash = "c64dd42a1a30954b9da31c8320445f766ac34437b4cbd616c00de43e04d37115"

// goldenBigInteger is 2^53 + 1: a float64 cannot hold it, so it survives only when numbers are kept as text.
const goldenBigInteger int64 = 9007199254740993

// Review F02 (R19, D07): the hash recipe is pinned to a known value, so dropping SetEscapeHTML(false)
// or UseNumber changes the hash and fails this test.
func TestIntentHashMatchesThePinnedRecipeValue(t *testing.T) {
	intentService := newTestIntentService(storage.NewMemoryFileStore())
	intent := testutil.NewJobSearchIntent()
	intent.Goal = "R&D <x>"
	intent.Inputs[1].Settings["max_records"] = goldenBigInteger

	contentHash := hashIntentForTest(t, intentService, intent)
	canonicalJSON, err := intake.CanonicalIntentJSON(intent)

	if err != nil {
		t.Fatalf("expected canonical JSON, got %v", err)
	}
	if contentHash != goldenIntentContentHash {
		t.Errorf("expected the pinned hash %q, got %q", goldenIntentContentHash, contentHash)
	}
	for _, expectedPart := range []string{`"goal":"R&D <x>"`, `"max_records":9007199254740993`} {
		if !strings.Contains(string(canonicalJSON), expectedPart) {
			t.Errorf("expected %s in the canonical JSON, got %s", expectedPart, canonicalJSON)
		}
	}
}

// T34 (R02, R19, finder E10, E32): a float, a timestamp, a huge number and nested settings keep
// the same content hash after a save and load, so a signature stays valid.
func TestIntentHashSurvivesSaveAndLoadOfUnusualSettings(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	intentService := newTestIntentService(fileStore)
	intent := testutil.NewJobSearchIntent()
	intent.Inputs[1].Settings["ratio"] = 5.0
	intent.Inputs[1].Settings["since"] = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	intent.Inputs[1].Settings["huge"] = 1.2345678901234568e+29
	intent.Inputs[1].Settings["nested"] = map[string]any{"zeta": 1, "alpha": []any{"x", "y"}}
	hashBeforeSave := hashIntentForTest(t, intentService, intent)
	saveIntentForServiceTest(t, fileStore, intent)

	loadedIntent, err := intakerepositories.NewIntentRepository(fileStore).FindIntent()

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if hashAfterLoad := hashIntentForTest(t, intentService, loadedIntent); hashAfterLoad != hashBeforeSave {
		t.Errorf("expected hash %q after the round trip, got %q", hashBeforeSave, hashAfterLoad)
	}
}
