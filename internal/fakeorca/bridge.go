package fakeorca

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// BridgeEnv names the socket a fake `orca` executable forwards its argv to
// (see Serve and RunBridge). Only tests set it.
const BridgeEnv = "FAKEORCA_CLI_SOCKET"

type bridgeRequest struct {
	Args []string `json:"args"`
}

type bridgeReply struct {
	Stdout []byte `json:"stdout"`
	Err    string `json:"err,omitempty"`
}

// Serve lets a separate process use c as its `orca` CLI: an executable
// that calls RunBridge with the returned socket sends its argv here and
// prints what c.Run answers. The calls are recorded by c as usual. The
// socket is removed when the test ends.
func (c *CLI) Serve(t testing.TB) string {
	t.Helper()
	sock := filepath.Join(c.rt.Dir, "cli.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close(); os.Remove(sock) })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go c.serveBridge(conn)
		}
	}()
	return sock
}

func (c *CLI) serveBridge(conn net.Conn) {
	defer conn.Close()
	line, err := bufio.NewReader(conn).ReadBytes('\n')
	if err != nil {
		return
	}
	var req bridgeRequest
	if err := json.Unmarshal(line, &req); err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := c.Run(ctx, req.Args...)
	rep := bridgeReply{Stdout: out}
	if err != nil {
		rep.Err = err.Error()
	}
	b, _ := json.Marshal(rep)
	conn.Write(append(b, '\n'))
}

// RunBridge is the body of a fake `orca` executable: it sends args to the
// CLI behind sock, copies the answer to stdout and returns the exit code
// (1, with the error on stderr, when the fake CLI failed the command).
func RunBridge(sock string, args []string, stdout, stderr io.Writer) int {
	conn, err := net.DialTimeout("unix", sock, 5*time.Second)
	if err != nil {
		fmt.Fprintln(stderr, "fake orca:", err)
		return 1
	}
	defer conn.Close()
	b, _ := json.Marshal(bridgeRequest{Args: args})
	if _, err := conn.Write(append(b, '\n')); err != nil {
		fmt.Fprintln(stderr, "fake orca:", err)
		return 1
	}
	line, err := bufio.NewReader(conn).ReadBytes('\n')
	if err != nil {
		fmt.Fprintln(stderr, "fake orca: no reply:", err)
		return 1
	}
	var rep bridgeReply
	if err := json.Unmarshal(line, &rep); err != nil {
		fmt.Fprintln(stderr, "fake orca:", err)
		return 1
	}
	stdout.Write(rep.Stdout)
	if rep.Err != "" {
		fmt.Fprintln(stderr, rep.Err)
		return 1
	}
	return 0
}
