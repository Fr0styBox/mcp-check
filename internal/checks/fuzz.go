package checks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ivaldesb/mcp-check/internal/protocol"
)

var stackTraceMarkers = []string{
	"goroutine ",
	"Traceback (most recent call last)",
	"at Object.",
	"panic:",
}

// CheckFuzz runs safe edge-case tools/call probes to detect crashes and unhandled errors.
// By default it only probes tools annotated with readOnlyHint=true and skips destructive tools.
func CheckFuzz(ctx context.Context, client protocol.Client, tools []protocol.Tool, timeout time.Duration, allowTools []string, unsafe bool) []Finding {
	var findings []Finding
	reportedStack := make(map[string]bool)

	allowSet := make(map[string]bool, len(allowTools))
	for _, name := range allowTools {
		if trimmed := strings.TrimSpace(name); trimmed != "" {
			allowSet[trimmed] = true
		}
	}

	var selected []protocol.Tool
	skipped := 0
	for _, tool := range tools {
		isDestructive := tool.Annotations != nil && tool.Annotations.DestructiveHint != nil && *tool.Annotations.DestructiveHint
		isReadOnly := tool.Annotations != nil && tool.Annotations.ReadOnlyHint != nil && *tool.Annotations.ReadOnlyHint

		if isDestructive && !unsafe {
			skipped++
			continue
		}
		if len(allowSet) > 0 {
			if !allowSet[tool.Name] {
				skipped++
				continue
			}
		} else if !unsafe && !isReadOnly {
			skipped++
			continue
		}
		selected = append(selected, tool)
	}

	if skipped > 0 {
		findings = append(findings, Finding{
			RuleID:   "MCP032",
			Severity: SeverityInfo,
			Message:  fmt.Sprintf("fuzzing skipped %d tool(s) not marked readOnlyHint=true (pass --fuzz-tools or --fuzz-unsafe to include them)", skipped),
			Hint:     "Annotate read-only tools with annotations.readOnlyHint=true to enable safe automated fuzzing.",
		})
	}

	for _, tool := range selected {
		probes := buildFuzzProbes(tool)
		for _, probe := range probes {
			reqCtx, cancel := context.WithTimeout(ctx, timeout)
			raw, rpcErr, _, err := client.Call(reqCtx, "tools/call", protocol.ToolCallParams{
				Name:      tool.Name,
				Arguments: probe.args,
			})
			cancel()

			if err != nil {
				if errors.Is(err, protocol.ErrClosed) || errors.Is(err, context.DeadlineExceeded) || !client.Alive() {
					findings = append(findings, Finding{
						RuleID:   "MCP030",
						Severity: SeverityCritical,
						Tool:     tool.Name,
						Message:  fmt.Sprintf("server crashed or hung on fuzz probe %q: %v%s", probe.label, err, stderrSuffix(client.Stderr())),
						Hint:     "Validate tool arguments defensively and return isError: true or JSON-RPC -32602 instead of crashing.",
					})
					// Server is dead or wedged; stop sending further probes.
					return findings
				}
				continue
			}

			if rpcErr != nil {
				if rpcErr.Code == -32603 && !reportedStack[tool.Name] {
					reportedStack[tool.Name] = true
					findings = append(findings, Finding{
						RuleID:   "MCP031",
						Severity: SeverityMedium,
						Tool:     tool.Name,
						Message:  fmt.Sprintf("fuzz probe %q returned internal error (-32603): %s", probe.label, rpcErr.Message),
						Hint:     "Return JSON-RPC -32602 (Invalid params) or tool result with isError: true for invalid inputs.",
					})
				} else if containsStackTrace(rpcErr.Message) && !reportedStack[tool.Name] {
					reportedStack[tool.Name] = true
					findings = append(findings, Finding{
						RuleID:   "MCP031",
						Severity: SeverityMedium,
						Tool:     tool.Name,
						Message:  fmt.Sprintf("fuzz probe %q leaked a stack trace in RPC error", probe.label),
						Hint:     "Sanitize error messages returned to MCP clients and log full traces to stderr.",
					})
				}
				continue
			}

			if len(raw) > 0 && containsStackTrace(string(raw)) && !reportedStack[tool.Name] {
				reportedStack[tool.Name] = true
				findings = append(findings, Finding{
					RuleID:   "MCP031",
					Severity: SeverityMedium,
					Tool:     tool.Name,
					Message:  fmt.Sprintf("fuzz probe %q leaked a stack trace in tool response", probe.label),
					Hint:     "Sanitize error messages returned to MCP clients and log full traces to stderr.",
				})
			}

			_ = json.Valid(raw)
		}
	}

	return findings
}

type fuzzProbe struct {
	label string
	args  map[string]any
}

func buildFuzzProbes(tool protocol.Tool) []fuzzProbe {
	probes := []fuzzProbe{
		{label: "empty-args", args: map[string]any{}},
	}

	props, _ := tool.InputSchema["properties"].(map[string]any)
	if len(props) == 0 {
		return probes
	}

	wrongTypes := map[string]any{}
	traversal := map[string]any{}
	hasTraversal := false

	for name, val := range props {
		pm, ok := val.(map[string]any)
		if !ok {
			continue
		}
		pType, _ := pm["type"].(string)
		switch pType {
		case "string":
			wrongTypes[name] = 12345
			traversal[name] = "../../etc/passwd\x00"
			hasTraversal = true
		case "number", "integer":
			wrongTypes[name] = map[string]any{"bad": true}
		case "boolean":
			wrongTypes[name] = "not-a-bool"
		case "array":
			wrongTypes[name] = "not-an-array"
		case "object":
			wrongTypes[name] = 42
		default:
			wrongTypes[name] = nil
		}
	}

	probes = append(probes, fuzzProbe{label: "wrong-types", args: wrongTypes})
	if hasTraversal {
		probes = append(probes, fuzzProbe{label: "path-traversal", args: traversal})
	}
	return probes
}

func containsStackTrace(s string) bool {
	for _, marker := range stackTraceMarkers {
		if strings.Contains(s, marker) {
			return true
		}
	}
	return false
}
