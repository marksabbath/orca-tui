// Package orca isolates every detail of talking to the Orca runtime: the
// metadata file, the Unix-socket JSON protocol, typed response structs, the
// `orca ... --json` CLI fallback for reads, and the CLI-backed writer.
package orca

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"time"
)

// DefaultMetadataPath is where Orca publishes its runtime endpoints.
func DefaultMetadataPath() string { return filepath.Join(UserDataDir(), "orca-runtime.json") }

// UserDataDir is the Orca app's data directory, which holds the runtime
// metadata and the usage readings.
func UserDataDir() string {
	home, _ := os.UserHomeDir()
	return userDataDir(runtime.GOOS, os.Getenv, home)
}

// userDataDir resolves it as the Orca CLI does (getDefaultUserDataPath in
// src/cli/runtime/profile/metadata.ts): ORCA_USER_DATA_PATH, else
// Electron's userData directory for the platform.
func userDataDir(goos string, getenv func(string) string, home string) string {
	if p := getenv("ORCA_USER_DATA_PATH"); p != "" {
		return p
	}
	if goos == "darwin" {
		return filepath.Join(home, "Library", "Application Support", "orca")
	}
	cfg := getenv("XDG_CONFIG_HOME")
	if cfg == "" {
		cfg = filepath.Join(home, ".config")
	}
	return filepath.Join(cfg, "orca")
}

// Transport is one endpoint the runtime listens on.
type Transport struct {
	Kind     string `json:"kind"`
	Endpoint string `json:"endpoint"`
}

// Metadata mirrors orca-runtime.json. The token is unexported from String()
// paths on purpose: never format a Metadata value into logs.
type Metadata struct {
	RuntimeID  string      `json:"runtimeId"`
	PID        int         `json:"pid"`
	Transports []Transport `json:"transports"`
	AuthToken  string      `json:"authToken"`
}

// LoadMetadata reads and parses the runtime metadata file.
func LoadMetadata(path string) (Metadata, error) {
	var m Metadata
	if err := checkPrivate(path); err != nil {
		return m, err
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return m, fmt.Errorf("read runtime metadata: %w", err)
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return m, fmt.Errorf("parse runtime metadata: %w", err)
	}
	return m, nil
}

// checkPrivate refuses a metadata file that another user owns or could
// have written: it names the socket the auth token is sent to, so a planted
// file would hand the token to someone else's listener.
func checkPrivate(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("read runtime metadata: %w", err)
	}
	if info.Mode().Perm()&0o022 != 0 {
		return fmt.Errorf("runtime metadata %s is writable by other users; refusing to use it", path)
	}
	if st, ok := info.Sys().(*syscall.Stat_t); ok && int(st.Uid) != os.Getuid() {
		return fmt.Errorf("runtime metadata %s belongs to another user; refusing to use it", path)
	}
	return nil
}

// UnixEndpoint returns the path of the runtime's Unix socket.
func (m Metadata) UnixEndpoint() (string, error) {
	for _, t := range m.Transports {
		if t.Kind == "unix" && t.Endpoint != "" {
			return t.Endpoint, nil
		}
	}
	return "", errors.New("runtime metadata has no unix transport")
}

// RPCError is an `ok:false` reply from the runtime.
type RPCError struct {
	Method  string
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *RPCError) Error() string {
	if e.Code != "" {
		return fmt.Sprintf("%s: %s (%s)", e.Method, e.Message, e.Code)
	}
	return fmt.Sprintf("%s: %s", e.Method, e.Message)
}

func asRPCError(err error, target **RPCError) bool { return errors.As(err, target) }

// IsRPCError reports whether err came from the runtime rejecting a request
// (as opposed to a transport or parse failure).
func IsRPCError(err error) bool {
	var e *RPCError
	return errors.As(err, &e)
}

// Client speaks the runtime's line-delimited JSON protocol, one connection
// per request. It caches the metadata and re-reads it after a transport
// failure, since Orca may have restarted with a new socket and token.
type Client struct {
	MetadataPath string
	Timeout      time.Duration
	// MaxReply caps one reply line in bytes (DefaultMaxReply when 0). A
	// runtime that never sends the newline cannot make the TUI buffer
	// without limit.
	MaxReply int

	mu   sync.Mutex
	meta *Metadata
}

// DefaultMaxReply is generous: a 60-entry agent.read with long tool output
// is a few MiB at most.
const DefaultMaxReply = 32 << 20

func (c *Client) maxReply() int {
	if c.MaxReply > 0 {
		return c.MaxReply
	}
	return DefaultMaxReply
}

// NewClient returns a client reading endpoints from metadataPath.
func NewClient(metadataPath string) *Client {
	return &Client{MetadataPath: metadataPath, Timeout: 5 * time.Second}
}

