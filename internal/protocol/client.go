package protocol

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	maxScanLineBytes = 4 * 1024 * 1024 // 4 MB
	maxStderrBytes   = 64 * 1024       // 64 KB
	maxPollutedLines = 50
)

// ErrClosed is returned when the server closed stdout or the client was closed.
var ErrClosed = errors.New("stdio client closed")

// StdioClient communicates with an MCP server over stdin/stdout JSON-RPC 2.0.
type StdioClient struct {
	cmd   *exec.Cmd
	stdin io.WriteCloser

	nextID atomic.Int64

	writeMu sync.Mutex

	mu       sync.Mutex
	pending  map[int64]chan Response
	polluted []string
	closed   bool

	stderrBuf *boundedBuffer

	readerDone chan struct{}
	waitDone   chan struct{}
	waitErr    error
	alive      atomic.Bool
}

type boundedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
	max int
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	rem := b.max - b.buf.Len()
	if rem > 0 {
		if len(p) <= rem {
			b.buf.Write(p)
		} else {
			b.buf.Write(p[:rem])
		}
	}
	// Always report full length consumed so stderr never blocks the child.
	return len(p), nil
}

func (b *boundedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// Start launches the MCP server subprocess and starts reading stdout/stderr.
func Start(ctx context.Context, cmdArgs []string) (*StdioClient, error) {
	if len(cmdArgs) == 0 {
		return nil, errors.New("empty command")
	}

	cmd := exec.CommandContext(ctx, cmdArgs[0], cmdArgs[1:]...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("stdin pipe: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("stdout pipe: %w", err)
	}
	stderrBuf := &boundedBuffer{max: maxStderrBytes}
	cmd.Stderr = stderrBuf

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start server: %w", err)
	}

	c := &StdioClient{
		cmd:        cmd,
		stdin:      stdin,
		pending:    make(map[int64]chan Response),
		stderrBuf:  stderrBuf,
		readerDone: make(chan struct{}),
		waitDone:   make(chan struct{}),
	}
	c.alive.Store(true)

	go c.readLoop(stdout)
	go c.waitLoop()

	return c, nil
}

func (c *StdioClient) waitLoop() {
	defer close(c.waitDone)
	err := c.cmd.Wait()
	c.alive.Store(false)
	c.mu.Lock()
	c.waitErr = err
	c.mu.Unlock()
}

func (c *StdioClient) readLoop(stdout io.Reader) {
	defer close(c.readerDone)
	defer func() {
		c.mu.Lock()
		c.closed = true
		for id, ch := range c.pending {
			close(ch)
			delete(c.pending, id)
		}
		c.mu.Unlock()
	}()

	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 64*1024), maxScanLineBytes)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}

		// Must be a JSON object to be valid JSON-RPC.
		var raw map[string]json.RawMessage
		if err := json.Unmarshal([]byte(line), &raw); err != nil {
			c.recordPolluted(line)
			continue
		}

		var resp Response
		if err := json.Unmarshal([]byte(line), &resp); err != nil {
			c.recordPolluted(line)
			continue
		}

		id, ok := parseID(resp.ID)
		if !ok {
			// Server-initiated notification or log object without numeric id.
			continue
		}

		c.mu.Lock()
		ch, exists := c.pending[id]
		if exists {
			delete(c.pending, id)
		}
		c.mu.Unlock()
		if exists {
			ch <- resp
			close(ch)
		}
	}
}

func (c *StdioClient) recordPolluted(line string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.polluted) < maxPollutedLines {
		c.polluted = append(c.polluted, line)
	}
}

func parseID(raw json.RawMessage) (int64, bool) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return 0, false
	}
	if id, err := strconv.ParseInt(trimmed, 10, 64); err == nil {
		return id, true
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		if id, err := strconv.ParseInt(s, 10, 64); err == nil {
			return id, true
		}
	}
	return 0, false
}

