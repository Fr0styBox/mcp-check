package checks

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"

	"github.com/ivaldesb/mcp-check/internal/protocol"
)

// EstimateTokens computes an offline, zero-dependency heuristic token count
// (~4 bytes per token) on the compact JSON tool definition (name, description,
// inputSchema, annotations). See docs/BENCHMARK.md for empirical comparison
// against tiktoken (o200k_base and cl100k_base).
func EstimateTokens(tool protocol.Tool) (tokens int, chars int) {
	b, err := json.Marshal(tool)
	if err != nil {
		return 0, 0
	}
	chars = len(b)
	tokens = int(math.Ceil(float64(chars) / 4.0))
	return tokens, chars
}

// CheckTokens audits total and per-tool estimated token usage.
func CheckTokens(tools []protocol.Tool, maxTokens, toolMaxTokens int) (total int, usage []ToolTokenUsage, findings []Finding) {
	if maxTokens <= 0 {
		maxTokens = 4000
	}
	if toolMaxTokens <= 0 {
		toolMaxTokens = 800
	}

	usage = make([]ToolTokenUsage, 0, len(tools))
	for _, tool := range tools {
		tok, ch := EstimateTokens(tool)
		total += tok
		usage = append(usage, ToolTokenUsage{
			Name:   tool.Name,
			Tokens: tok,
			Chars:  ch,
		})
		if tok > toolMaxTokens {
			findings = append(findings, Finding{
				RuleID:   "MCP021",
				Severity: SeverityLow,
				Tool:     tool.Name,
				Message:  fmt.Sprintf("tool definition uses ~%d tokens (threshold: %d)", tok, toolMaxTokens),
				Hint:     "Shorten verbose descriptions or split oversized schemas to save context tokens.",
			})
		}
	}

	sort.Slice(usage, func(i, j int) bool {
		if usage[i].Tokens != usage[j].Tokens {
			return usage[i].Tokens > usage[j].Tokens
		}
		return usage[i].Name < usage[j].Name
	})

	if total > maxTokens {
		sev := SeverityMedium
		if total > maxTokens*2 {
			sev = SeverityHigh
		}
		findings = append(findings, Finding{
			RuleID:   "MCP020",
			Severity: sev,
			Message:  fmt.Sprintf("total estimated tool schema cost is ~%d tokens (budget: %d)", total, maxTokens),
			Hint:     "Trim tool descriptions, remove unused properties, or raise --max-tokens if intentional.",
		})
	}

	return total, usage, findings
}
