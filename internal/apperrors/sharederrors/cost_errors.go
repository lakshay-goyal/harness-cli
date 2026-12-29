package sharederrors

import (
	"fmt"
	"strings"
)

// ErrPricingTableInvalid means the embedded price table breaks one of its rules.
type ErrPricingTableInvalid struct {
	Reason string
	Cause  error // may be nil
}

// NewErrPricingTableInvalid creates an ErrPricingTableInvalid. The cause may be nil.
func NewErrPricingTableInvalid(reason string, cause error) error {
	return &ErrPricingTableInvalid{Reason: reason, Cause: cause}
}

func (e *ErrPricingTableInvalid) Error() string {
	return fmt.Sprintf("the pricing table is invalid: %s", e.Reason)
}

func (e *ErrPricingTableInvalid) ExitCode() int     { return ExitCodeInternalError }
func (e *ErrPricingTableInvalid) ErrorCode() string { return "pricing_table_invalid" }
func (e *ErrPricingTableInvalid) Unwrap() error     { return e.Cause }

// ErrInvalidUsage means a token usage cannot be priced: a blank model or a negative count.
type ErrInvalidUsage struct {
	Field  string
	Reason string
}

// NewErrInvalidUsage creates an ErrInvalidUsage for one field.
func NewErrInvalidUsage(field string, reason string) error {
	return &ErrInvalidUsage{Field: field, Reason: reason}
}

func (e *ErrInvalidUsage) Error() string {
	return fmt.Sprintf("invalid usage: %s: %s", e.Field, e.Reason)
}

func (e *ErrInvalidUsage) ExitCode() int     { return ExitCodeInternalError }
func (e *ErrInvalidUsage) ErrorCode() string { return "invalid_usage" }

// ErrUnknownModelPrice means the price table has no price for a model name.
type ErrUnknownModelPrice struct {
	Model      string
	NodeID     string // "" when the model did not come from a spec node
	KnownNames []string
}

// NewErrUnknownModelPrice creates an ErrUnknownModelPrice. The node id may be "".
func NewErrUnknownModelPrice(model string, nodeID string, knownNames []string) error {
	return &ErrUnknownModelPrice{Model: model, NodeID: nodeID, KnownNames: knownNames}
}

func (e *ErrUnknownModelPrice) Error() string {
	// %q escapes control characters, so spec text cannot disturb the terminal.
	nodePart := ""
	if e.NodeID != "" {
		nodePart = fmt.Sprintf(" (node %q)", e.NodeID)
	}
	return fmt.Sprintf("no price for model %q%s; known: %s", e.Model, nodePart, strings.Join(e.KnownNames, ", "))
}

func (e *ErrUnknownModelPrice) ExitCode() int     { return ExitCodeInvalidInput }
func (e *ErrUnknownModelPrice) ErrorCode() string { return "unknown_model_price" }

// ErrUnknownShortModelName means a spec holds a short model name, such as "tier:smart", that Forge does not know.
type ErrUnknownShortModelName struct {
	Name       string
	KnownNames []string
}

// NewErrUnknownShortModelName creates an ErrUnknownShortModelName.
func NewErrUnknownShortModelName(name string, knownNames []string) error {
	return &ErrUnknownShortModelName{Name: name, KnownNames: knownNames}
}

func (e *ErrUnknownShortModelName) Error() string {
	return fmt.Sprintf("%q is not a short model name Forge knows (known: %s)", e.Name, strings.Join(e.KnownNames, ", "))
}

func (e *ErrUnknownShortModelName) ExitCode() int     { return ExitCodeInvalidInput }
func (e *ErrUnknownShortModelName) ErrorCode() string { return "unknown_short_model_name" }

// ErrCostNotProjectable means the monthly cost of a spec cannot be worked out.
type ErrCostNotProjectable struct {
	Reason string
	Cause  error // may be nil
}

// NewErrCostNotProjectable creates an ErrCostNotProjectable. The cause may be nil.
func NewErrCostNotProjectable(reason string, cause error) error {
	return &ErrCostNotProjectable{Reason: reason, Cause: cause}
}

func (e *ErrCostNotProjectable) Error() string {
	message := fmt.Sprintf("cannot project the monthly cost: %s", e.Reason)
	if e.Cause != nil {
		message = fmt.Sprintf("%s: %v", message, e.Cause)
	}
	return message
}

func (e *ErrCostNotProjectable) ExitCode() int     { return ExitCodeInvalidInput }
func (e *ErrCostNotProjectable) ErrorCode() string { return "cost_not_projectable" }
func (e *ErrCostNotProjectable) Unwrap() error     { return e.Cause }

// ErrRefreshingModelPrices means the price list could not be downloaded or saved. The old list stays in use.
type ErrRefreshingModelPrices struct {
	Cause error
}

// NewErrRefreshingModelPrices creates an ErrRefreshingModelPrices around the failure.
func NewErrRefreshingModelPrices(cause error) error {
	return &ErrRefreshingModelPrices{Cause: cause}
}

func (e *ErrRefreshingModelPrices) Error() string {
	return fmt.Sprintf("the model price list could not be refreshed: %v", e.Cause)
}

func (e *ErrRefreshingModelPrices) ExitCode() int     { return ExitCodeInternalError }
func (e *ErrRefreshingModelPrices) ErrorCode() string { return "model_prices_not_refreshed" }
func (e *ErrRefreshingModelPrices) Unwrap() error     { return e.Cause }
