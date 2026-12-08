# S58 findings (code facts; most dependencies are specs, not code yet)

## Today's code
- internal/storage/file_store.go:15-21 FileStore {ReadFile, WriteFile, FileExists, RootDirectory}; S02 adds AppendFile/ListFiles.
- internal/storage/memory_file_store.go:16 NewMemoryFileStore; local_file_store.go:39 WriteFile (atomic).
- internal/apperrors/project_errors.go:40-55 error shape: struct + NewErr… + Error/Unwrap/ExitCode/ErrorCode.
- internal/apperrors/exit_codes.go:7-11 codes 0–4 today; 5–10 added by S02 (06-contracts §3).
- internal/services/project_service.go: reference service shape (constructor takes interfaces, logger).
- No internal/assets, no compile code yet (built by S34, wave 4).

## Dependency contracts (from written specs)
- S34 §4.1 models.CompileResult {Target, OutDirectory, Files, TemplatedFiles, LLMFiles, LLMOwnedFiles, KeptFiles, SpecHash, Checked, NodeVersion}.
- S34 §4.2 apperrors: ErrCompileSpecUnsupported{NodeID, Field, Reason} (2), ErrRenderingTemplate{TemplatePath, Err} (1),
  ErrWritingCompiledProject{Path, Err} (1); NewErr… in table order.
- S34 §4.4 services.CompileTarget{Name(); Compile(spec, intent, out)}; NewTypeScriptTarget(templateFiles, runtimeFiles, hashSpec);
  outputPathFor(templatePath, templateRoot, nodeIdentifier) (string, bool) in template_renderer.go (same package services);
  CompileService runs Node version + --check only for target "typescript" (S34 D16, R04, R26) → agent-sdk: Checked=false.
- S34 §4.5 package.json/tsconfig shape; §4.6 `<<<FORGE_INPUT_DATA` / `FORGE_INPUT_DATA>>>` data fences; connectors.json
  `{"schema_version":1,"connectors":{"x":{"command","args"}}}` + connectors.example.json; §4.8 reasons (uses grammar).
- S34 D05 delims <% %>, missingkey=error; D04 .stub.tmpl LLM-owned, written only when absent; D17 goldens + files.txt + -update.
- S34 R12 compute all outputs first, write in byte order; R14 deterministic; R24 strippable TS only.
- S05 §4.1 SpecNode{ID, Kind, Effects, Model, Prompt, In, Out.Schema, Tools, StepCap, Timeout, DataEgress, Covers};
  agent requires tools, step_cap ≥ 1, effects (R11/W19); WorkflowSpec{ID, Trigger{Type,Cron,Every,Timezone}, Schemas, Secrets, Nodes, Edges}.
- S05 SpecHash(spec) → 64 lowercase hex (S05 §4.3 line 213).
- S04 IntentContract{Goal, OwnerTimezone, Budget …}; testutil.NewJobSearchIntent() (S04 §4 line 369).
- S15 D20 pins @anthropic-ai/claude-agent-sdk 0.3.332; S15 §4.5 option names.
- S08 R09 / REFINEMENTS: Forge-allowed built-in tools Read, Write, Edit, NotebookEdit, Glob, Grep, WebSearch, WebFetch.
- S41 D03 step = tool_call; R08 max_turns also fails step cap; S41 Q01 trajectory source could be S58's events.
- S26 llm_client / S34 runtime are NOT copied (agent-sdk project is self-contained).
