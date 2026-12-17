package buildmodels

// CompileTargetTypeScript is the name of the TypeScript compile target.
const CompileTargetTypeScript = "typescript"

// CompileResult says what one compile wrote.
type CompileResult struct {
	Target         string   `json:"target"`
	OutDirectory   string   `json:"out_directory"`   // the output store's RootDirectory()
	Files          []string `json:"files"`           // every output path, byte order
	TemplatedFiles int      `json:"templated_files"` // outputs that are not LLM-owned (runtime copies included)
	LLMFiles       int      `json:"llm_files"`       // LLM-owned outputs (prompts, bodies)
	LLMOwnedFiles  []string `json:"llm_owned_files"` // never nil
	KeptFiles      []string `json:"kept_files"`      // LLM-owned files that already existed; never nil
	SpecHash       string   `json:"spec_hash"`       // S05 SpecHash: 64 lowercase hex
	SpecID         string   `json:"spec_id"`         // the compiled spec's id, for the command summary
	NodeCount      int      `json:"node_count"`      // how many nodes the spec has, for the command summary
	Checked        bool     `json:"checked"`
	BuiltNotRun    bool     `json:"built_not_run,omitempty"`  // it loads, but it cannot run yet
	NotRunReason   string   `json:"not_run_reason,omitempty"` // why, for example "pydantic is not installed"
	NodeVersion    string   `json:"node_version,omitempty"`   // "v22.18.0"
	Warnings       []string `json:"warnings,omitempty"`       // "<path>: <message>" of every build check warning; the build went on
}
