package deploy_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	deploy "harness_cli/internal/services/deploy"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/deployerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/deployrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// deployApprovalRunA and deployApprovalRunB are the two runs of the approval fixtures.
const (
	deployApprovalRunA = "run-20261128T080000-aaaaaa"
	deployApprovalRunB = "run-20261128T070000-bbbbbb"
)

// deployApprovalTestStore is a counting memory store holding two approval files: run A waits at approve (pending,
// requested 08:00:05, not expired, payload with a secret) and has approve_li already approved; run B waits at publish
// (pending, requested 07:00, timeout exactly now) and has notify timed out.
func deployApprovalTestStore(t *testing.T) *deployCountingFileStore {
	t.Helper()

	fileStore := &deployCountingFileStore{MemoryFileStore: storage.NewMemoryFileStore()}
	repository := deployrepositories.NewApprovalRepository(fileStore)
	runA := &deploymodels.ApprovalFile{SchemaVersion: 1, RunID: deployApprovalRunA, Entries: []deploymodels.ApprovalEntry{
		{NodeID: "approve", Status: deploymodels.ApprovalStatusPending, Channel: "cli", Summary: "would post to x: hello",
			Payload: json.RawMessage(`{"text":"key ` + deployTestSecretValue + `"}`), RequestedAt: "2026-11-28T08:00:05.000Z", TimeoutAt: deployTestFutureTimeout},
		{NodeID: "approve_li", Status: deploymodels.ApprovalStatusApproved, Channel: "cli", Summary: "would post to linkedin",
			Payload: json.RawMessage(`{}`), RequestedAt: "2026-11-28T08:00:06.000Z", TimeoutAt: deployTestFutureTimeout,
			DecidedAt: "2026-11-28T08:30:00.000Z", DecidedBy: deploymodels.ApprovalDeciderCLI},
	}}
	runB := &deploymodels.ApprovalFile{SchemaVersion: 1, RunID: deployApprovalRunB, Entries: []deploymodels.ApprovalEntry{
		{NodeID: "notify", Status: deploymodels.ApprovalStatusTimedOut, Channel: "cli", Summary: "would email", Payload: json.RawMessage(`{}`),
			RequestedAt: "2026-11-27T07:00:00.000Z", TimeoutAt: "2026-11-28T07:00:00.000Z", DecidedAt: "2026-11-28T07:00:00.000Z", DecidedBy: "timeout"},
		{NodeID: "publish", Status: deploymodels.ApprovalStatusPending, Channel: "cli", Summary: "would post to x: bye",
			Payload: json.RawMessage(`{"text":"bye"}`), RequestedAt: "2026-11-28T07:00:00.000Z", TimeoutAt: deployTestNowTimeout},
	}}
	for _, approvalFile := range []*deploymodels.ApprovalFile{runA, runB} {
		if err := repository.SaveApprovalFile(approvalFile); err != nil {
			t.Fatalf("could not save the approval file: %v", err)
		}
	}
	return fileStore
}

// deployNewApprovalService builds the real approval service on the store with the fixed clock.
func deployNewApprovalService(fileStore types.FileStore) types.ApprovalService {
	return deploy.NewApprovalService(deployrepositories.NewApprovalRepository(fileStore), deployFakeSecretScanner{}, testutil.DiscardLogger(), testutil.FixedClock())
}

