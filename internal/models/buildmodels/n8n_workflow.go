package buildmodels

// CompileTargetN8n is the name of the n8n compile target.
const CompileTargetN8n = "n8n"

// CurrentN8nNodeTypeCatalogVersion is the only node-type catalog format this Forge reads.
const CurrentN8nNodeTypeCatalogVersion = 1

// CurrentN8nCompileReportVersion is the format version written into n8n/compile-report.json.
const CurrentN8nCompileReportVersion = 1

// Report statuses.
const (
	N8nNodeStatusMapped     = "mapped"      // works as written
	N8nNodeStatusNeedsSetup = "needs_setup" // the user finishes it in the n8n editor
)

// Connection types.
const (
	N8nConnectionMain          = "main"
	N8nConnectionLanguageModel = "ai_languageModel"
)

// N8nWorkflow is the importable n8n workflow file.
type N8nWorkflow struct {
	Name        string                        `json:"name"`
	Nodes       []N8nNode                     `json:"nodes"`
	Connections map[string]N8nNodeConnections `json:"connections"`
	Settings    N8nSettings                   `json:"settings"`
	PinData     map[string][]N8nItem          `json:"pinData,omitempty"`
}

// N8nNode mirrors n8n's INode (the fields Forge sets).
type N8nNode struct {
	ID          string                            `json:"id"`
	Name        string                            `json:"name"`
	Type        string                            `json:"type"`
	TypeVersion float64                           `json:"typeVersion"`
	Position    [2]int                            `json:"position"`
	Parameters  map[string]any                    `json:"parameters"` // never nil: {} when empty
	Credentials map[string]N8nCredentialReference `json:"credentials,omitempty"`
	WebhookID   string                            `json:"webhookId,omitempty"`
	Notes       string                            `json:"notes,omitempty"`
	OnError     string                            `json:"onError,omitempty"`
	RetryOnFail bool                              `json:"retryOnFail,omitempty"`
	MaxTries    int                               `json:"maxTries,omitempty"`
}

// N8nNodeConnections maps a connection type ("main", "ai_languageModel") to outputs, each a list of targets.
type N8nNodeConnections map[string][][]N8nConnection

// N8nConnection is n8n's IConnection.
type N8nConnection struct {
	Node  string `json:"node"`
	Type  string `json:"type"`
	Index int    `json:"index"`
}

// N8nCredentialReference names a credential the user creates in n8n; ID is always nil (written as null).
type N8nCredentialReference struct {
	ID   *string `json:"id"`
	Name string  `json:"name"`
}

// N8nSettings is the workflow settings object.
type N8nSettings struct {
	Timezone string `json:"timezone,omitempty"`
}

// N8nItem is one pinned item.
type N8nItem struct {
	JSON map[string]any `json:"json"`
}

// N8nCompileReport is n8n/compile-report.json.
type N8nCompileReport struct {
	SchemaVersion int                 `json:"schema_version"`
	Target        string              `json:"target"`
	Workflow      string              `json:"workflow"`
	SpecHash      string              `json:"spec_hash"`
	Nodes         []N8nNodeReport     `json:"nodes"`       // trigger first, then spec order
	Credentials   []N8nCredentialNeed `json:"credentials"` // sorted by name; never nil
	Notes         []string            `json:"notes"`       // spec-level notes; never nil
}

// N8nNodeReport says how one spec node (or the synthesized trigger) was mapped.
type N8nNodeReport struct {
	NodeID  string   `json:"node_id"` // "Trigger" for the synthesized trigger
	Kind    string   `json:"kind"`
	N8nName string   `json:"n8n_name"`
	N8nType string   `json:"n8n_type"`
	Status  string   `json:"status"`
	Notes   []string `json:"notes"` // never nil
}

// N8nCredentialNeed is one credential the user must create in n8n.
type N8nCredentialNeed struct {
	Name   string   `json:"name"`
	Type   string   `json:"type"`
	UsedBy []string `json:"used_by"` // sorted n8n node names
}

// N8nNodeTypeCatalog is internal/assets/n8n/node_types.json.
type N8nNodeTypeCatalog struct {
	SchemaVersion int                             `json:"schema_version"`
	Nodes         map[string]N8nNodeType          `json:"nodes"`
	Connectors    map[string]N8nConnectorNodeType `json:"connectors"`
}

// N8nNodeType is one n8n node Forge emits.
type N8nNodeType struct {
	Type             string   `json:"type"`
	TypeVersion      float64  `json:"type_version"`
	CredentialType   string   `json:"credential_type,omitempty"`
	RequiredSettings []string `json:"required_settings,omitempty"`
	Docs             string   `json:"docs"`
}

// N8nConnectorNodeType maps an MCP connector name to n8n's own node for that service.
type N8nConnectorNodeType struct {
	Type             string   `json:"type"`
	TypeVersion      float64  `json:"type_version"`
	CredentialType   string   `json:"credential_type"`
	RequiredSettings []string `json:"required_settings,omitempty"`
	Docs             string   `json:"docs"`
}
