package checks

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/ivaldesb/mcp-check/internal/protocol"
)

func checkResourcesList(ctx context.Context, client protocol.Client, timeout time.Duration) ([]protocol.Resource, []Finding) {
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	raw, rpcErr, _, err := client.Call(reqCtx, "resources/list", map[string]any{})
	if err != nil {
		return nil, []Finding{{
			RuleID:   "MCP005",
			Severity: SeverityHigh,
			Message:  fmt.Sprintf("resources/list request failed: %v", err),
			Hint:     "Ensure servers advertising resources capability respond to resources/list.",
		}}
	}
	if rpcErr != nil {
		return nil, []Finding{{
			RuleID:   "MCP005",
			Severity: SeverityHigh,
			Message:  fmt.Sprintf("resources/list returned RPC error %d: %s", rpcErr.Code, rpcErr.Message),
			Hint:     "Implement resources/list returning {\"resources\": [...]}.",
		}}
	}

	var res protocol.ResourcesListResult
	if err := json.Unmarshal(raw, &res); err != nil || res.Resources == nil {
		return nil, []Finding{{
			RuleID:   "MCP005",
			Severity: SeverityHigh,
			Message:  "resources/list returned malformed payload (expected {\"resources\": [...]})",
			Hint:     "Return an empty array [] instead of null when no resources are registered.",
		}}
	}

	var findings []Finding
	seen := make(map[string]bool, len(res.Resources))
	for _, r := range res.Resources {
		uri := strings.TrimSpace(r.URI)
		name := strings.TrimSpace(r.Name)
		if uri == "" {
			findings = append(findings, Finding{
				RuleID:   "MCP014",
				Severity: SeverityHigh,
				Message:  fmt.Sprintf("resource %q is missing a required uri", name),
				Hint:     "Every resource entry must include a unique non-empty uri.",
			})
		} else if seen[uri] {
			findings = append(findings, Finding{
				RuleID:   "MCP014",
				Severity: SeverityHigh,
				Message:  fmt.Sprintf("duplicate resource uri %q", uri),
				Hint:     "Ensure every resource returned by resources/list has a unique uri.",
			})
		} else {
			seen[uri] = true
		}

		if name == "" {
			findings = append(findings, Finding{
				RuleID:   "MCP014",
				Severity: SeverityHigh,
				Message:  fmt.Sprintf("resource %q is missing a required name", uri),
				Hint:     "Provide a human-readable name for every resource.",
			})
		}

		if strings.TrimSpace(r.Description) == "" {
			findings = append(findings, Finding{
				RuleID:   "MCP012",
				Severity: SeverityLow,
				Message:  fmt.Sprintf("resource %q is missing a description", uri),
				Hint:     "Add a description so models know when to read this resource.",
			})
		}
	}

	return res.Resources, findings
}

func checkPromptsList(ctx context.Context, client protocol.Client, timeout time.Duration) ([]protocol.Prompt, []Finding) {
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	raw, rpcErr, _, err := client.Call(reqCtx, "prompts/list", map[string]any{})
	if err != nil {
		return nil, []Finding{{
			RuleID:   "MCP006",
			Severity: SeverityHigh,
			Message:  fmt.Sprintf("prompts/list request failed: %v", err),
			Hint:     "Ensure servers advertising prompts capability respond to prompts/list.",
		}}
	}
	if rpcErr != nil {
		return nil, []Finding{{
			RuleID:   "MCP006",
			Severity: SeverityHigh,
			Message:  fmt.Sprintf("prompts/list returned RPC error %d: %s", rpcErr.Code, rpcErr.Message),
			Hint:     "Implement prompts/list returning {\"prompts\": [...]}.",
		}}
	}

	var res protocol.PromptsListResult
	if err := json.Unmarshal(raw, &res); err != nil || res.Prompts == nil {
		return nil, []Finding{{
			RuleID:   "MCP006",
			Severity: SeverityHigh,
			Message:  "prompts/list returned malformed payload (expected {\"prompts\": [...]})",
			Hint:     "Return an empty array [] instead of null when no prompts are registered.",
		}}
	}

	var findings []Finding
	seen := make(map[string]bool, len(res.Prompts))
	for _, p := range res.Prompts {
		name := strings.TrimSpace(p.Name)
		if name == "" {
			findings = append(findings, Finding{
				RuleID:   "MCP015",
				Severity: SeverityHigh,
				Message:  "prompt entry is missing a required name",
				Hint:     "Every prompt returned by prompts/list must include a unique non-empty name.",
			})
		} else if seen[name] {
			findings = append(findings, Finding{
				RuleID:   "MCP015",
				Severity: SeverityHigh,
				Message:  fmt.Sprintf("duplicate prompt name %q", name),
				Hint:     "Ensure every prompt returned by prompts/list has a unique name.",
			})
		} else {
			seen[name] = true
		}

		for _, arg := range p.Arguments {
			if strings.TrimSpace(arg.Name) == "" {
				findings = append(findings, Finding{
					RuleID:   "MCP015",
					Severity: SeverityHigh,
					Message:  fmt.Sprintf("prompt %q contains an argument missing a name", name),
					Hint:     "Set a non-empty name for every prompt argument.",
				})
			}
		}

		if strings.TrimSpace(p.Description) == "" {
			findings = append(findings, Finding{
				RuleID:   "MCP012",
				Severity: SeverityLow,
				Message:  fmt.Sprintf("prompt %q is missing a description", name),
				Hint:     "Add a description explaining what this prompt template does.",
			})
		}
	}

	return res.Prompts, findings
}
