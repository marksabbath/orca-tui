package orca

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const testToken = "secret-token-do-not-print"

// fakeServer is a minimal stand-in for the Orca runtime socket: one request
// per connection, one JSON line in, one JSON line out.
type fakeServer struct {
	t        *testing.T
	path     string
	ln       net.Listener
	mu       sync.Mutex
	requests []map[string]any
	handler  func(req map[string]any) string
}

func newFakeServer(t *testing.T, handler func(req map[string]any) string) *fakeServer {
	t.Helper()
	// Unix socket paths have a short length limit, so avoid t.TempDir() here.
	dir, err := os.MkdirTemp("/tmp", "orca-tui-test")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	path := filepath.Join(dir, "rt.sock")
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	s := &fakeServer{t: t, path: path, ln: ln, handler: handler}
	t.Cleanup(func() { ln.Close() })
	go s.serve()
	return s
}

func (s *fakeServer) serve() {
	for {
		conn, err := s.ln.Accept()
		if err != nil {
			return
		}
		go func(c net.Conn) {
			defer c.Close()
			line, err := bufio.NewReader(c).ReadString('\n')
			if err != nil {
				return
			}
			var req map[string]any
			if err := json.Unmarshal([]byte(line), &req); err != nil {
				return
			}
			s.mu.Lock()
			s.requests = append(s.requests, req)
			s.mu.Unlock()
			c.Write([]byte(s.handler(req) + "\n"))
		}(conn)
	}
}

func (s *fakeServer) lastRequest() map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.requests) == 0 {
		return nil
	}
	return s.requests[len(s.requests)-1]
}

