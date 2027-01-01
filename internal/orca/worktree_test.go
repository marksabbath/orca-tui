package orca

import (
	"context"
	"testing"
)

func init() {
	// Trimmed `worktree.show` reply (Orca 1.4.313), plus fields to ignore.
	cannedResults["worktree.show"] = `{"worktree":{"id":"folder:f-1","displayName":"Pluto","path":"/Users/me/.orca/bots/pluto","branch":"","isBare":false}}`
}

func TestWorktreePathOverTheSocket(t *testing.T) {
	r, srv := newCannedReader(t)
	p, err := r.WorktreePath(context.Background(), "folder:f-1")
	if err != nil || p != "/Users/me/.orca/bots/pluto" {
		t.Fatalf("path = %q, %v", p, err)
	}
	req := srv.lastRequest()
	if req["method"] != "worktree.show" {
		t.Fatalf("method = %v", req["method"])
	}
	if params := req["params"].(map[string]any); params["worktree"] != "folder:f-1" {
		t.Fatalf("params = %v", params)
	}
}

func TestWorktreePathOverTheCLI(t *testing.T) {
	run := &fakeRunner{replies: map[string]string{
		"worktree show --worktree folder:f-1 --json": envelope(cannedResults["worktree.show"]),
	}}
	r := &CLIReader{Runner: run}
	p, err := r.WorktreePath(context.Background(), "folder:f-1")
	if err != nil || p != "/Users/me/.orca/bots/pluto" {
		t.Fatalf("path = %q, %v", p, err)
	}
}

func TestWorktreePathRefusesARelativeOrMissingPath(t *testing.T) {
	for _, reply := range []string{`{"worktree":{"path":""}}`, `{"worktree":{"path":"relative/dir"}}`, `{}`} {
		run := &fakeRunner{replies: map[string]string{"worktree show --worktree folder:f-1 --json": envelope(reply)}}
		if p, err := (&CLIReader{Runner: run}).WorktreePath(context.Background(), "folder:f-1"); err == nil {
			t.Errorf("%s: want an error, got %q", reply, p)
		}
	}
	if _, err := (&CLIReader{Runner: &fakeRunner{}}).WorktreePath(context.Background(), ""); err == nil {
		t.Error("an empty selector should fail without calling the CLI")
	}
}
