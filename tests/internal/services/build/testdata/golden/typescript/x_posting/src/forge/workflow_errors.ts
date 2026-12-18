// workflow_errors.ts holds the one error type the generated workflow harness throws itself (spec S34 §4.6).
// Runtime errors (ConnectorError, RetryExhaustedError, IdempotencyError …) come from src/runtime/ unchanged.

// WorkflowErrorCode says why the harness stopped a node.
export type WorkflowErrorCode =
  | "missing_input"
  | "connector_not_configured"
  | "check_failed"
  | "approval_rejected"
  | "awaiting_approval"
  | "not_built"
  | "fan_out_too_large"
  | "bad_branch_result"
  | "bad_check_result"
  | "bad_output_shape"
  | "output_file_edited"
  | "approval_mismatch"
  | "approval_hash_missing"
  | "send_failed"
  | "fetch_failed"
  | "llm_failed"
  | "step_cap"
  | "timeout"
  | "retry_exhausted";

// WorkflowError is thrown by the harness when a node cannot go on. Its code becomes the span's error_code.
export class WorkflowError extends Error {
  readonly code: WorkflowErrorCode;
  readonly nodeId: string;

  constructor(code: WorkflowErrorCode, nodeId: string, message: string, cause?: unknown) {
    super(message, cause === undefined ? undefined : { cause });
    this.name = "WorkflowError";
    this.code = code;
    this.nodeId = nodeId;
  }
}
