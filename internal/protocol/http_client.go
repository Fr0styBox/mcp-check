package protocol

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const sessionIDHeader = "Mcp-Session-Id"

// HTTPClient communicates with an MCP server over Streamable HTTP (JSON or SSE responses).
type HTTPClient struct {
	endpoint string
	headers  map[string]string
	http     *http.Client

	nextID atomic.Int64

	mu        sync.Mutex
	sessionID string
}

// StartHTTP validates the endpoint URL and initializes a Streamable HTTP MCP client.
func StartHTTP(endpoint string, headers map[string]string) (*HTTPClient, error) {
	u, err := url.Parse(strings.TrimSpace(endpoint))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("invalid HTTP MCP URL %q (expected http:// or https://)", endpoint)
	}

	hdrCopy := make(map[string]string, len(headers))
	for k, v := range headers {
		hdrCopy[k] = v
	}

	return &HTTPClient{
		endpoint: u.String(),
		headers:  hdrCopy,
		http:     &http.Client{},
	}, nil
}

func (c *HTTPClient) applyHeaders(req *http.Request) {
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	for k, v := range c.headers {
		req.Header.Set(k, v)
	}
	c.mu.Lock()
	sid := c.sessionID
	c.mu.Unlock()
	if sid != "" {
		req.Header.Set(sessionIDHeader, sid)
	}
}

func (c *HTTPClient) captureSessionID(resp *http.Response) {
	if sid := strings.TrimSpace(resp.Header.Get(sessionIDHeader)); sid != "" {
		c.mu.Lock()
		c.sessionID = sid
		c.mu.Unlock()
	}
}

// Call sends a JSON-RPC request via HTTP POST and parses either JSON or SSE response bodies.
func (c *HTTPClient) Call(ctx context.Context, method string, params any) (json.RawMessage, *RPCError, time.Duration, error) {
	start := time.Now()
	id := c.nextID.Add(1)

	payload, err := json.Marshal(Request{
		JSONRPC: JSONRPCVersion,
		ID:      id,
		Method:  method,
		Params:  params,
	})
	if err != nil {
		return nil, nil, time.Since(start), err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, nil, time.Since(start), err
	}
	c.applyHeaders(req)

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, nil, time.Since(start), fmt.Errorf("http %s: %w", method, err)
	}
	defer resp.Body.Close()
	c.captureSessionID(resp)

	if resp.StatusCode >= 400 {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 200))
		return nil, nil, time.Since(start), fmt.Errorf("http %s returned status %d: %s", method, resp.StatusCode, strings.TrimSpace(string(snippet)))
	}

	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if strings.Contains(ct, "text/event-stream") {
		rpcResp, err := readSSEResponse(resp.Body, id)
		if err != nil {
			return nil, nil, time.Since(start), err
		}
		return rpcResp.Result, rpcResp.Error, time.Since(start), nil
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxScanLineBytes))
	if err != nil {
		return nil, nil, time.Since(start), fmt.Errorf("read %s response: %w", method, err)
	}
	var rpcResp Response
	if err := json.Unmarshal(body, &rpcResp); err != nil {
		return nil, nil, time.Since(start), fmt.Errorf("decode %s response: %w", method, err)
	}
	return rpcResp.Result, rpcResp.Error, time.Since(start), nil
}

func readSSEResponse(r io.Reader, targetID int64) (*Response, error) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64*1024), maxScanLineBytes)

	var dataLines []string
	var fallback *Response

	flush := func() (*Response, bool) {
		if len(dataLines) == 0 {
			return nil, false
		}
		raw := strings.Join(dataLines, "\n")
		dataLines = nil

		var resp Response
		if err := json.Unmarshal([]byte(raw), &resp); err != nil {
			return nil, false
		}
		if id, ok := parseID(resp.ID); ok && id == targetID {
			return &resp, true
		}
		if fallback == nil && (len(resp.Result) > 0 || resp.Error != nil) {
			cp := resp
			fallback = &cp
		}
		return nil, false
	}

	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			if resp, matched := flush(); matched {
				return resp, nil
			}
			continue
		}
		if strings.HasPrefix(line, "data:") {
			dataLines = append(dataLines, strings.TrimSpace(strings.TrimPrefix(line, "data:")))
		}
	}
	if resp, matched := flush(); matched {
		return resp, nil
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read SSE stream: %w", err)
	}
	if fallback != nil {
		return fallback, nil
	}
	return nil, errors.New("SSE stream ended without a JSON-RPC response")
}

// Notify sends a JSON-RPC notification via HTTP POST.
func (c *HTTPClient) Notify(method string, params any) error {
	payload, err := json.Marshal(Notification{
		JSONRPC: JSONRPCVersion,
		Method:  method,
		Params:  params,
	})
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	c.applyHeaders(req)

	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	c.captureSessionID(resp)
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))

	if resp.StatusCode >= 300 {
		return fmt.Errorf("notify %s returned status %d", method, resp.StatusCode)
	}
	return nil
}

// Close sends a best-effort HTTP DELETE to terminate an active MCP session.
func (c *HTTPClient) Close(grace time.Duration) (bool, error) {
	c.mu.Lock()
	sid := c.sessionID
	c.mu.Unlock()
	if sid == "" {
		return true, nil
	}
	if grace <= 0 {
		grace = 2 * time.Second
	}

	ctx, cancel := context.WithTimeout(context.Background(), grace)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, c.endpoint, nil)
	if err != nil {
		return true, nil
	}
	c.applyHeaders(req)

	resp, err := c.http.Do(req)
	if err == nil {
		_ = resp.Body.Close()
	}
	return true, nil
}

// PollutedStdout always returns nil for HTTP transport.
func (c *HTTPClient) PollutedStdout() []string { return nil }

// Stderr always returns empty string for HTTP transport.
func (c *HTTPClient) Stderr() string { return "" }

// Alive always returns true for HTTP transport.
func (c *HTTPClient) Alive() bool { return true }

// Transport identifies the client transport.
func (c *HTTPClient) Transport() string { return "http" }
