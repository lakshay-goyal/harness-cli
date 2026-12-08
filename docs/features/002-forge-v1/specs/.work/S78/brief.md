# S78 brief
Task row (08-workflow.md:105): S78 spec-diagram · REQ-C19 · depends S05, S38, S50 · wave 12 · standard.
Owns: internal/services/{spec_diagram_service,mermaid_renderer,report_render_service}*, internal/assets/report/**, internal/cli/diagram_command*.
Implicit (WRITER-BRIEF 7): internal/apperrors/spec_diagram_errors.go.
Card REQ-C19 (02-requirements.md:79): deterministic Mermaid diagram of a spec or variant, on demand and in the HTML report; golden + escaping tests; report contains it.
PRD :353 design phase "Out: spec.yaml + variants + diagram + cost projection"; :85 "a diagram is rendered for review only". S38 §8 left it out (S38:661).
GAP-BRIEF: `forge diagram [--variant a|b|c] [--out file]`; diagram section in S50 report; escape every label; golden tests; never feeds back into the spec.
Contracts used: S05 SpecService.GetSpec/SpecHash, WorkflowSpec/SpecNode/HumanGate (S05 §4.1), S38 VariantRepository.VariantSpecPath + letters, S50 NewReportRenderService, RenderHTML/RenderReportFile, template + golden, S13 RedactText, S02 ProjectFileStore, runCommandForTest.
