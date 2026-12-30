package checks

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/ivaldesb/mcp-check/internal/protocol"
)

type fakeClient struct {
	raw    json.RawMessage
	rpcErr *protocol.RPCError
	err    error
	stderr string
	alive  bool
	calls  []protocol.ToolCallParams
}

func (f *fakeClient) Call(_ context.Context, _ string, params any) (json.RawMessage, *protocol.RPCError, time.Duration, error) {
	if p, ok := params.(protocol.ToolCallParams); ok {
		f.calls = append(f.calls, p)
	}
	return f.raw, f.rpcErr, 0, f.err
}
func (f *fakeClient) Notify(_ string, _ any) error        { return nil }
func (f *fakeClient) Close(_ time.Duration) (bool, error) { return true, nil }
func (f *fakeClient) PollutedStdout() []string            { return nil }
func (f *fakeClient) Stderr() string                      { return f.stderr }
func (f *fakeClient) Alive() bool                         { return f.alive }
func (f *fakeClient) Transport() string                   { return "stdio" }

func TestCheckResourcesList(t *testing.T) {
	if _, findings := checkResourcesList(context.Background(), &fakeClient{err: errors.New("boom")}, time.Second); len(findings) != 1 || findings[0].RuleID != "MCP005" {
		t.Fatalf("expected MCP005 on transport error, got %+v", findings)
	}
	if _, findings := checkResourcesList(context.Background(), &fakeClient{rpcErr: &protocol.RPCError{Code: -32601, Message: "missing"}}, time.Second); len(findings) != 1 || findings[0].RuleID != "MCP005" {
		t.Fatalf("expected MCP005 on RPC error, got %+v", findings)
	}
	if _, findings := checkResourcesList(context.Background(), &fakeClient{raw: json.RawMessage(`{"resources":null}`)}, time.Second); len(findings) != 1 || findings[0].RuleID != "MCP005" {
		t.Fatalf("expected MCP005 on null payload, got %+v", findings)
	}

	raw := json.RawMessage(`{"resources":[{"uri":"","name":""},{"uri":"a://1","name":"one"},{"uri":"a://1","name":"dup","description":"ok"}]}`)
	res, findings := checkResourcesList(context.Background(), &fakeClient{raw: raw}, time.Second)
	if res == nil || len(res) != 3 {
		t.Fatalf("expected 3 resources, got %d", len(res))
	}
	got := map[string]bool{}
	for _, f := range findings {
		got[f.RuleID] = true
	}
	if !got["MCP014"] || !got["MCP012"] {
		t.Fatalf("expected MCP014 and MCP012, got %+v", findings)
	}
}

func TestCheckPromptsList(t *testing.T) {
	if _, findings := checkPromptsList(context.Background(), &fakeClient{err: errors.New("boom")}, time.Second); len(findings) != 1 || findings[0].RuleID != "MCP006" {
		t.Fatalf("expected MCP006 on transport error, got %+v", findings)
	}
	if _, findings := checkPromptsList(context.Background(), &fakeClient{rpcErr: &protocol.RPCError{Code: -32601, Message: "missing"}}, time.Second); len(findings) != 1 || findings[0].RuleID != "MCP006" {
		t.Fatalf("expected MCP006 on RPC error, got %+v", findings)
	}
	if _, findings := checkPromptsList(context.Background(), &fakeClient{raw: json.RawMessage(`{"prompts":null}`)}, time.Second); len(findings) != 1 || findings[0].RuleID != "MCP006" {
		t.Fatalf("expected MCP006 on null payload, got %+v", findings)
	}

	raw := json.RawMessage(`{"prompts":[{"name":"","arguments":[{"name":""}]},{"name":"p1","description":"ok"},{"name":"p1"}]}`)
	prompts, findings := checkPromptsList(context.Background(), &fakeClient{raw: raw}, time.Second)
	if len(prompts) != 3 {
		t.Fatalf("expected 3 prompts, got %d", len(prompts))
	}
	got := map[string]bool{}
	for _, f := range findings {
		got[f.RuleID] = true
	}
	if !got["MCP015"] || !got["MCP012"] {
		t.Fatalf("expected MCP015 and MCP012, got %+v", findings)
	}
}
