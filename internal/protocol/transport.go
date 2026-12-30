package protocol

import (
	"context"
	"encoding/json"
	"time"
)

// Client is the transport-agnostic interface for communicating with an MCP server.
type Client interface {
	Call(ctx context.Context, method string, params any) (json.RawMessage, *RPCError, time.Duration, error)
	Notify(method string, params any) error
	Close(grace time.Duration) (cleanExit bool, exitErr error)
	PollutedStdout() []string
	Stderr() string
	Alive() bool
	Transport() string
}
