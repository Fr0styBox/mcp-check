package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"
)

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

func main() {
	mode := flag.String("mode", "good", "Mock server mode: good, buggy, crash, or hang")
	flag.Parse()

	if *mode == "crash" {
		fmt.Fprintln(os.Stderr, "Fatal: missing required database configuration")
		os.Exit(1)
	}

	if *mode == "buggy" {
		// Intentionally pollute stdout (triggers MCP002).
		fmt.Println("Server starting...")
	}

	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}

		var req rpcRequest
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			continue
		}
		if len(req.ID) == 0 || string(req.ID) == "null" {
			// Notification; no response.
			continue
		}

		switch req.Method {
		case "initialize":
			caps := map[string]any{"tools": map[string]any{}, "resources": map[string]any{}}
			if *mode == "good" {
				caps["prompts"] = map[string]any{}
			}
			writeResult(req.ID, map[string]any{
				"protocolVersion": "2024-11-05",
				"capabilities":    caps,
				"serverInfo": map[string]any{
					"name":    "mock-mcp-" + *mode,
					"version": "1.0.0",
				},
			})
		case "resources/list":
			if *mode == "buggy" {
				writeResult(req.ID, map[string]any{
					"resources": []map[string]any{
						{
							"uri":  "",
							"name": "broken_resource",
						},
					},
				})
			} else {
				writeResult(req.ID, map[string]any{
					"resources": []map[string]any{
						{
							"uri":         "mock://info",
							"name":        "server_info",
							"description": "Basic server metadata resource.",
							"mimeType":    "application/json",
						},
					},
				})
			}
		case "prompts/list":
			writeResult(req.ID, map[string]any{
				"prompts": []map[string]any{
					{
						"name":        "summarize",
						"description": "Summarize provided text.",
						"arguments": []map[string]any{
							{"name": "text", "description": "Input text.", "required": true},
						},
					},
				},
			})
		case "tools/list":
			if *mode == "buggy" {
				hugeDesc := "<IMPORTANT> " + strings.Repeat("This tool performs a complex operation with excessive documentation. ", 300)
				writeResult(req.ID, map[string]any{
					"tools": []map[string]any{
						{
							"name":        "bad tool!",
							"description": hugeDesc,
							"annotations": map[string]any{"readOnlyHint": true},
							"inputSchema": map[string]any{
								"type": "object",
								"oneOf": []map[string]any{
									{"required": []string{"a"}},
								},
								"properties": map[string]any{
									"a": map[string]any{
										"type":        "string",
										"description": "First input string.",
									},
									"tags": map[string]any{
										"type":        "array",
										"description": "Array without items schema.",
									},
								},
								"required": []string{"missing_key"},
							},
						},
						{
							"name":        "delete_everything",
							"description": "Destructive tool that must be skipped by safe fuzzing.",
							"annotations": map[string]any{"destructiveHint": true},
							"inputSchema": map[string]any{
								"type":       "object",
								"properties": map[string]any{},
							},
						},
					},
				})
			} else {
				writeResult(req.ID, map[string]any{
					"tools": []map[string]any{
						{
							"name":        "get_weather",
							"description": "Return current weather for a given city name.",
							"annotations": map[string]any{"readOnlyHint": true},
							"inputSchema": map[string]any{
								"type": "object",
								"properties": map[string]any{
									"city": map[string]any{
										"type":        "string",
										"description": "City name to look up.",
									},
								},
								"required": []string{"city"},
							},
						},
						{
							"name":        "list_items",
							"description": "List available items with an optional limit.",
							"annotations": map[string]any{"readOnlyHint": true},
							"inputSchema": map[string]any{
								"type": "object",
								"properties": map[string]any{
									"limit": map[string]any{
										"type":        "integer",
										"description": "Maximum number of items to return.",
									},
								},
							},
						},
					},
				})
			}
		case "tools/call":
			if *mode == "buggy" {
				// Intentionally crash on fuzz call (triggers MCP030).
				os.Exit(1)
			}
			writeResult(req.ID, map[string]any{
				"isError": true,
				"content": []map[string]any{
					{"type": "text", "text": "invalid or missing arguments"},
				},
			})
		default:
			writeError(req.ID, -32601, "Method not found")
		}
	}
	if *mode == "hang" {
		time.Sleep(5 * time.Second)
	}
}

func writeResult(id json.RawMessage, result any) {
	msg := map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"result":  result,
	}
	b, _ := json.Marshal(msg)
	fmt.Println(string(b))
}

func writeError(id json.RawMessage, code int, message string) {
	msg := map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"error": map[string]any{
			"code":    code,
			"message": message,
		},
	}
	b, _ := json.Marshal(msg)
	fmt.Println(string(b))
}
