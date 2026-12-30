package protocol

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

func TestHTTPClientJSONAndSession(t *testing.T) {
	var mu sync.Mutex
	var gotAuth, gotSession, gotDeleteSession string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()

		if r.Method == http.MethodDelete {
			gotDeleteSession = r.Header.Get(sessionIDHeader)
			w.WriteHeader(http.StatusNoContent)
			return
		}

		gotAuth = r.Header.Get("Authorization")
		gotSession = r.Header.Get(sessionIDHeader)

		var req Request
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if req.Method == "notifications/initialized" {
			w.WriteHeader(http.StatusAccepted)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.Header().Set(sessionIDHeader, "sess-123")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"jsonrpc": "2.0",
			"id":      req.ID,
			"result":  map[string]any{"ok": true},
		})
	}))
	defer srv.Close()

	c, err := StartHTTP(srv.URL, map[string]string{"Authorization": "Bearer tok"})
	if err != nil {
		t.Fatalf("StartHTTP failed: %v", err)
	}
	if _, rpcErr, _, err := c.Call(context.Background(), "initialize", map[string]any{}); err != nil || rpcErr != nil {
		t.Fatalf("Call failed: err=%v rpcErr=%v", err, rpcErr)
	}
	if err := c.Notify("notifications/initialized", map[string]any{}); err != nil {
		t.Fatalf("Notify failed: %v", err)
	}
	clean, err := c.Close(time.Second)
	if !clean || err != nil {
		t.Fatalf("Close failed: clean=%v err=%v", clean, err)
	}

	mu.Lock()
	defer mu.Unlock()
	if gotAuth != "Bearer tok" {
		t.Errorf("expected Authorization header, got %q", gotAuth)
	}
	if gotSession != "sess-123" {
		t.Errorf("expected session id propagated on notify, got %q", gotSession)
	}
	if gotDeleteSession != "sess-123" {
		t.Errorf("expected DELETE with session id, got %q", gotDeleteSession)
	}
}

func TestHTTPClientSSE(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req Request
		_ = json.NewDecoder(r.Body).Decode(&req)

		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "event: message\n")
		fmt.Fprintf(w, "data: {\"jsonrpc\":\"2.0\",\"id\":%d,\"result\":{\"tools\":[]}}\n\n", req.ID)
	}))
	defer srv.Close()

	c, err := StartHTTP(srv.URL, nil)
	if err != nil {
		t.Fatalf("StartHTTP failed: %v", err)
	}
	raw, rpcErr, _, err := c.Call(context.Background(), "tools/list", map[string]any{})
	if err != nil || rpcErr != nil {
		t.Fatalf("SSE Call failed: err=%v rpcErr=%v", err, rpcErr)
	}
	if string(raw) != `{"tools":[]}` {
		t.Errorf("unexpected SSE result: %s", string(raw))
	}
}
