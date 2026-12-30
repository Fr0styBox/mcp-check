package checks

import (
	"strings"
	"testing"

	"github.com/ivaldesb/mcp-check/internal/protocol"
)

func TestCheckSchemas(t *testing.T) {
	tools := []protocol.Tool{
		{
			Name:        "bad name!",
			Description: "short",
			InputSchema: map[string]any{
				"type":  "object",
				"oneOf": []any{map[string]any{"required": []string{"x"}}},
				"properties": map[string]any{
					"x": map[string]any{
						"type": "invalid_type",
					},
				},
				"required": []any{"missing_prop"},
			},
		},
		{
			Name:        "bad name!",
			Description: "Duplicate tool with valid length description.",
			InputSchema: nil,
		},
	}

	findings := CheckSchemas(tools)
	got := map[string]bool{}
	for _, f := range findings {
		got[f.RuleID] = true
	}

	for _, want := range []string{"MCP010", "MCP011", "MCP012", "MCP013"} {
		if !got[want] {
			t.Errorf("expected rule %s in findings, got %+v", want, findings)
		}
	}
}

func TestCheckSchemasRealWorldAndDeterministic(t *testing.T) {
	tools := []protocol.Tool{
		{
			Name:        "search",
			Description: "Search items using flexible JSON Schema types.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"zeta": map[string]any{
						"type": []any{"string", "null"},
					},
					"alpha": map[string]any{
						"enum": []any{"fast", "deep"},
					},
				},
			},
		},
	}

	findings := CheckSchemas(tools)
	if len(findings) != 2 {
		t.Fatalf("expected only 2 MCP012 findings (no MCP011 false positives), got %+v", findings)
	}
	if findings[0].RuleID != "MCP012" || !strings.Contains(findings[0].Message, `"alpha"`) {
		t.Errorf("expected alphabetical first finding for alpha, got %+v", findings[0])
	}
	if findings[1].RuleID != "MCP012" || !strings.Contains(findings[1].Message, `"zeta"`) {
		t.Errorf("expected alphabetical second finding for zeta, got %+v", findings[1])
	}
}