// T37 (R27, D14): pending entries of every file come oldest requested_at first, decided ones are hidden, expired is
// true when timeout_at is not after now, payloads are redacted; no files means an empty list.
func TestListPendingApprovalsSortsAndMarksExpired(t *testing.T) {
	approvalService := deployNewApprovalService(deployApprovalTestStore(t))
	emptyService := deployNewApprovalService(storage.NewMemoryFileStore())

	pending, err := approvalService.ListPendingApprovals()
	emptyPending, emptyError := emptyService.ListPendingApprovals()

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(pending) != 2 {
		t.Fatalf("expected two pending approvals, got %+v", pending)
	}
	if pending[0].RunID != deployApprovalRunB || pending[0].Entry.NodeID != "publish" || !pending[0].Expired {
		t.Errorf("expected run B's publish first and expired, got %+v", pending[0])
	}
	if pending[1].RunID != deployApprovalRunA || pending[1].Entry.NodeID != "approve" || pending[1].Expired {
		t.Errorf("expected run A's approve second and not expired, got %+v", pending[1])
	}
	payload := string(pending[1].Entry.Payload)
	if strings.Contains(payload, deployTestSecretValue) || !strings.Contains(payload, sharedmodels.SecretRedactionMarker) {
		t.Errorf("expected the payload redacted, got %s", payload)
	}
	if emptyError != nil || len(emptyPending) != 0 {
		t.Errorf("expected no approvals and no error, got %v (%v)", emptyPending, emptyError)
	}
}

