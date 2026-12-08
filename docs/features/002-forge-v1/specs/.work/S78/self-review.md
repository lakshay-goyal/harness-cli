# S78 self-review
- Every R01-R23 appears in a T row (R18 T22, R21 T28, R08 T11). Every error path has a row (E17-E26).
- Owns respected: services spec_diagram_service*, mermaid_renderer*, report_render_service*, assets/report template, cli diagram_command*; apperrors file is implicit (D15). No models/DTO files (D13).
- No contradiction with S50 (constructor and interface kept, golden unchanged), S38 (VariantSpecPath), S05 (GetSpec, SpecHash).
- Invented-decision risk: report shows diagram only on hash match (Q02), `.mmd` only (Q03): in section 9 with defaults.
- check_spec: ok.
