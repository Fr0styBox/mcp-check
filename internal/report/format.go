package report

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/ivaldesb/mcp-check/internal/checks"
)

// TextOptions configures human-readable report output.
type TextOptions struct {
	Lang  string // "en" (default) or "es"
	Quiet bool   // print only findings and final pass/fail result
}

type textLabels struct {
	title    string
	server   string
	transp   string
	proto    string
	tools    string
	estTok   string
	res      string
	prompts  string
	duration string
	topTools string
	tokens   string
	bytes    string
	findings string
	none     string
	toolTag  string
	hint     string
	result   string
	pass     string
	fail     string
	unknown  string
}

func labelsFor(lang string) textLabels {
	if strings.EqualFold(lang, "es") {
		return textLabels{
			title:    "Reporte mcp-check",
			server:   "servidor:",
			transp:   "transporte:",
			proto:    "protocolo:",
			tools:    "herramientas:",
			estTok:   "tokens estimados",
			res:      "recursos:",
			prompts:  "prompts:",
			duration: "duración:",
			topTools: "Herramientas con mayor costo estimado de tokens:",
			tokens:   "tokens",
			bytes:    "bytes",
			findings: "Hallazgos",
			none:     "ninguno",
			toolTag:  "herramienta",
			hint:     "sugerencia",
			result:   "Resultado",
			pass:     "APROBADO",
			fail:     "FALLIDO",
			unknown:  "(desconocido)",
		}
	}
	return textLabels{
		title:    "mcp-check report",
		server:   "server:",
		transp:   "transport:",
		proto:    "protocol:",
		tools:    "tools:",
		estTok:   "estimated tokens",
		res:      "resources:",
		prompts:  "prompts:",
		duration: "duration:",
		topTools: "Top tools by estimated token cost:",
		tokens:   "tokens",
		bytes:    "bytes",
		findings: "Findings",
		none:     "none",
		toolTag:  "tool",
		hint:     "hint",
		result:   "Result",
		pass:     "PASS",
		fail:     "FAIL",
		unknown:  "(unknown)",
	}
}

// FormatText writes a concise human-readable English report to w.
func FormatText(w io.Writer, r *checks.Report) error {
	return FormatTextWithOptions(w, r, TextOptions{Lang: "en"})
}

// FormatTextWithOptions writes a plain, screen-reader-friendly report (no ANSI color codes).
func FormatTextWithOptions(w io.Writer, r *checks.Report, opts TextOptions) error {
	l := labelsFor(opts.Lang)

	if !opts.Quiet {
		server := r.ServerName
		if server == "" {
			server = l.unknown
		}
		if r.ServerVersion != "" {
			server += " " + r.ServerVersion
		}

		if _, err := fmt.Fprintf(w, "%s\n", l.title); err != nil {
			return err
		}
		fmt.Fprintf(w, "  %-14s %s\n", l.server, server)
		if r.Transport != "" {
			if r.Target != "" {
				fmt.Fprintf(w, "  %-14s %s (%s)\n", l.transp, r.Transport, r.Target)
			} else {
				fmt.Fprintf(w, "  %-14s %s\n", l.transp, r.Transport)
			}
		}
		if r.ProtocolVersion != "" {
			fmt.Fprintf(w, "  %-14s %s\n", l.proto, r.ProtocolVersion)
		}
		fmt.Fprintf(w, "  %-14s %d (~%d %s)\n", l.tools, r.ToolCount, r.TotalTokens, l.estTok)
		if r.ResourceCount > 0 {
			fmt.Fprintf(w, "  %-14s %d\n", l.res, r.ResourceCount)
		}
		if r.PromptCount > 0 {
			fmt.Fprintf(w, "  %-14s %d\n", l.prompts, r.PromptCount)
		}
		fmt.Fprintf(w, "  %-14s %dms\n", l.duration, r.DurationMs)

		if len(r.ToolTokens) > 0 {
			limit := len(r.ToolTokens)
			if limit > 5 {
				limit = 5
			}
			fmt.Fprintf(w, "\n%s\n", l.topTools)
			for _, t := range r.ToolTokens[:limit] {
				fmt.Fprintf(w, "  - %-28s ~%d %s (%d %s)\n", t.Name, t.Tokens, l.tokens, t.Chars, l.bytes)
			}
		}
		fmt.Fprintln(w)
	}

	if len(r.Findings) > 0 {
		fmt.Fprintf(w, "%s (%d):\n", l.findings, len(r.Findings))
		for _, f := range r.Findings {
			sev := strings.ToUpper(string(f.Severity))
			toolPart := ""
			if f.Tool != "" {
				toolPart = fmt.Sprintf(" [%s: %s]", l.toolTag, f.Tool)
			}
			fmt.Fprintf(w, "  [%-8s] %s%s: %s\n", sev, f.RuleID, toolPart, f.Message)
			if f.Hint != "" {
				fmt.Fprintf(w, "             %s: %s\n", l.hint, f.Hint)
			}
		}
	} else {
		fmt.Fprintf(w, "%s: %s\n", l.findings, l.none)
	}

	status := l.pass
	if !r.Passed {
		status = l.fail
	}
	_, err := fmt.Fprintf(w, "\n%s: %s\n", l.result, status)
	return err
}

