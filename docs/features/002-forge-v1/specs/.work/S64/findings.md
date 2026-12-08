# S64 findings
- internal/apperrors/project_errors.go:5-20 error shape; internal/storage/memory_file_store.go:16; local_file_store.go:39 atomic write.
- S57 §4.2 models.N8nWorkflow{Name, Nodes, Connections map[name]N8nNodeConnections, Settings{Timezone}}, N8nNode{ID, Name, Type, TypeVersion, Parameters, Credentials}, N8nConnection{Node, Type, Index}; §4.3 N8nNodeTypeCatalog{Nodes, Connectors}, assets.N8nNodeTypesJSON; §4.4 mapping rows 1-11; R10 uses `mcp:<connector>/<operation>`.
- S05 §4 WorkflowSpec/SpecNode/SpecTrigger{Type, Cron, Every, Timezone}/RetryPolicy{On, Max, Backoff}/HumanGate{Channel, Timeout}/JSONSchemaSubset{Type}; rules W02 id, W05 schedule cron|every, W07 5-field cron, W14 node ids, W16 effects on action, W17 uses, W18 llm prompt + out.schema, W19 human channel, W27 timeout duration, W29 on_fail route; idempotency_key is a lint (L0) rule, not CheckSpec. SpecService.CheckSpec; SpecRepository.SaveSpec(path, spec); DefaultSpecPath.
- S04 IntentContract fields; Assumption{Slot, Value, Assumed}; IntentRepository.SaveIntent/IntentExists; IntentService.CheckIntent.
- S54 §4.1 VerifyRequest{TopLayer "L0"} = partial run (phase untouched); §4.2 RunVerification → VerifyOutcome{Report, ReportPath}; §4.5 ErrVerificationFailed 6.
- S38 R09/R10/D04 structured proposal checks + one repair; S07 AgentRunRequest/Result; S08 GetProfile("architect").
- S13 RedactText(text, scanner) (06-contracts §5 S13).
