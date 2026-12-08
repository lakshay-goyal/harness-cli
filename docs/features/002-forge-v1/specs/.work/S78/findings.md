# S78 findings (all from earlier specs; no code exists yet for these)
F01 S05 §4.1: WorkflowSpec{Trigger SpecTrigger{Type,Cron,Every,Timezone}; Nodes []SpecNode; Edges [][2]string}; SpecNode.Kind/Effects/Human *HumanGate. Kinds: trigger action llm agent transform check branch map wait human store. Effects none read write external_write ("" = none, S05 show prints none).
F02 S05 §4.5: SpecService.GetSpec(path) (""=spec.yaml), SpecHash(spec); errors ErrSpecNotFound(3) ErrLoadingSpec(1) ErrSpecMalformed(2). CheckSpec exists (pure).
F03 S38 §4.4: VariantRepository.VariantSpecPath(letter) "variants/<x>/spec.yaml"; letters models.VariantLetterA/B/C (§4.1). Spec files are on the Forge (.forge) store; SpecService reads them.
F04 S50 §4.2: NewReportRenderService(forgeReportRepository, projectReportRepository, forgeFileStore, projectFileStore, secretScanner, logger); interface RenderHTML(report), RenderReportFile(options). §4.1 template uses only {{.Field}} if/range/else/end; no FuncMap (D04). Golden report_render_service_golden.html (D12). CSP meta default-src 'none' (R04). Page sections end: Cost then footer (§4.4). S53 builds it; S61 R03 calls RenderReportFile after saving a report.
F05 S50 report model: VerifyReport.SpecHash bare lowercase hex (S21 :300).
F06 S50 R19 + E14 path guard shape (relative, no .., extension); `--out` is a project-store path (S50 D08).
F07 S02 R17: App.ProjectFileStore; FileStore.WriteFile atomic, RootDirectory() (S02:96,106). runCommandForTest (S02:147).
F08 S13: services.RedactText(text, scanner), nil scanner = default (S13 R12).
F09 S05 §4.6 testdata + testutil.SpecTestdata / NewMemoryStoreWithSpec (S05 :283-321). x_posting_valid: 6 nodes, human node `approve`, publish external_write, edges next_post→draft→guard→approve→publish→record.
F10 S50 errors shape: apperrors file per domain with NewErrXxx, Error, Unwrap, ExitCode, ErrorCode.
