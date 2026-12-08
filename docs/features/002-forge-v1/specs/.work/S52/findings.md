# S52 findings
- S05 model: specs/S05-workflow-spec.md:89-98 WorkflowSpec{Version, ID, Intent, Trigger, Schemas, Secrets, Nodes, Edges, OnError}; :100-105 SpecTrigger; :107-128 SpecNode fields; :130 NodeOutput{Schema}; :131-135 HumanGate; :136-141 RetryPolicy; :142-151 NodeVerify; :153-162 JSONSchemaSubset; :80-82 NodeKind consts.
- S05 fixtures: :283-287 x_posting_valid.yaml, x_posting_valid_reordered.yaml, x_posting_v2_linkedin.yaml (draft prompt @4, publish_linkedin external_write); :317 NewMemoryStoreWithSpec(t, fileName, path); :203 NewSpecRepository; :173-193 excerpt (publish uses mcp:x/create_post, rate_limit research://claims/C7).
- S12 (REFINEMENTS): only `map` may close a cycle — reachability must use a visited set.
- S34 §4.8: `uses` = mcp:<connector>/<operation>; In binding = <node>.out or <node>.out.<field>.
- internal/services/project_service.go:24-48 interface + constructor shape; internal/models/project_state.go:10 schema version const.
- internal/apperrors/validation_errors.go:6-12 ErrInvalidInput{Field, Reason}, NewErrInvalidInput (exit 2) — reused by NextVersion.
- testutil.go:14-22 FixedTime/FixedClock/DiscardLogger (not needed: S52 is pure).