// T38 (R28, R30, D12, D13; E30, E31, E32): only a pending entry changes, stamped with now in S27's form and the
// decider; a decided or timed-out entry is ErrApprovalAlreadyDecided (exit 4); approve at timeout_at is
// ErrApprovalExpired (exit 4) but reject is allowed; two pending without --node is field node; a missing file or node
// is ErrApprovalNotFound (exit 3). On every error the file bytes stay the same.
func TestDecideApprovalChangesOnlyPendingEntries(t *testing.T) {
	t.Run("approve", func(t *testing.T) {
		fileStore := deployApprovalTestStore(t)
		approvalService := deployNewApprovalService(fileStore)

		entry, err := approvalService.DecideApproval(deploymodels.ApprovalDecision{RunID: deployApprovalRunA, NodeID: "approve",
			Decision: deploymodels.ApprovalStatusApproved, DecidedBy: deploymodels.ApprovalDeciderCLI})

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if entry.Status != deploymodels.ApprovalStatusApproved || entry.DecidedAt != "2026-11-28T09:00:00.000Z" || entry.DecidedBy != "cli" {
			t.Errorf("expected an approval stamped now by cli, got %+v", entry)
		}
		saved, err := deployrepositories.NewApprovalRepository(fileStore).FindApprovalFile(deployApprovalRunA)
		if err != nil || saved.Entries[0].Status != deploymodels.ApprovalStatusApproved || saved.Entries[1].DecidedAt != "2026-11-28T08:30:00.000Z" {
			t.Errorf("expected only the pending entry changed in the file, got %+v (%v)", saved, err)
		}
	})

	t.Run("reject an expired entry (E31)", func(t *testing.T) {
		approvalService := deployNewApprovalService(deployApprovalTestStore(t))

		entry, err := approvalService.DecideApproval(deploymodels.ApprovalDecision{RunID: deployApprovalRunB, NodeID: "publish",
			Decision: deploymodels.ApprovalStatusRejected, DecidedBy: deploymodels.ApprovalDeciderCLI, Reason: "too late"})

		if err != nil || entry.Status != deploymodels.ApprovalStatusRejected || entry.Reason != "too late" {
			t.Errorf("expected the rejection to work, got %+v (%v)", entry, err)
		}
	})

	errorCases := []struct {
		name          string
		decision      deploymodels.ApprovalDecision
		requireResult func(t *testing.T, err error)
	}{
		{name: "timed out (E30)", decision: deploymodels.ApprovalDecision{RunID: deployApprovalRunB, NodeID: "notify", Decision: deploymodels.ApprovalStatusApproved, DecidedBy: "cli"},
			requireResult: func(t *testing.T, err error) {
				t.Helper()
				deployRequireAlreadyDecided(t, err, deploymodels.ApprovalStatusTimedOut)
			}},
		{name: "already approved", decision: deploymodels.ApprovalDecision{RunID: deployApprovalRunA, NodeID: "approve_li", Decision: deploymodels.ApprovalStatusRejected, DecidedBy: "cli", Reason: "no"},
			requireResult: func(t *testing.T, err error) {
				t.Helper()
				deployRequireAlreadyDecided(t, err, deploymodels.ApprovalStatusApproved)
			}},
		{name: "approve at timeout_at (E31)", decision: deploymodels.ApprovalDecision{RunID: deployApprovalRunB, NodeID: "publish", Decision: deploymodels.ApprovalStatusApproved, DecidedBy: "cli"},
			requireResult: deployRequireExpired},
		{name: "missing file", decision: deploymodels.ApprovalDecision{RunID: "run-20261128T060000-cccccc", NodeID: "approve", Decision: deploymodels.ApprovalStatusApproved, DecidedBy: "cli"},
			requireResult: deployRequireApprovalNotFound},
		{name: "missing node", decision: deploymodels.ApprovalDecision{RunID: deployApprovalRunA, NodeID: "nope", Decision: deploymodels.ApprovalStatusApproved, DecidedBy: "cli"},
			requireResult: deployRequireApprovalNotFound},
	}
	for _, errorCase := range errorCases {
		t.Run(errorCase.name, func(t *testing.T) {
			fileStore := deployApprovalTestStore(t)
			beforeA, _ := fileStore.MemoryFileStore.ReadFile("approvals/" + deployApprovalRunA + ".json")
			beforeB, _ := fileStore.MemoryFileStore.ReadFile("approvals/" + deployApprovalRunB + ".json")
			approvalService := deployNewApprovalService(fileStore)

			_, err := approvalService.DecideApproval(errorCase.decision)

			errorCase.requireResult(t, err)
			afterA, _ := fileStore.MemoryFileStore.ReadFile("approvals/" + deployApprovalRunA + ".json")
			afterB, _ := fileStore.MemoryFileStore.ReadFile("approvals/" + deployApprovalRunB + ".json")
			if !bytes.Equal(beforeA, afterA) || !bytes.Equal(beforeB, afterB) {
				t.Errorf("expected the approval files unchanged")
			}
		})
	}

	t.Run("two pending without a node (E32)", func(t *testing.T) {
		fileStore := &deployCountingFileStore{MemoryFileStore: storage.NewMemoryFileStore()}
		for _, nodeID := range []string{"approve", "approve_li"} {
			if err := deployAddPendingApproval(fileStore.MemoryFileStore, deployApprovalRunA, nodeID, deployTestFutureTimeout); err != nil {
				t.Fatalf("could not write the approval: %v", err)
			}
		}
		before, _ := fileStore.MemoryFileStore.ReadFile("approvals/" + deployApprovalRunA + ".json")
		approvalService := deployNewApprovalService(fileStore)

		_, err := approvalService.DecideApproval(deploymodels.ApprovalDecision{RunID: deployApprovalRunA, Decision: deploymodels.ApprovalStatusApproved, DecidedBy: "cli"})

		deployRequireInvalidField(t, err, "node")
		after, _ := fileStore.MemoryFileStore.ReadFile("approvals/" + deployApprovalRunA + ".json")
		if !bytes.Equal(before, after) {
			t.Errorf("expected the file unchanged")
		}
	})

	noNodeCases := []struct {
		name          string
		entries       []deploymodels.ApprovalEntry
		requireResult func(t *testing.T, err error)
	}{
		{name: "one timed-out entry without a node (E30, review F06)", entries: []deploymodels.ApprovalEntry{deployDecidedApprovalEntry("approve", deploymodels.ApprovalStatusTimedOut)},
			requireResult: func(t *testing.T, err error) {
				t.Helper()
				deployRequireAlreadyDecided(t, err, deploymodels.ApprovalStatusTimedOut)
			}},
		{name: "only decided entries without a node (review F06)", entries: []deploymodels.ApprovalEntry{
			deployDecidedApprovalEntry("approve", deploymodels.ApprovalStatusRejected), deployDecidedApprovalEntry("approve_li", deploymodels.ApprovalStatusApproved)},
			requireResult: func(t *testing.T, err error) {
				t.Helper()
				deployRequireAlreadyDecided(t, err, deploymodels.ApprovalStatusRejected)
			}},
		{name: "no entries without a node (review F06)", entries: []deploymodels.ApprovalEntry{}, requireResult: deployRequireApprovalNotFound},
	}
	for _, noNodeCase := range noNodeCases {
		t.Run(noNodeCase.name, func(t *testing.T) {
			fileStore := &deployCountingFileStore{MemoryFileStore: storage.NewMemoryFileStore()}
			approvalFile := &deploymodels.ApprovalFile{SchemaVersion: 1, RunID: deployApprovalRunA, Entries: noNodeCase.entries}
			if err := deployrepositories.NewApprovalRepository(fileStore).SaveApprovalFile(approvalFile); err != nil {
				t.Fatalf("could not save the approval file: %v", err)
			}
			before, _ := fileStore.MemoryFileStore.ReadFile("approvals/" + deployApprovalRunA + ".json")
			approvalService := deployNewApprovalService(fileStore)

			_, err := approvalService.DecideApproval(deploymodels.ApprovalDecision{RunID: deployApprovalRunA, Decision: deploymodels.ApprovalStatusApproved, DecidedBy: "cli"})

			noNodeCase.requireResult(t, err)
			after, _ := fileStore.MemoryFileStore.ReadFile("approvals/" + deployApprovalRunA + ".json")
			if !bytes.Equal(before, after) {
				t.Errorf("expected the file unchanged")
			}
		})
	}

	t.Run("one pending without a node", func(t *testing.T) {
		approvalService := deployNewApprovalService(deployApprovalTestStore(t))

		entry, err := approvalService.DecideApproval(deploymodels.ApprovalDecision{RunID: deployApprovalRunA, Decision: deploymodels.ApprovalStatusApproved, DecidedBy: "cli"})

		if err != nil || entry.NodeID != "approve" {
			t.Errorf("expected the only pending entry decided, got %+v (%v)", entry, err)
		}
	})
}

