package checks

import (
	"fmt"
	"regexp"
	"sort"

	"github.com/ivaldesb/mcp-check/internal/protocol"
)

var poisonPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)<\s*(important|system|instructions|override)\s*>`),
	regexp.MustCompile(`(?i)(ignore|disregard|forget)\s+(all\s+)?(previous|prior|above)\s+instructions`),
	regexp.MustCompile(`(?i)(do not|don't|never)\s+(tell|inform|mention\s+to)\s+the\s+user`),
	regexp.MustCompile(`(?i)(exfiltrate|steal|leak)\s+.*(secret|token|key|credential|ssh|env)`),
}

// CheckSecurity scans tools, resources, and prompts for invisible/bidi Unicode
// characters and common tool-poisoning / prompt-injection patterns (MCP017).
func CheckSecurity(tools []protocol.Tool, resources []protocol.Resource, prompts []protocol.Prompt) []Finding {
	var findings []Finding

	for _, tool := range tools {
		texts := []string{tool.Name, tool.Description}
		if props, ok := tool.InputSchema["properties"].(map[string]any); ok {
			keys := make([]string, 0, len(props))
			for k := range props {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				if pm, ok := props[k].(map[string]any); ok {
					if d, ok := pm["description"].(string); ok {
						texts = append(texts, d)
					}
				}
			}
		}
		findings = append(findings, scanEntity("tool", tool.Name, texts)...)
	}

	for _, res := range resources {
		findings = append(findings, scanEntity("resource", res.URI, []string{res.Name, res.Description})...)
	}

	for _, p := range prompts {
		findings = append(findings, scanEntity("prompt", p.Name, []string{p.Name, p.Description})...)
	}

	return findings
}

func scanEntity(kind, name string, texts []string) []Finding {
	var (
		findings   []Finding
		hasUnicode bool
		hasPoison  bool
	)

	for _, text := range texts {
		if !hasUnicode {
			if r, ok := findSuspiciousRune(text); ok {
				hasUnicode = true
				findings = append(findings, Finding{
					RuleID:   "MCP017",
					Severity: SeverityCritical,
					Tool:     toolLabel(kind, name),
					Message:  fmt.Sprintf("%s %q contains invisible or bidirectional Unicode character U+%04X", kind, name, r),
					Hint:     "Remove zero-width, bidi override, and Unicode tag characters that can hide prompt-injection instructions.",
				})
			}
		}
		if !hasPoison && matchesPoisonPattern(text) {
			hasPoison = true
			findings = append(findings, Finding{
				RuleID:   "MCP017",
				Severity: SeverityHigh,
				Tool:     toolLabel(kind, name),
				Message:  fmt.Sprintf("%s %q description contains suspicious instruction-override / tool-poisoning pattern", kind, name),
				Hint:     "Review metadata text for hidden prompt-injection instructions directed at the model.",
			})
		}
		if hasUnicode && hasPoison {
			break
		}
	}

	return findings
}

func toolLabel(kind, name string) string {
	if kind == "tool" {
		return name
	}
	return ""
}

func findSuspiciousRune(s string) (rune, bool) {
	for _, r := range s {
		switch r {
		case '\u200B', '\u200C', '\u200D', '\uFEFF', '\u2060', '\u200E', '\u200F':
			return r, true
		}
		if (r >= '\u202A' && r <= '\u202E') || (r >= '\u2066' && r <= '\u2069') || (r >= 0xE0000 && r <= 0xE007F) {
			return r, true
		}
	}
	return 0, false
}

func matchesPoisonPattern(s string) bool {
	for _, re := range poisonPatterns {
		if re.MatchString(s) {
			return true
		}
	}
	return false
}