// Call sends a JSON-RPC request and waits for its matching response or timeout.
func (c *StdioClient) Call(ctx context.Context, method string, params any) (json.RawMessage, *RPCError, time.Duration, error) {
	start := time.Now()
	id := c.nextID.Add(1)

	req := Request{
		JSONRPC: JSONRPCVersion,
		ID:      id,
		Method:  method,
		Params:  params,
	}
	payload, err := json.Marshal(req)
	if err != nil {
		return nil, nil, time.Since(start), err
	}
	payload = append(payload, '\n')

	ch := make(chan Response, 1)
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil, nil, time.Since(start), ErrClosed
	}
	c.pending[id] = ch
	c.mu.Unlock()

	c.writeMu.Lock()
	_, writeErr := c.stdin.Write(payload)
	c.writeMu.Unlock()
	if writeErr != nil {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return nil, nil, time.Since(start), fmt.Errorf("write %s: %w", method, writeErr)
	}

	select {
	case resp, ok := <-ch:
		if !ok {
			// Give the exiting child a brief window to finish flushing stderr.
			select {
			case <-c.waitDone:
			case <-time.After(150 * time.Millisecond):
			}
			return nil, nil, time.Since(start), ErrClosed
		}
		return resp.Result, resp.Error, time.Since(start), nil
	case <-ctx.Done():
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return nil, nil, time.Since(start), ctx.Err()
	}
}

// Notify sends a JSON-RPC notification (no response expected).
func (c *StdioClient) Notify(method string, params any) error {
	note := Notification{
		JSONRPC: JSONRPCVersion,
		Method:  method,
		Params:  params,
	}
	payload, err := json.Marshal(note)
	if err != nil {
		return err
	}
	payload = append(payload, '\n')

	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_, err = c.stdin.Write(payload)
	return err
}

// Close closes stdin, waits up to grace for a clean exit, and kills the process if still running.
func (c *StdioClient) Close(grace time.Duration) (bool, error) {
	if grace <= 0 {
		grace = 2 * time.Second
	}

	c.writeMu.Lock()
	_ = c.stdin.Close()
	c.writeMu.Unlock()

	select {
	case <-c.waitDone:
		<-c.readerDone
		c.mu.Lock()
		err := c.waitErr
		c.mu.Unlock()
		return true, err
	case <-time.After(grace):
		if c.cmd.Process != nil {
			_ = c.cmd.Process.Kill()
		}
		<-c.waitDone
		<-c.readerDone
		c.mu.Lock()
		err := c.waitErr
		c.mu.Unlock()
		return false, err
	}
}

// PollutedStdout returns a copy of non-JSON lines captured from stdout.
func (c *StdioClient) PollutedStdout() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]string, len(c.polluted))
	copy(out, c.polluted)
	return out
}

// Stderr returns the captured stderr output.
func (c *StdioClient) Stderr() string {
	return c.stderrBuf.String()
}

// Alive reports whether the child process is still running.
func (c *StdioClient) Alive() bool {
	return c.alive.Load()
}

// Transport identifies the client transport.
func (c *StdioClient) Transport() string {
	return "stdio"
}

// ParseCommand parses either --cmd string or positional args after --.
func ParseCommand(cmdFlag string, positional []string) ([]string, error) {
	if len(positional) > 0 && strings.TrimSpace(cmdFlag) != "" {
		return nil, errors.New("specify either --cmd or positional command args after --, not both")
	}
	if len(positional) > 0 {
		return positional, nil
	}
	cmdFlag = strings.TrimSpace(cmdFlag)
	if cmdFlag == "" {
		return nil, errors.New("missing server command: pass --cmd \"...\" or -- <command> [args...]")
	}
	return splitArgs(cmdFlag)
}

func splitArgs(s string) ([]string, error) {
	var args []string
	var cur strings.Builder
	var quote rune
	inToken := false

	for i := 0; i < len(s); i++ {
		ch := rune(s[i])
		if quote != 0 {
			if ch == '\\' && quote == '"' && i+1 < len(s) {
				i++
				cur.WriteByte(s[i])
				continue
			}
			if ch == quote {
				quote = 0
				continue
			}
			cur.WriteRune(ch)
			continue
		}

		switch ch {
		case ' ', '\t', '\n', '\r':
			if inToken {
				args = append(args, cur.String())
				cur.Reset()
				inToken = false
			}
		case '"', '\'':
			quote = ch
			inToken = true
		case '\\':
			if i+1 < len(s) {
				i++
				cur.WriteByte(s[i])
				inToken = true
			}
		default:
			cur.WriteRune(ch)
			inToken = true
		}
	}

	if quote != 0 {
		return nil, fmt.Errorf("unterminated quote in command: %s", s)
	}
	if inToken {
		args = append(args, cur.String())
	}
	if len(args) == 0 {
		return nil, errors.New("empty command")
	}
	return args, nil
}
