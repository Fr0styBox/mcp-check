package checks

import (
	"strings"
	"testing"

	"github.com/ivaldesb/mcp-check/internal/protocol"
)

func TestCheckTokens(t *testing.T) {
	tools := []protocol.Tool{
		{
			Name:        "bloated_tool",
			Description: strings.Repeat("verbose description text ", 200),
			InputSchema: map[string]any{"type": "object"},
		},
	}

	total, usage, findings := CheckTokens(tools, 500, 200)
	if total <= 500 {
		t.Fatalf("expected total > 500, got %d", total)
	}
	if len(usage) != 1 || usage[0].Name != "bloated_tool" {
		t.Fatalf("unexpected usage: %+v", usage)
	}

	got := map[string]Severity{}
	for _, f := range findings {
		got[f.RuleID] = f.Severity
	}
	if got["MCP020"] != SeverityHigh {
		t.Errorf("expected MCP020 severity high (>2x budget), got %q", got["MCP020"])
	}
	if got["MCP021"] != SeverityLow {
		t.Errorf("expected MCP021 severity low, got %q", got["MCP021"])
	}
}
