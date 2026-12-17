import { after, test } from "node:test";
import assert from "node:assert/strict";
import { existsSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";

import { RuntimeFileError } from "./ledger.ts";
import { ApprovalError, approvalFilePath, checkApproval, decideApproval, isApproved, requestApproval } from "./approvals.ts";

const approvalRunId = "run-20261201T180000-0a1b2c";
const approvalOtherRunId = "run-20261201T190000-0a1b2d";
const approvalRequestedTime = "2026-12-01T18:00:03.000Z";
const approvalTimeoutTime = "2026-12-02T18:00:03.000Z";
const approvalOneDayMilliseconds = 24 * 60 * 60 * 1000;

const approvalTemporaryRoot = mkdtempSync(join(tmpdir(), "forge-runtime-"));
after(() => {
  rmSync(approvalTemporaryRoot, { recursive: true, force: true });
});

let approvalFolderCounter = 0;

// approvalNewFilePath returns approvals/<run-id>.json inside a fresh state folder; the approvals folder does not exist yet.
function approvalNewFilePath(): string {
  approvalFolderCounter += 1;
  const stateFolder = join(approvalTemporaryRoot, `case-${approvalFolderCounter}`);
  mkdirSync(stateFolder, { recursive: true });
  return approvalFilePath(stateFolder, approvalRunId);
}

// approvalNowAt returns a clock fixed at the given ISO time.
function approvalNowAt(isoTime: string): () => Date {
  return () => new Date(isoTime);
}

// approvalRequest is the §4.6 request for the approve node, with any fields replaced.
function approvalRequest(overrides: Record<string, unknown> = {}): any {
  return {
    run_id: approvalRunId,
    node_id: "approve",
    channel: "cli",
    summary: 'would post to x: "Shipping notes for week 49"',
    payload: { text: "Shipping notes for week 49" },
    timeoutMilliseconds: approvalOneDayMilliseconds,
    ...overrides,
  };
}

// approvalExpectedPendingEntry is the §4.6 pending entry.
function approvalExpectedPendingEntry(): any {
  return {
    node_id: "approve",
    status: "pending",
    channel: "cli",
    summary: 'would post to x: "Shipping notes for week 49"',
    payload: { text: "Shipping notes for week 49" },
    payload_sha256: "480a4233b77df1c58b49362faed9bbe462240bd4fca85cee00e97fa3743e327f",
    requested_at: approvalRequestedTime,
    timeout_at: approvalTimeoutTime,
  };
}

// approvalDecision builds an approve decision for the run, with any fields replaced.
function approvalDecision(overrides: Record<string, unknown> = {}): any {
  return { run_id: approvalRunId, decision: "approved", decided_by: "cli", reason: "looks right", ...overrides };
}

// approvalReadFile parses the approvals file, independently of the module under test.
function approvalReadFile(filePath: string): any {
  return JSON.parse(readFileSync(filePath, "utf8"));
}

// approvalIsError returns an assert matcher for an ApprovalError with the given reason.
function approvalIsError(reason: string): (error: unknown) => boolean {
  return (error: unknown) => {
    assert.ok(error instanceof ApprovalError, `expected ApprovalError, got ${String(error)}`);
    assert.equal(error.reason, reason);
    return true;
  };
}

// approvalIsRuntimeFileError returns an assert matcher for a RuntimeFileError with the given reason.
function approvalIsRuntimeFileError(reason: string): (error: unknown) => boolean {
  return (error: unknown) => {
    assert.ok(error instanceof RuntimeFileError, `expected RuntimeFileError, got ${String(error)}`);
    assert.equal(error.reason, reason);
    return true;
  };
}

// T41 · R31 · §4.6 example; timeout_at math
test("requesting approval writes one pending entry", () => {
  const filePath = approvalNewFilePath();

  const entry = requestApproval(filePath, approvalRequest(), approvalNowAt(approvalRequestedTime));

  assert.deepEqual(entry, approvalExpectedPendingEntry());
  assert.deepEqual(approvalReadFile(filePath), { schema_version: 1, run_id: approvalRunId, entries: [approvalExpectedPendingEntry()] });
  assert.deepEqual(readdirSync(dirname(filePath)).filter((name) => name.endsWith(".tmp")), []);

  requestApproval(filePath, approvalRequest({ node_id: "a_review" }), approvalNowAt(approvalRequestedTime));

  const nodeIds = approvalReadFile(filePath).entries.map((stored: { node_id: string }) => stored.node_id);
  assert.deepEqual(nodeIds, ["a_review", "approve"], "entries are sorted by node_id");
});

// T42 · R31 · E34
test("requesting approval twice keeps the first entry", () => {
  const filePath = approvalNewFilePath();
  requestApproval(filePath, approvalRequest(), approvalNowAt(approvalRequestedTime));

  const second = requestApproval(filePath, approvalRequest({ summary: "a different summary" }), approvalNowAt("2026-12-01T18:30:00.000Z"));

  assert.deepEqual(second, approvalExpectedPendingEntry());
  assert.equal(approvalReadFile(filePath).entries.length, 1);
  assert.deepEqual(approvalReadFile(filePath).entries[0], approvalExpectedPendingEntry());
});

// T43 · R32 · E35; before the deadline stays pending
test("a pending approval times out at its deadline", () => {
  const filePath = approvalNewFilePath();
  requestApproval(filePath, approvalRequest(), approvalNowAt(approvalRequestedTime));
  const contentBefore = readFileSync(filePath, "utf8");

  const beforeDeadline = checkApproval(filePath, "approve", approvalNowAt("2026-12-02T18:00:02.999Z"));

  assert.deepEqual(beforeDeadline, approvalExpectedPendingEntry());
  assert.equal(readFileSync(filePath, "utf8"), contentBefore, "a check before the deadline writes nothing");

  const atDeadline = checkApproval(filePath, "approve", approvalNowAt(approvalTimeoutTime));

  assert.deepEqual(atDeadline, { ...approvalExpectedPendingEntry(), status: "timed_out", decided_at: approvalTimeoutTime, decided_by: "timeout" });
  assert.equal(approvalReadFile(filePath).entries[0].status, "timed_out");
  assert.equal(isApproved(atDeadline), false);
  assert.equal(checkApproval(filePath, "other_node", approvalNowAt(approvalTimeoutTime)), undefined);
  assert.equal(checkApproval(approvalNewFilePath(), "approve", approvalNowAt(approvalTimeoutTime)), undefined);
});

// T44 · R33
test("only an approved entry lets the node go on", async (t) => {
  const statusCases = [
    { status: "approved", expected: true },
    { status: "pending", expected: false },
    { status: "rejected", expected: false },
    { status: "timed_out", expected: false },
  ];
  for (const statusCase of statusCases) {
    await t.test(statusCase.status, () => {
      assert.equal(isApproved({ ...approvalExpectedPendingEntry(), status: statusCase.status }), statusCase.expected);
    });
  }

  await t.test("a missing entry", () => {
    assert.equal(isApproved(undefined), false);
  });
});

// T45 · R34 · approve, reject, E36, E37
test("a decision changes only a pending entry", async (t) => {
  await t.test("approve", () => {
    const filePath = approvalNewFilePath();
    requestApproval(filePath, approvalRequest(), approvalNowAt(approvalRequestedTime));

    const decided = decideApproval(filePath, "approve", approvalDecision(), approvalNowAt("2026-12-01T18:10:00.000Z"));

    const expected = { ...approvalExpectedPendingEntry(), status: "approved", decided_at: "2026-12-01T18:10:00.000Z", decided_by: "cli", reason: "looks right" };
    assert.deepEqual(decided, expected);
    assert.deepEqual(approvalReadFile(filePath).entries[0], expected);
    assert.equal(isApproved(decided), true);
  });

  await t.test("reject", () => {
    const filePath = approvalNewFilePath();
    requestApproval(filePath, approvalRequest(), approvalNowAt(approvalRequestedTime));

    const decided = decideApproval(filePath, "approve", approvalDecision({ decision: "rejected", decided_by: "reviewer", reason: "wrong tone" }), approvalNowAt("2026-12-01T18:10:00.000Z"));

    assert.equal(decided.status, "rejected");
    assert.equal(decided.decided_by, "reviewer");
    assert.equal(decided.reason, "wrong tone");
    assert.equal(isApproved(decided), false);
  });

  const alreadyDecidedCases = [
    { name: "an approved entry", decide: (filePath: string) => decideApproval(filePath, "approve", approvalDecision(), approvalNowAt("2026-12-01T18:10:00.000Z")) },
    { name: "a timed-out entry", decide: (filePath: string) => checkApproval(filePath, "approve", approvalNowAt(approvalTimeoutTime)) },
  ];
  for (const alreadyDecidedCase of alreadyDecidedCases) {
    await t.test(`${alreadyDecidedCase.name} is already_decided`, () => {
      const filePath = approvalNewFilePath();
      requestApproval(filePath, approvalRequest(), approvalNowAt(approvalRequestedTime));
      alreadyDecidedCase.decide(filePath);
      const contentBefore = readFileSync(filePath, "utf8");

      assert.throws(
        () => decideApproval(filePath, "approve", approvalDecision({ decision: "rejected" }), approvalNowAt("2026-12-03T00:00:00.000Z")),
        approvalIsError("already_decided"),
      );

      assert.equal(readFileSync(filePath, "utf8"), contentBefore);
    });
  }

  await t.test("a node with no entry is not_found", () => {
    const filePath = approvalNewFilePath();
    requestApproval(filePath, approvalRequest(), approvalNowAt(approvalRequestedTime));

    assert.throws(() => decideApproval(filePath, "other_node", approvalDecision(), approvalNowAt(approvalRequestedTime)), (error: unknown) => {
      approvalIsError("not_found")(error);
      assert.equal((error as ApprovalError).nodeId, "other_node");
      return true;
    });
  });

  await t.test("a missing file is not_found", () => {
    const filePath = approvalNewFilePath();

    assert.throws(() => decideApproval(filePath, "approve", approvalDecision(), approvalNowAt(approvalRequestedTime)), approvalIsError("not_found"));

    assert.equal(existsSync(filePath), false);
  });
});

// T46 · R35 · E38, E39, run id checked
test("invalid approval requests and files are refused", async (t) => {
  const invalidRequests = [
    { name: "a blank summary", overrides: { summary: "  " } },
    { name: "a blank channel", overrides: { channel: "" } },
    { name: "a zero timeout", overrides: { timeoutMilliseconds: 0 } },
    { name: "a fractional timeout", overrides: { timeoutMilliseconds: 1.5 } },
    { name: "a BigInt payload", overrides: { payload: { n: 1n } } },
  ];
  for (const invalidRequest of invalidRequests) {
    await t.test(`${invalidRequest.name} is invalid_request`, () => {
      const filePath = approvalNewFilePath();

      assert.throws(() => requestApproval(filePath, approvalRequest(invalidRequest.overrides), approvalNowAt(approvalRequestedTime)), (error: unknown) => {
        approvalIsError("invalid_request")(error);
        assert.equal((error as ApprovalError).nodeId, "approve");
        return true;
      });

      assert.equal(existsSync(filePath), false);
    });
  }

  await t.test("a traversal run id is invalid_run_id", () => {
    const filePath = approvalNewFilePath();

    assert.throws(() => requestApproval(filePath, approvalRequest({ run_id: "../../etc" }), approvalNowAt(approvalRequestedTime)), approvalIsRuntimeFileError("invalid_run_id"));

    assert.equal(existsSync(filePath), false);
  });

  await t.test("an upper-case node id is invalid_node_id", () => {
    const filePath = approvalNewFilePath();

    assert.throws(() => requestApproval(filePath, approvalRequest({ node_id: "Approve" }), approvalNowAt(approvalRequestedTime)), approvalIsRuntimeFileError("invalid_node_id"));

    assert.equal(existsSync(filePath), false);
  });

  await t.test("a schema_version 2 file is unsupported_version", () => {
    const filePath = approvalNewFilePath();
    mkdirSync(dirname(filePath), { recursive: true });
    const futureFile = JSON.stringify({ schema_version: 2, run_id: approvalRunId, entries: [] });
    writeFileSync(filePath, futureFile);

    assert.throws(() => requestApproval(filePath, approvalRequest(), approvalNowAt(approvalRequestedTime)), approvalIsRuntimeFileError("unsupported_version"));
    assert.throws(() => checkApproval(filePath, "approve", approvalNowAt(approvalRequestedTime)), approvalIsRuntimeFileError("unsupported_version"));

    assert.equal(readFileSync(filePath, "utf8"), futureFile);
  });
});

// T47 · R36
test("approvalFilePath follows the contracts layout", () => {
  assert.equal(approvalFilePath("/state", approvalRunId), join("/state", "approvals", `${approvalRunId}.json`));
  assert.throws(() => approvalFilePath("/state", "../../etc"), approvalIsRuntimeFileError("invalid_run_id"));
});

// T66 · R05 · finder EC12: an invalid now in the approvals module
test("an invalid now stops every approvals write", () => {
  const invalidNow = () => new Date("x");
  const emptyFilePath = approvalNewFilePath();
  const pendingFilePath = approvalNewFilePath();
  requestApproval(pendingFilePath, approvalRequest(), approvalNowAt(approvalRequestedTime));
  const contentBefore = readFileSync(pendingFilePath, "utf8");

  assert.throws(() => requestApproval(emptyFilePath, approvalRequest(), invalidNow), RangeError);
  assert.throws(() => checkApproval(pendingFilePath, "approve", invalidNow), RangeError);
  assert.throws(() => decideApproval(pendingFilePath, "approve", approvalDecision(), invalidNow), RangeError);

  assert.equal(existsSync(emptyFilePath), false);
  assert.equal(readFileSync(pendingFilePath, "utf8"), contentBefore);
});

// T67 · R31, R35 · finder EC14: huge and non-number timeouts
test("huge or non-number timeouts are refused", async (t) => {
  const badTimeouts = [
    { name: "Infinity", value: Number.POSITIVE_INFINITY as unknown },
    { name: "a string", value: "1000" as unknown },
    { name: "NaN", value: Number.NaN as unknown },
    { name: "a negative number", value: -5 as unknown },
    { name: "above MAX_SAFE_INTEGER", value: (Number.MAX_SAFE_INTEGER + 2) as unknown },
    { name: "a deadline past the last valid Date", value: 8.64e15 as unknown },
  ];
  for (const badTimeout of badTimeouts) {
    await t.test(badTimeout.name, () => {
      const filePath = approvalNewFilePath();

      assert.throws(() => requestApproval(filePath, approvalRequest({ timeoutMilliseconds: badTimeout.value }), approvalNowAt(approvalRequestedTime)), approvalIsError("invalid_request"));

      assert.equal(existsSync(filePath), false);
    });
  }
});

// T83 · R34, R35 · finder EC39: run ids, decisions and deciders are checked
test("approval run ids decisions and deciders are checked", async (t) => {
  await t.test("a request for another run in this run's file is invalid_request", () => {
    const filePath = approvalNewFilePath();
    requestApproval(filePath, approvalRequest(), approvalNowAt(approvalRequestedTime));
    const contentBefore = readFileSync(filePath, "utf8");

    assert.throws(
      () => requestApproval(filePath, approvalRequest({ run_id: approvalOtherRunId, node_id: "second_review" }), approvalNowAt(approvalRequestedTime)),
      approvalIsError("invalid_request"),
    );

    assert.equal(readFileSync(filePath, "utf8"), contentBefore);
  });

  const badDecisions = [
    { name: "a decision for another run", overrides: { run_id: approvalOtherRunId } },
    { name: "a decision that is neither approved nor rejected", overrides: { decision: "maybe" } },
    { name: "a blank decided_by", overrides: { decided_by: "  " } },
  ];
  for (const badDecision of badDecisions) {
    await t.test(`${badDecision.name} is invalid_request`, () => {
      const filePath = approvalNewFilePath();
      requestApproval(filePath, approvalRequest(), approvalNowAt(approvalRequestedTime));
      const contentBefore = readFileSync(filePath, "utf8");

      assert.throws(() => decideApproval(filePath, "approve", approvalDecision(badDecision.overrides), approvalNowAt("2026-12-01T18:10:00.000Z")), approvalIsError("invalid_request"));

      assert.equal(readFileSync(filePath, "utf8"), contentBefore);
    });
  }
});
