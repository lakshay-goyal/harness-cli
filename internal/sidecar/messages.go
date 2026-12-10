// Package sidecar is the generic JSON-RPC 2.0 client Forge uses to talk to a sidecar host (a TypeScript or
// Python process) over its stdin and stdout. It knows nothing about agents or claims: params and results are
// plain JSON. The protocol is written down in sidecars/protocol/README.md.
package sidecar

import (
	"encoding/json"
	"strconv"

	"harness_cli/internal/apperrors/sharederrors"
)

// jsonRPCVersion is the value of the "jsonrpc" field of every message.
const jsonRPCVersion = "2.0"

// The two methods every sidecar answers, whatever its capabilities.
const (
	helloMethod    = "sidecar.hello"
	shutdownMethod = "sidecar.shutdown"
)

// Error codes of sidecars/protocol/error_codes.json.
const (
	errorCodeParseError             = -32700
	errorCodeInvalidRequest         = -32600
	errorCodeMethodNotFound         = -32601
	errorCodeInvalidParams          = -32602
	errorCodeInternalError          = -32603
	errorCodeCapabilityNotSupported = -32001
	errorCodeRunAborted             = -32002
	errorCodeUpstreamSDKError       = -32003
	errorCodeBudgetExceeded         = -32004
)

// jsonNull is the JSON text null. A field that holds it counts as absent.
const jsonNull = "null"

// wireMessage is one JSON-RPC message on the wire: a request, a notification or a response.
// ID, Params, Result and Error.Data stay raw JSON, so the client never needs to know their shape.
type wireMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *wireError      `json:"error,omitempty"`
}

// wireError is the "error" member of an error response.
type wireError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

// newRequestMessage builds a request with an integer id.
func newRequestMessage(id int64, method string, params json.RawMessage) wireMessage {
	encodedID := json.RawMessage(strconv.FormatInt(id, 10))
	return wireMessage{JSONRPC: jsonRPCVersion, ID: encodedID, Method: method, Params: params}
}

// newResultMessage builds a success response that echoes the request's id.
func newResultMessage(id json.RawMessage, result json.RawMessage) wireMessage {
	return wireMessage{JSONRPC: jsonRPCVersion, ID: id, Result: result}
}

// newErrorMessage builds an error response that echoes the request's id.
func newErrorMessage(id json.RawMessage, code int, message string) wireMessage {
	return wireMessage{JSONRPC: jsonRPCVersion, ID: id, Error: &wireError{Code: code, Message: message}}
}

// remoteError turns the error of a response into the typed error of its code (spec R10).
// error.data is kept exactly as received; a JSON null counts as no data.
func remoteError(language string, method string, responseError wireError) error {
	data := responseError.Data
	if string(data) == jsonNull {
		data = nil
	}

	switch responseError.Code {
	case errorCodeCapabilityNotSupported:
		return sharederrors.NewErrCapabilityNotSupported(language, method)
	case errorCodeRunAborted:
		return sharederrors.NewErrSidecarRunAborted(method, responseError.Message, data)
	case errorCodeUpstreamSDKError:
		return sharederrors.NewErrSidecarUpstream(method, responseError.Message, data)
	case errorCodeBudgetExceeded:
		return sharederrors.NewErrSidecarBudgetExceeded(method, responseError.Message, data)
	}
	return sharederrors.NewErrSidecarCallFailed(method, responseError.Message, responseError.Code, data)
}
