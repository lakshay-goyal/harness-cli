# S57 findings

- S34 §4.4 (S34-ts-compiler-scaffold.md:146-149): `CompileTarget{Name() string; Compile(spec *models.WorkflowSpec, intent *models.IntentContract, out storage.FileStore) (models.CompileResult, error)}` in package services.
- S34 §4.1 (S34:89-101): CompileResult{Target, OutDirectory, Files (byte order), TemplatedFiles, LLMFiles, LLMOwnedFiles (never nil), KeptFiles (never nil), SpecHash, Checked, NodeVersion}; `CompileTargetTypeScript = "typescript"` in internal/models/compile.go (S34-owned, so S57 adds its constant in its own model file).
- S34 R02 (S34:23): unknown target → ErrUnknownCompileTarget listing registered names; D16 (S34:75): Node check decided by target name → n8n needs no Node.
- S34 R05/R06 (S34:26-27): CompileService returns spec/intent errors and ErrCompileSpecInvalid (CheckSpec) BEFORE calling a target → targets get a valid spec.
- S34 R12 (S34:33): outputs computed in memory first, then written in byte order with WriteFile; write failure → ErrWritingCompiledProject{Path, Err} exit 1 (S34:111); earlier files remain (E28).
- S34 R14 (S34:35): deterministic output, no time/random.
- S34 D17 (S34:76): goldens in internal/services/testdata/golden/<target>/<case>/, refreshed with `go test ./internal/services/ -run Golden -update`; the `-update` flag is declared once by S34's golden test in package services (S39 reuses it, S39:262).
- S34 §4.8 (S34:339-345): trigger needs tz or intent owner_timezone; `uses` must look like `mcp:<connector>/<operation>`.
- S34 test helpers (S34:444): struct-literal specs newXPostingCompileSpec(), newAllKindsCompileSpec() in package services tests (S34 test files; names reusable from the same package).
- S34 wiring (S34:372-373): NewCompileService(specService, intentService, []services.CompileTarget{typeScriptTarget}, …).
- S05 §4.1 (S05-workflow-spec.md): WorkflowSpec{Version, ID, Intent, Trigger SpecTrigger{Type, Cron, Every, Timezone}, Schemas map[string]JSONSchemaSubset, Secrets, Nodes, Edges [][2]string, OnError}; SpecNode fields ID, Kind, Uses, Effects, Model, Prompt, In, Out{Schema}, Rules, OnFail, Human{When, Channel, Timeout}, IdempotencyKey, Replay, Retry, RateLimit, Timeout, Tools, StepCap, DataEgress, Covers, Verify; kinds trigger action llm agent transform check branch map wait human store; trigger types schedule webhook poll manual; JSONSchemaSubset{Type, Description, Properties, Required, Items, Enum, Format}.
- S05 testutil (S05:314-317): SpecTestdata(t, name), NewMemoryStoreWithSpec(t, fileName, path); fixture x_posting_valid.yaml (6 nodes, cron + tz).
- S04: IntentContract.OwnerTimezone (S04-intent-contract.md:106).
- REFINEMENTS S12: top-level trigger feeds the roots; at most one trigger-kind node.
- S26 assets precedent: assets package exposes `[]byte`/`fs.FS` vars with //go:embed (REFINEMENTS S22: assets.ModelPricesJSON).
- internal/storage/file_store.go:15-20 FileStore; MemoryFileStore for tests; testutil.FailingFileStore (testutil.go:34-43).
- 05-architecture.md §3 rule 7 (line 65-67): wiring registers targets.
- S64 (W8, SPEC-NOTES:162-163) imports n8n JSON as the reverse of this mapping → mapping must be a documented, exported table.
