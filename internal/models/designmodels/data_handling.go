package designmodels

import "time"

// CurrentDataHandlingSchemaVersion is the version of .forge/data_handling.json.
const CurrentDataHandlingSchemaVersion = 1

// Destination categories of one data flow.
const (
	DataDestinationModelProvider = "model_provider"
	DataDestinationTarget        = "target"
	DataDestinationConnector     = "connector"
	DataDestinationDeclared      = "declared"
)

// DataFlow describes one node that sends data off the machine.
type DataFlow struct {
	NodeID   string   `json:"node_id"`
	NodeKind string   `json:"node_kind"`
	Category string   `json:"category"` // one of the DataDestination constants
	Reason   string   `json:"reason"`   // "it is an llm node" | "it is an agent node" | "it makes an external write" | "it calls a connector" | "it declares data_egress"
	Model    string   `json:"model"`    // the id of the model the step runs, may be ""
	Uses     string   `json:"uses"`     // connector id, may be ""
	Fields   []string `json:"fields"`   // in bindings ordered by input name, never nil
	Hosts    []string `json:"hosts"`    // data_egress entries, never nil
	Declared bool     `json:"declared"` // true when Hosts is not empty
}

// DataHandlingSummary is what one spec does with the user's data.
type DataHandlingSummary struct {
	StaysLocal        bool       `json:"stays_local"`
	Flows             []DataFlow `json:"flows"`               // spec node order, never nil
	UndeclaredNodeIDs []string   `json:"undeclared_node_ids"` // never nil
	Hosts             []string   `json:"hosts"`               // every declared host once, sorted, never nil
}

// DataHandlingRecord is .forge/data_handling.json.
type DataHandlingRecord struct {
	SchemaVersion int                 `json:"schema_version"`
	Variant       string              `json:"variant"`
	Style         string              `json:"style"`
	SpecHash      string              `json:"spec_hash"` // S05 SpecHash of the variant spec, 64 hex
	RecordedAt    time.Time           `json:"recorded_at"`
	Summary       DataHandlingSummary `json:"summary"`
}

// VariantDataHandling is the summary of one variant of a design run.
type VariantDataHandling struct {
	Letter  string              `json:"letter"`
	Style   string              `json:"style"`
	Summary DataHandlingSummary `json:"summary"`
}

// DisclosedDesignOutcome is the S38 outcome plus a data-handling summary per variant.
type DisclosedDesignOutcome struct {
	DesignOutcome DesignOutcome         `json:"outcome"`
	DataHandling  []VariantDataHandling `json:"data_handling"` // letter order, never nil
}
