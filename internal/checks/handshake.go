package checks

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/ivaldesb/mcp-check/internal/protocol"
)

func stderrSuffix(raw string) string {
	lines := strings.Split(raw, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			continue
		}
		if len(line) > 200 {
			line = line[:200] + "..."
		}
		return fmt.Sprintf(" (stderr: %s)", line)
	}
	return ""
}

func checkInitialize(ctx context.Context, client protocol.Client, timeout time.Duration, protoVersion string) (*protocol.InitializeResult, []Finding) {
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	if protoVersion == "" {
		if client.Transport() == "http" {
			protoVersion = protocol.DefaultHTTPProtocolVersion
		} else {
			protoVersion = protocol.DefaultProtocolVersion
		}
	}

	params := protocol.InitializeParams{
		ProtocolVersion: protoVersion,
		Capabilities:    map[string]any{},
		ClientInfo: protocol.ClientInfo{
			Name:    "mcp-check",
			Version: "0.4.0",
		},
	}

	raw, rpcErr, _, err := client.Call(reqCtx, "initialize", params)
	if err != nil {
		return nil, []Finding{{
			RuleID:   "MCP001",
			Severity: SeverityCritical,
			Message:  fmt.Sprintf("initialize request failed: %v%s", err, stderrSuffix(client.Stderr())),
			Hint:     fmt.Sprintf("Ensure the server speaks JSON-RPC 2.0 over %s and responds to initialize before timing out.", client.Transport()),
		}}
	}
	if rpcErr != nil {
		return nil, []Finding{{
			RuleID:   "MCP001",
			Severity: SeverityCritical,
			Message:  fmt.Sprintf("initialize returned RPC error %d: %s", rpcErr.Code, rpcErr.Message),
			Hint:     fmt.Sprintf("Verify the server supports MCP protocolVersion %s (or override with --protocol-version).", protoVersion),
		}}
	}

	var res protocol.InitializeResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, []Finding{{
			RuleID:   "MCP001",
			Severity: SeverityCritical,
			Message:  fmt.Sprintf("initialize returned malformed result: %v", err),
			Hint:     "Return an object with protocolVersion, capabilities, and serverInfo.",
		}}
	}

	var findings []Finding
	if res.ProtocolVersion == "" || res.ServerInfo.Name == "" {
		findings = append(findings, Finding{
			RuleID:   "MCP001",
			Severity: SeverityCritical,
			Message:  "initialize response omitted required protocolVersion or serverInfo.name",
			Hint:     "Include both protocolVersion and serverInfo.{name,version} in the initialize result.",
		})
	}
	return &res, findings
}

func checkToolsList(ctx context.Context, client protocol.Client, timeout time.Duration) ([]protocol.Tool, []Finding) {
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	raw, rpcErr, _, err := client.Call(reqCtx, "tools/list", map[string]any{})
	if err != nil {
		return nil, []Finding{{
			RuleID:   "MCP004",
			Severity: SeverityCritical,
			Message:  fmt.Sprintf("tools/list request failed: %v%s", err, stderrSuffix(client.Stderr())),
			Hint:     "Ensure the server responds to tools/list with a JSON object containing a tools array.",
		}}
	}
	if rpcErr != nil {
		return nil, []Finding{{
			RuleID:   "MCP004",
			Severity: SeverityCritical,
			Message:  fmt.Sprintf("tools/list returned RPC error %d: %s", rpcErr.Code, rpcErr.Message),
			Hint:     "Implement the tools/list handler and return {\"tools\": [...]}.",
		}}
	}

	var res protocol.ToolsListResult
	if err := json.Unmarshal(raw, &res); err != nil || res.Tools == nil {
		return nil, []Finding{{
			RuleID:   "MCP004",
			Severity: SeverityCritical,
			Message:  "tools/list returned malformed payload (expected {\"tools\": [...]})",
			Hint:     "Return an empty array [] instead of null when no tools are registered.",
		}}
	}
	return res.Tools, nil
}

func checkPollutedStdout(lines []string) []Finding {
	if len(lines) == 0 {
		return nil
	}
	sample := lines[0]
	if len(sample) > 120 {
		sample = sample[:120] + "..."
	}
	return []Finding{{
		RuleID:   "MCP002",
		Severity: SeverityHigh,
		Message:  fmt.Sprintf("detected %d non-JSON line(s) on stdout (sample: %q)", len(lines), sample),
		Hint:     "Write all logs and debug banners to stderr; stdout must contain only JSON-RPC messages.",
	}}
}

func checkCleanExit(clean bool) []Finding {
	if clean {
		return nil
	}
	return []Finding{{
		RuleID:   "MCP003",
		Severity: SeverityMedium,
		Message:  "server did not exit within 2s after stdin closed and had to be killed",
		Hint:     "Handle EOF on stdin by flushing pending work and exiting cleanly to prevent orphan processes.",
	}}
}