func writeMetadata(t *testing.T, path, socket string) {
	t.Helper()
	meta := map[string]any{
		"runtimeId": "rt-1",
		"pid":       123,
		"authToken": testToken,
		"startedAt": 1,
		"transports": []map[string]any{
			{"kind": "websocket", "endpoint": "ws://127.0.0.1:1"},
			{"kind": "unix", "endpoint": socket},
		},
	}
	b, _ := json.Marshal(meta)
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func okReply(req map[string]any, result string) string {
	var buf bytes.Buffer
	if err := json.Compact(&buf, []byte(result)); err != nil {
		panic(err)
	}
	return `{"id":"` + req["id"].(string) + `","ok":true,"result":` + buf.String() + `}`
}

func TestCallSendsOneJSONLineWithTokenMethodAndParams(t *testing.T) {
	srv := newFakeServer(t, func(req map[string]any) string {
		return okReply(req, `{"runtimeId":"rt-1","graphStatus":"ready"}`)
	})
	metaPath := filepath.Join(t.TempDir(), "orca-runtime.json")
	writeMetadata(t, metaPath, srv.path)

	c := NewClient(metaPath)
	var out struct {
		RuntimeID string `json:"runtimeId"`
	}
	err := c.Call(context.Background(), "bots.chats", map[string]any{"botId": "b1"}, &out)
	if err != nil {
		t.Fatalf("Call: %v", err)
	}
	if out.RuntimeID != "rt-1" {
		t.Fatalf("result not decoded: %+v", out)
	}
	req := srv.lastRequest()
	if req["authToken"] != testToken || req["method"] != "bots.chats" {
		t.Fatalf("bad request envelope: %v", req)
	}
	if id, _ := req["id"].(string); id == "" {
		t.Fatalf("request id missing")
	}
	params, _ := req["params"].(map[string]any)
	if params["botId"] != "b1" {
		t.Fatalf("params not sent: %v", req)
	}
}

func TestCallOmitsParamsWhenNil(t *testing.T) {
	srv := newFakeServer(t, func(req map[string]any) string { return okReply(req, `{}`) })
	metaPath := filepath.Join(t.TempDir(), "orca-runtime.json")
	writeMetadata(t, metaPath, srv.path)

	if err := NewClient(metaPath).Call(context.Background(), "status.get", nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, has := srv.lastRequest()["params"]; has {
		t.Fatalf("params should be omitted: %v", srv.lastRequest())
	}
}

func TestCallReturnsRPCErrorOnOkFalse(t *testing.T) {
	srv := newFakeServer(t, func(req map[string]any) string {
		return `{"id":"x","ok":false,"error":{"code":"not_found","message":"no such bot"}}`
	})
	metaPath := filepath.Join(t.TempDir(), "orca-runtime.json")
	writeMetadata(t, metaPath, srv.path)

	err := NewClient(metaPath).Call(context.Background(), "bots.chats", nil, nil)
	var rpcErr *RPCError
	if err == nil || !asRPCError(err, &rpcErr) {
		t.Fatalf("want RPCError, got %v", err)
	}
	if rpcErr.Message != "no such bot" || rpcErr.Code != "not_found" {
		t.Fatalf("bad rpc error: %+v", rpcErr)
	}
}

func TestCallRereadsMetadataWhenConnectionFails(t *testing.T) {
	srv := newFakeServer(t, func(req map[string]any) string { return okReply(req, `{}`) })
	metaPath := filepath.Join(t.TempDir(), "orca-runtime.json")
	writeMetadata(t, metaPath, "/tmp/orca-tui-does-not-exist.sock")

	c := NewClient(metaPath)
	if err := c.Call(context.Background(), "status.get", nil, nil); err == nil {
		t.Fatal("expected failure against a dead socket")
	}
	// The app restarted with a new socket: the next call must pick it up.
	writeMetadata(t, metaPath, srv.path)
	if err := c.Call(context.Background(), "status.get", nil, nil); err != nil {
		t.Fatalf("client did not re-read metadata: %v", err)
	}
}

func TestErrorsNeverContainTheToken(t *testing.T) {
	metaPath := filepath.Join(t.TempDir(), "orca-runtime.json")
	writeMetadata(t, metaPath, "/tmp/orca-tui-does-not-exist.sock")
	err := NewClient(metaPath).Call(context.Background(), "status.get", nil, nil)
	if err == nil || strings.Contains(err.Error(), testToken) {
		t.Fatalf("error leaked token or was nil: %v", err)
	}
}

func TestCallTimesOutOnSilentServer(t *testing.T) {
	srv := newFakeServer(t, func(req map[string]any) string {
		time.Sleep(2 * time.Second)
		return okReply(req, `{}`)
	})
	metaPath := filepath.Join(t.TempDir(), "orca-runtime.json")
	writeMetadata(t, metaPath, srv.path)
	c := NewClient(metaPath)
	c.Timeout = 100 * time.Millisecond
	start := time.Now()
	if err := c.Call(context.Background(), "status.get", nil, nil); err == nil {
		t.Fatal("expected timeout")
	}
	if time.Since(start) > time.Second {
		t.Fatal("timeout not enforced")
	}
}

func TestCallRefusesAReplyLargerThanTheLimit(t *testing.T) {
	big := strings.Repeat("x", 4096)
	srv := newFakeServer(t, func(req map[string]any) string {
		return okReply(req, `{"text":"`+big+`"}`)
	})
	metaPath := filepath.Join(t.TempDir(), "orca-runtime.json")
	writeMetadata(t, metaPath, srv.path)

	c := NewClient(metaPath)
	c.MaxReply = 1024
	err := c.Call(context.Background(), "agent.read", nil, &struct{}{})
	if err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Fatalf("want a size error, got %v", err)
	}
	if strings.Contains(err.Error(), testToken) {
		t.Fatal("error leaks the token")
	}
	if IsRPCError(err) {
		t.Fatal("an oversized reply is a transport problem, not a runtime rejection")
	}

	// Within the limit the same reply decodes.
	c.MaxReply = 1 << 20
	var out struct {
		Text string `json:"text"`
	}
	if err := c.Call(context.Background(), "agent.read", nil, &out); err != nil || len(out.Text) != len(big) {
		t.Fatalf("within the limit: %v (%d bytes)", err, len(out.Text))
	}
}

func TestDefaultReplyLimitIsGenerous(t *testing.T) {
	if NewClient("x").maxReply() < 16<<20 {
		t.Fatal("the default reply limit should allow long chats")
	}
}
