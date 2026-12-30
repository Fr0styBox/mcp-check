package checks

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/ivaldesb/mcp-check/internal/protocol"
)

func boolPtr(b bool) *bool { return &b }

func TestCheckFuzzModesAndMCP031(t *testing.T) {
	tools := []protocol.Tool{
		{
			Name:        "safe_tool",
			Annotations: &protocol.ToolAnnotations{ReadOnlyHint: boolPtr(true)},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"q": map[string]any{"type": "string"},
				},
			},
		},
		{
			Name:        "danger_tool",
			Annotations: &protocol.ToolAnnotations{DestructiveHint: boolPtr(true)},
			InputSchema: map[string]any{"type": "object"},
		},
	}

	t.Run("internal error triggers MCP031 and skips destructive", func(t *testing.T) {
		fc := &fakeClient{
			alive:  true,
			rpcErr: &protocol.RPCError{Code: -32603, Message: "internal failure"},
		}
		findings := CheckFuzz(context.Background(), fc, tools, time.Second, nil, false)
		got := map[string]bool{}
		for _, f := range findings {
			got[f.RuleID] = true
		}
		if !got["MCP031"] || !got["MCP032"] {
			t.Fatalf("expected MCP031 and MCP032, got %+v", findings)
		}
		for _, call := range fc.calls {
			if call.Name == "danger_tool" {
				t.Fatalf("destructive tool should have been skipped")
			}
		}
	})

	t.Run("stack trace leak in tool result triggers MCP031", func(t *testing.T) {
		fc := &fakeClient{
			alive: true,
			raw:   json.RawMessage(`{"content":[{"type":"text","text":"Traceback (most recent call last): boom"}]}`),
		}
		findings := CheckFuzz(context.Background(), fc, tools, time.Second, []string{"safe_tool"}, false)
		found := false
		for _, f := range findings {
			if f.RuleID == "MCP031" {
				found = true
			}
		}
		if !found {
			t.Fatalf("expected MCP031 for stack trace leak, got %+v", findings)
		}
	})

	t.Run("unsafe includes destructive tool", func(t *testing.T) {
		fc := &fakeClient{alive: true, raw: json.RawMessage(`{}`)}
		_ = CheckFuzz(context.Background(), fc, tools, time.Second, nil, true)
		calledDanger := false
		for _, call := range fc.calls {
			if call.Name == "danger_tool" {
				calledDanger = true
			}
		}
		if !calledDanger {
			t.Fatalf("expected danger_tool to be fuzzed when unsafe=true")
		}
	})
}
