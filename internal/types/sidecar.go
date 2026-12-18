package types

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"
)

// Client is one running sidecar process.
type Client interface {
	// Call sends a request and decodes the response's result into result.
	// nil params are sent as {}; a nil result means the result is discarded.
	Call(ctx context.Context, method string, params any, result any) error
	// Capabilities returns a copy of the methods the sidecar announced in its hello answer.
	Capabilities() []string
	// Hello returns a copy of the sidecar's full hello answer.
	Hello() HelloResult
	// Close shuts the sidecar down and leaves no process behind. A second Close returns nil.
	Close(ctx context.Context) error
}

// Handlers receive what the sidecar sends on its own. Both run on the reader goroutine, in arrival order, so
// they must be quick and must not call the Client (spec D08).
type Handlers struct {
	// OnNotification receives every notification (such as agent.event). nil drops them.
	OnNotification func(method string, params json.RawMessage)
	// OnRequest answers every sidecar request (such as gate.decide_tool_call). nil answers -32601.
	OnRequest func(method string, params json.RawMessage) (any, error)
}

// ProcessSpec says how to start one sidecar. Zero durations and sizes mean the defaults above.
type ProcessSpec struct {
	Language         string   // typescript | python
	Command          []string // program and arguments, e.g. ["node", "<home>/typescript/src/main.ts"]
	WorkingDirectory string   // "" = Forge's own working directory
	Env              []string // added after os.Environ(), so an entry here wins
	HandshakeTimeout time.Duration
	ShutdownGrace    time.Duration
	MaxLineBytes     int
	Logger           *slog.Logger // stderr lines (debug) and protocol warnings (warn); nil = discard
}

// HelloParams are the params of sidecar.hello.
type HelloParams struct {
	ForgeVersion    string `json:"forge_version"`
	ProtocolVersion int    `json:"protocol_version"`
}

// Unavailable codes of the optional unavailable field in the hello answer.
const (
	HelloUnavailableSDKNotInstalled = "sdk_not_installed"
	HelloUnavailableSDKIncomplete   = "sdk_incomplete"
)

// HelloUnavailable says why a helper offers no agent capabilities. The field is absent from an older helper.
type HelloUnavailable struct {
	Code string `json:"code"`
}

// HelloResult is the sidecar's answer to sidecar.hello.
type HelloResult struct {
	ProtocolVersion int               `json:"protocol_version"`
	Language        string            `json:"language"`
	SDKVersion      string            `json:"sdk_version"`
	Capabilities    []string          `json:"capabilities"`
	Unavailable     *HelloUnavailable `json:"unavailable,omitempty"`
	// CustomTools is true when the host SDK can register Forge's in-process read_page/search_web tools.
	CustomTools bool `json:"custom_tools,omitempty"`
}