// deployRequireAlreadyDecided fails the test unless err is ErrApprovalAlreadyDecided naming the status (exit 4).
func deployRequireAlreadyDecided(t *testing.T, err error, status string) {
	t.Helper()

	var decidedError *deployerrors.ErrApprovalAlreadyDecided
	if !errors.As(err, &decidedError) || decidedError.Status != status {
		t.Fatalf("expected ErrApprovalAlreadyDecided (%s), got %v", status, err)
	}
	deployRequireExitCode(t, err, sharederrors.ExitCodeConflict)
}

// deployDecidedApprovalEntry is an entry of approvals/<run>.json that is no longer pending.
func deployDecidedApprovalEntry(nodeID string, status string) deploymodels.ApprovalEntry {
	return deploymodels.ApprovalEntry{NodeID: nodeID, Status: status, Channel: "cli", Summary: "would post", Payload: json.RawMessage(`{}`),
		RequestedAt: "2026-11-27T07:00:00.000Z", TimeoutAt: "2026-11-28T07:00:00.000Z", DecidedAt: "2026-11-28T07:00:00.000Z", DecidedBy: "timeout"}
}

// deployRequireExpired fails the test unless err is ErrApprovalExpired (exit 4).
func deployRequireExpired(t *testing.T, err error) {
	t.Helper()

	var expiredError *deployerrors.ErrApprovalExpired
	if !errors.As(err, &expiredError) {
		t.Fatalf("expected ErrApprovalExpired, got %v", err)
	}
	deployRequireExitCode(t, err, sharederrors.ExitCodeConflict)
}

// deployRequireApprovalNotFound fails the test unless err is ErrApprovalNotFound (exit 3).
func deployRequireApprovalNotFound(t *testing.T, err error) {
	t.Helper()

	var notFoundError *deployerrors.ErrApprovalNotFound
	if !errors.As(err, &notFoundError) {
		t.Fatalf("expected ErrApprovalNotFound, got %v", err)
	}
	deployRequireExitCode(t, err, sharederrors.ExitCodeNotFound)
}

