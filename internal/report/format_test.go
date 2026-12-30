package report

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/ivaldesb/mcp-check/internal/checks"
)

func TestFormatJSONAndSARIF(t *testing.T) {
	rep := &checks.Report{
		ServerName:      "demo",
		ServerVersion:   "1.0.0",
		ProtocolVersion: "2024-11-05",
		Command:         []string{"demo"},
		ToolCount:       1,
		TotalTokens:     120,
		Findings: []checks.Finding{
			{RuleID: "MCP002", Severity: checks.SeverityHigh, Message: "polluted stdout", Hint: "use stderr"},
			{RuleID: "MCP012", Severity: checks.SeverityLow, Tool: "foo", Message: "short desc"},
		},
		Passed: false,
	}

	var jsonBuf bytes.Buffer
	if err := FormatJSON(&jsonBuf, rep); err != nil {
		t.Fatalf("FormatJSON failed: %v", err)
	}
	if !json.Valid(jsonBuf.Bytes()) {
		t.Fatalf("FormatJSON produced invalid JSON: %s", jsonBuf.String())
	}

	var sarifBuf bytes.Buffer
	if err := FormatSARIF(&sarifBuf, rep); err != nil {
		t.Fatalf("FormatSARIF failed: %v", err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(sarifBuf.Bytes(), &parsed); err != nil {
		t.Fatalf("FormatSARIF produced invalid JSON: %v", err)
	}
	if parsed["version"] != "2.1.0" {
		t.Errorf("expected SARIF version 2.1.0, got %v", parsed["version"])
	}
	runs, ok := parsed["runs"].([]any)
	if !ok || len(runs) != 1 {
		t.Fatalf("expected 1 SARIF run, got %v", parsed["runs"])
	}
}

func TestFormatTextAccessibilityAndI18n(t *testing.T) {
	rep := &checks.Report{
		Transport:       "stdio",
		ServerName:      "demo",
		ServerVersion:   "1.0.0",
		ProtocolVersion: "2024-11-05",
		ToolCount:       2,
		ResourceCount:   1,
		TotalTokens:     120,
		Findings: []checks.Finding{
			{RuleID: "MCP012", Severity: checks.SeverityLow, Tool: "foo", Message: "short desc", Hint: "add desc"},
		},
		Passed: true,
	}

	var enBuf bytes.Buffer
	if err := FormatTextWithOptions(&enBuf, rep, TextOptions{Lang: "en"}); err != nil {
		t.Fatalf("FormatTextWithOptions(en) failed: %v", err)
	}
	en := enBuf.String()
	if strings.Contains(en, "\x1b") {
		t.Errorf("expected ANSI-free output, got escape codes")
	}
	if !strings.Contains(en, "resources:     1") {
		t.Errorf("expected aligned resources line, got:\n%s", en)
	}
	if !strings.Contains(en, "Result: PASS") {
		t.Errorf("expected English pass line, got:\n%s", en)
	}

	var esBuf bytes.Buffer
	if err := FormatTextWithOptions(&esBuf, rep, TextOptions{Lang: "es"}); err != nil {
		t.Fatalf("FormatTextWithOptions(es) failed: %v", err)
	}
	es := esBuf.String()
	if !strings.Contains(es, "Reporte mcp-check") || !strings.Contains(es, "Resultado: APROBADO") {
		t.Errorf("expected Spanish labels, got:\n%s", es)
	}

	var qBuf bytes.Buffer
	if err := FormatTextWithOptions(&qBuf, rep, TextOptions{Lang: "es", Quiet: true}); err != nil {
		t.Fatalf("FormatTextWithOptions(quiet) failed: %v", err)
	}
	q := qBuf.String()
	if strings.Contains(q, "Reporte mcp-check") || !strings.Contains(q, "Hallazgos (1):") {
		t.Errorf("expected compact quiet output without header, got:\n%s", q)
	}
}
