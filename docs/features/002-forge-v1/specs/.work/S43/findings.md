# S43 findings
- internal/storage/file_store.go:15-21 FileStore ReadFile/WriteFile/FileExists/RootDirectory (WriteFile atomic in LocalFileStore, simple-code rule).
- internal/services/project_service.go:24-49 interface + unexported struct + constructor with logger (copy shape).
- internal/apperrors/validation_errors.go:6-21 ErrInvalidInput (not needed: RunEdgeTests takes no input).
- No assets package today; S26 adds internal/assets with TypeScriptRuntimeFiles (embed dir) — copy the //go:embed shape.
- S05 §4: JSONSchemaSubset{Type, Description, Properties, Required, Items, Enum, Format, MinLength, MaxLength}; SpecNode.In "node.out(.field)*"; NodeOutput{Schema}.
- S12 R14 binding pattern ^[a-z][a-z0-9_]*\.out(\.[A-Za-z_][A-Za-z0-9_]*)*$ ; D05 consumers have no input schema.
- S26 §4.4 retry.ts exports createSeededRandom(seed) (mulberry32) and seedFromText(text) (FNV-1a).
- S21 CombineCheckStatuses: skipped ignored, empty/all-skipped → unknown.