// T39 (R29; E33, E34; finder E32, E33): a run id that does not match the pattern is field run_id before any file is
// read; a reject reason that is blank, only spaces, longer than 500 characters (counted as runes) or holds a line
// break is field reason; 500 multibyte characters are fine; an unknown decision is field decision.
func TestDecisionInputsAreValidated(t *testing.T) {
	validRunID := deployApprovalRunA
	testCases := []struct {
		name          string
		decision      deploymodels.ApprovalDecision
		expectedField string
	}{
		{name: "path traversal (E33)", decision: deploymodels.ApprovalDecision{RunID: "../../etc", NodeID: "approve", Decision: "approved", DecidedBy: "cli"}, expectedField: "run_id"},
		{name: "upper-case hex", decision: deploymodels.ApprovalDecision{RunID: "run-20261128T080000-AAAAAA", NodeID: "approve", Decision: "approved", DecidedBy: "cli"}, expectedField: "run_id"},
		{name: "trailing newline", decision: deploymodels.ApprovalDecision{RunID: validRunID + "\n", NodeID: "approve", Decision: "approved", DecidedBy: "cli"}, expectedField: "run_id"},
		{name: "empty run id", decision: deploymodels.ApprovalDecision{RunID: "", NodeID: "approve", Decision: "approved", DecidedBy: "cli"}, expectedField: "run_id"},
		{name: "unicode digits", decision: deploymodels.ApprovalDecision{RunID: "run-２０２６1128T080000-aaaaaa", NodeID: "approve", Decision: "approved", DecidedBy: "cli"}, expectedField: "run_id"},
		{name: "blank reason", decision: deploymodels.ApprovalDecision{RunID: validRunID, NodeID: "approve", Decision: "rejected", DecidedBy: "cli", Reason: ""}, expectedField: "reason"},
		{name: "spaces only", decision: deploymodels.ApprovalDecision{RunID: validRunID, NodeID: "approve", Decision: "rejected", DecidedBy: "cli", Reason: "   "}, expectedField: "reason"},
		{name: "line feed (E34)", decision: deploymodels.ApprovalDecision{RunID: validRunID, NodeID: "approve", Decision: "rejected", DecidedBy: "cli", Reason: "bad tone\nretry"}, expectedField: "reason"},
		{name: "carriage return", decision: deploymodels.ApprovalDecision{RunID: validRunID, NodeID: "approve", Decision: "rejected", DecidedBy: "cli", Reason: "bad tone\rretry"}, expectedField: "reason"},
		{name: "501 characters", decision: deploymodels.ApprovalDecision{RunID: validRunID, NodeID: "approve", Decision: "rejected", DecidedBy: "cli", Reason: strings.Repeat("é", 501)}, expectedField: "reason"},
		{name: "unknown decision", decision: deploymodels.ApprovalDecision{RunID: validRunID, NodeID: "approve", Decision: "maybe", DecidedBy: "cli"}, expectedField: "decision"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := deployApprovalTestStore(t)
			fileStore.readCalls = 0
			approvalService := deployNewApprovalService(fileStore)

			_, err := approvalService.DecideApproval(testCase.decision)

			deployRequireInvalidField(t, err, testCase.expectedField)
			if testCase.expectedField == "run_id" && fileStore.readCalls != 0 {
				t.Errorf("expected no file read for a bad run id, got %d reads", fileStore.readCalls)
			}
		})
	}

	t.Run("500 multibyte characters are fine", func(t *testing.T) {
		approvalService := deployNewApprovalService(deployApprovalTestStore(t))

		entry, err := approvalService.DecideApproval(deploymodels.ApprovalDecision{RunID: validRunID, NodeID: "approve", Decision: "rejected",
			DecidedBy: "cli", Reason: strings.Repeat("é", 500)})

		if err != nil || entry.Status != deploymodels.ApprovalStatusRejected {
			t.Errorf("expected 500 runes to be accepted, got %v", err)
		}
	})
}