// FormatJSON writes the report as indented JSON.
func FormatJSON(w io.Writer, r *checks.Report) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(r)
}

type sarifLog struct {
	Version string     `json:"version"`
	Schema  string     `json:"$schema"`
	Runs    []sarifRun `json:"runs"`
}

type sarifRun struct {
	Tool    sarifTool     `json:"tool"`
	Results []sarifResult `json:"results"`
}

type sarifTool struct {
	Driver sarifDriver `json:"driver"`
}

type sarifDriver struct {
	Name    string      `json:"name"`
	Version string      `json:"version"`
	Rules   []sarifRule `json:"rules"`
}

type sarifRule struct {
	ID               string       `json:"id"`
	ShortDescription sarifMessage `json:"shortDescription"`
}

type sarifResult struct {
	RuleID  string       `json:"ruleId"`
	Level   string       `json:"level"`
	Message sarifMessage `json:"message"`
}

type sarifMessage struct {
	Text string `json:"text"`
}

func sarifLevel(s checks.Severity) string {
	switch s {
	case checks.SeverityCritical, checks.SeverityHigh:
		return "error"
	case checks.SeverityMedium:
		return "warning"
	default:
		return "note"
	}
}

// FormatSARIF writes a valid SARIF 2.1.0 report suitable for GitHub Actions upload.
func FormatSARIF(w io.Writer, r *checks.Report) error {
	seenRules := make(map[string]bool)
	rules := make([]sarifRule, 0)
	results := make([]sarifResult, 0, len(r.Findings))

	for _, f := range r.Findings {
		if !seenRules[f.RuleID] {
			seenRules[f.RuleID] = true
			rules = append(rules, sarifRule{
				ID:               f.RuleID,
				ShortDescription: sarifMessage{Text: f.RuleID},
			})
		}
		text := f.Message
		if f.Tool != "" {
			text = fmt.Sprintf("[%s] %s", f.Tool, text)
		}
		if f.Hint != "" {
			text += " (" + f.Hint + ")"
		}
		results = append(results, sarifResult{
			RuleID:  f.RuleID,
			Level:   sarifLevel(f.Severity),
			Message: sarifMessage{Text: text},
		})
	}

	log := sarifLog{
		Version: "2.1.0",
		Schema:  "https://json.schemastore.org/sarif-2.1.0.json",
		Runs: []sarifRun{{
			Tool: sarifTool{
				Driver: sarifDriver{
					Name:    "mcp-check",
					Version: "0.3.0",
					Rules:   rules,
				},
			},
			Results: results,
		}},
	}

	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(log)
}
