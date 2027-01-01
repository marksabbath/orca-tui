package orca

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
)

// getWorktreePath is the directory of a workspace (`worktree.show`): where
// `orca terminal create --worktree <selector>` would open its shell.
func getWorktreePath(ctx context.Context, c caller, selector string) (string, error) {
	if selector == "" {
		return "", errors.New("no workspace")
	}
	var res struct {
		Worktree struct {
			Path string `json:"path"`
		} `json:"worktree"`
	}
	if err := c.call(ctx, "worktree.show", map[string]any{"worktree": selector}, &res); err != nil {
		return "", err
	}
	p := res.Worktree.Path
	if p == "" || !filepath.IsAbs(p) {
		return "", fmt.Errorf("workspace %s has no usable path", selector)
	}
	return filepath.Clean(p), nil
}

func (r *SocketReader) WorktreePath(ctx context.Context, selector string) (string, error) {
	return getWorktreePath(ctx, r, selector)
}
func (r *CLIReader) WorktreePath(ctx context.Context, selector string) (string, error) {
	return getWorktreePath(ctx, r, selector)
}
func (f *FallbackReader) WorktreePath(ctx context.Context, selector string) (string, error) {
	return fallback(f, func() (string, error) { return f.Primary.WorktreePath(ctx, selector) },
		func() (string, error) { return f.Secondary.WorktreePath(ctx, selector) })
}