// Review B23: a failed list, read or write of an approval file is logged and returned as ErrLoadingDeployment or
// ErrSavingDeployment (exit 1), never as the raw storage error.
func TestApprovalStorageFailuresReturnTypedErrors(t *testing.T) {
	approveRunA := deploymodels.ApprovalDecision{RunID: deployApprovalRunA, NodeID: "approve", Decision: deploymodels.ApprovalStatusApproved, DecidedBy: "cli"}
	testCases := []struct {
		name              string
		fileStore         func(t *testing.T) types.FileStore
		action            func(approvalService types.ApprovalService) error
		expectSavingError bool
	}{
		{name: "list fails",
			fileStore: func(t *testing.T) types.FileStore {
				t.Helper()
				return testutil.FailingFileStore{}
			},
			action: func(approvalService types.ApprovalService) error {
				_, err := approvalService.ListPendingApprovals()
				return err
			}},
		{name: "list finds a file it cannot read",
			fileStore: func(t *testing.T) types.FileStore {
				t.Helper()

				return deployUnreadableFileStore{MemoryFileStore: deployApprovalTestStore(t).MemoryFileStore}
			},
			action: func(approvalService types.ApprovalService) error {
				_, err := approvalService.ListPendingApprovals()
				return err
			}},
		{name: "decide cannot read the file",
			fileStore: func(t *testing.T) types.FileStore {
				t.Helper()

				return deployUnreadableFileStore{MemoryFileStore: deployApprovalTestStore(t).MemoryFileStore}
			},
			action: func(approvalService types.ApprovalService) error {
				_, err := approvalService.DecideApproval(approveRunA)
				return err
			}},
		{name: "decide cannot save the file",
			fileStore: func(t *testing.T) types.FileStore {
				t.Helper()

				return &deployPathFailingFileStore{MemoryFileStore: deployApprovalTestStore(t).MemoryFileStore,
					failingWritePath: "approvals/" + deployApprovalRunA + ".json"}
			},
			action: func(approvalService types.ApprovalService) error {
				_, err := approvalService.DecideApproval(approveRunA)
				return err
			},
			expectSavingError: true},
		{name: "pending node ids cannot read the file",
			fileStore: func(t *testing.T) types.FileStore {
				t.Helper()

				return deployUnreadableFileStore{MemoryFileStore: deployApprovalTestStore(t).MemoryFileStore}
			},
			action: func(approvalService types.ApprovalService) error {
				_, err := approvalService.PendingNodeIDs(deployApprovalRunA)
				return err
			}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			approvalService := deployNewApprovalService(testCase.fileStore(t))

			err := testCase.action(approvalService)

			var loadingError *deployerrors.ErrLoadingDeployment
			var savingError *deployerrors.ErrSavingDeployment
			if testCase.expectSavingError && !errors.As(err, &savingError) {
				t.Fatalf("expected ErrSavingDeployment, got %v", err)
			}
			if !testCase.expectSavingError && !errors.As(err, &loadingError) {
				t.Fatalf("expected ErrLoadingDeployment, got %v", err)
			}
			if !errors.Is(err, testutil.ErrDiskFull) {
				t.Errorf("expected the storage failure wrapped, got %v", err)
			}
			deployRequireExitCode(t, err, sharederrors.ExitCodeInternalError)
		})
	}
}

// Review B23: a file in approvals/ whose name is not a run id is skipped, not read, so one stray file does not
// break `forge approvals`.
func TestListPendingApprovalsSkipsFileNamedLikeNoRun(t *testing.T) {
	fileStore := deployApprovalTestStore(t)
	if err := fileStore.MemoryFileStore.WriteFile("approvals/bogus.json", []byte("not json")); err != nil {
		t.Fatalf("could not write the stray file: %v", err)
	}
	approvalService := deployNewApprovalService(fileStore)

	pending, err := approvalService.ListPendingApprovals()

	if err != nil {
		t.Fatalf("expected the stray file skipped, got %v", err)
	}
	if len(pending) != 2 || pending[0].RunID != deployApprovalRunB || pending[1].RunID != deployApprovalRunA {
		t.Errorf("expected only the two real runs' approvals, got %+v", pending)
	}
}
