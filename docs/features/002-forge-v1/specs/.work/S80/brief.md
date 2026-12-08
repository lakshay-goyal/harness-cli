# S80 brief
Task row (08-workflow.md:107): S80 data-handling-disclosure · REQ-SAFE08 · depends S05, S23, S38, S51 · wave 12 · standard.
Owns: int/services/{data_handling_summary,design_service_pick}*, int/models/data_handling.go, int/dtos/design_dto.go, int/mappers/design_mapper*, int/cli/design_command*. Implicit: apperrors/data_handling_disclosure_errors.go.
REQ-SAFE08 (02-requirements.md:54): data-handling summary (which nodes send which fields where, whether target keeps data local) shown at the design gate and recorded with the picked variant; undeclared egress called out.
PRD :812-814 §14. GAP-BRIEF S80. Decisions D27, D28 (wave-12 rules: extend never rename; wiring is S85).
Contracts: spec nodes have `data_egress []string` (host names, S05 4.1 :126, S23 D14); L0-09 (S23 R18) errors when llm/agent/external_write/uses node has none; S38 D08 failed lint blocks pick; S38 RunDesign takes a services.Prompter (S19).