type request struct {
	ID        string `json:"id"`
	AuthToken string `json:"authToken"`
	Method    string `json:"method"`
	Params    any    `json:"params,omitempty"`
}

type response struct {
	ID     string          `json:"id"`
	OK     bool            `json:"ok"`
	Result json.RawMessage `json:"result"`
	Error  *RPCError       `json:"error"`
}

func (c *Client) metadata(reload bool) (Metadata, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.meta == nil || reload {
		m, err := LoadMetadata(c.MetadataPath)
		if err != nil {
			c.meta = nil
			return Metadata{}, err
		}
		c.meta = &m
	}
	return *c.meta, nil
}

func (c *Client) forget() {
	c.mu.Lock()
	c.meta = nil
	c.mu.Unlock()
}

// Call performs one request and decodes `result` into out (which may be nil).
func (c *Client) Call(ctx context.Context, method string, params any, out any) error {
	raw, err := c.roundTrip(ctx, method, params, false)
	if err != nil && !IsRPCError(err) {
		// Transport failure: the runtime may have restarted. Retry once with
		// freshly read metadata.
		raw, err = c.roundTrip(ctx, method, params, true)
	}
	if err != nil {
		if !IsRPCError(err) {
			c.forget()
		}
		return err
	}
	return decodeResult(method, raw, out)
}

func decodeResult(method string, raw json.RawMessage, out any) error {
	if out == nil || len(raw) == 0 {
		return nil
	}
	clean, err := sanitizeJSON(raw)
	if err != nil {
		return fmt.Errorf("%s: decode result: %w", method, err)
	}
	if err := json.Unmarshal(clean, out); err != nil {
		return fmt.Errorf("%s: decode result: %w", method, err)
	}
	return nil
}

func (c *Client) roundTrip(ctx context.Context, method string, params any, reload bool) (json.RawMessage, error) {
	meta, err := c.metadata(reload)
	if err != nil {
		return nil, err
	}
	endpoint, err := meta.UnixEndpoint()
	if err != nil {
		return nil, err
	}
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var d net.Dialer
	conn, err := d.DialContext(ctx, "unix", endpoint)
	if err != nil {
		return nil, fmt.Errorf("%s: connect to runtime: %w", method, err)
	}
	defer conn.Close()
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}

	line, err := json.Marshal(request{ID: newID(), AuthToken: meta.AuthToken, Method: method, Params: params})
	if err != nil {
		return nil, fmt.Errorf("%s: encode request: %w", method, err)
	}
	if _, err := conn.Write(append(line, '\n')); err != nil {
		return nil, fmt.Errorf("%s: write request: %w", method, err)
	}
	reply, err := readLine(conn, c.maxReply())
	if err != nil {
		return nil, fmt.Errorf("%s: read reply: %w", method, err)
	}
	return parseEnvelope(method, reply)
}

// errReplyTooLarge marks a reply line past the client's limit.
var errReplyTooLarge = errors.New("reply too large")

func byteSize(n int) string {
	if n >= 1<<20 {
		return fmt.Sprintf("%d MiB", n>>20)
	}
	return fmt.Sprintf("%d bytes", n)
}

// readLine reads one newline-terminated line of at most limit bytes. A
// reply cut short by EOF is still returned (the envelope parse decides).
func readLine(r io.Reader, limit int) ([]byte, error) {
	br := bufio.NewReaderSize(io.LimitReader(r, int64(limit)+1), 64*1024)
	var line []byte
	for {
		chunk, err := br.ReadSlice('\n')
		line = append(line, chunk...)
		if len(line) > limit {
			return nil, fmt.Errorf("%w: larger than %s", errReplyTooLarge, byteSize(limit))
		}
		switch {
		case err == nil:
			return line, nil
		case errors.Is(err, bufio.ErrBufferFull):
			continue
		case len(line) > 0 && errors.Is(err, io.EOF):
			return line, nil
		default:
			return nil, err
		}
	}
}

// parseEnvelope decodes a `{id, ok, result|error}` envelope. The CLI's
// `--json` output uses the same envelope, so both readers share it.
func parseEnvelope(method string, b []byte) (json.RawMessage, error) {
	var r response
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, fmt.Errorf("%s: parse reply: %w", method, err)
	}
	if !r.OK {
		e := r.Error
		if e == nil {
			e = &RPCError{Message: "request failed"}
		}
		e.Method = method
		// The message can echo text from anyone (a title, a name): it is
		// printed in the status line and on stderr, so clean it here.
		e.Message, e.Code = CleanText(e.Message), CleanText(e.Code)
		return nil, e
	}
	return r.Result, nil
}

func newID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
