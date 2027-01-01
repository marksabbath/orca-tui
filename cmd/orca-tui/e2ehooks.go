//go:build e2ehooks

// Crash triggers for the end-to-end tests of the binary (internal/e2e).
// This file is only compiled with -tags e2ehooks: release builds have no
// way to make the program panic on purpose.
package main

import (
	"os"
	"runtime/debug"

	tea "github.com/charmbracelet/bubbletea"
)

// PanicEnv picks what F12 does in a test build: "update" panics inside
// Update (Bubble Tea recovers it), "background" panics in a goroutine of
// our own that reports to the crash guard, as a local terminal's would.
const panicEnv = "ORCA_TUI_E2E_PANIC"

func init() {
	wrapModel = func(m tea.Model, report func(any, []byte)) tea.Model {
		mode := os.Getenv(panicEnv)
		if mode == "" {
			return m
		}
		return crashModel{Model: m, mode: mode, report: report}
	}
}

type crashModel struct {
	tea.Model
	mode   string
	report func(any, []byte)
}

func (c crashModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if k, ok := msg.(tea.KeyMsg); ok && k.String() == "f12" {
		switch c.mode {
		case "update":
			panic("e2e: panic inside Update")
		case "background":
			go func() {
				defer func() {
					if v := recover(); v != nil {
						c.report(v, debug.Stack())
					}
				}()
				panic("e2e: panic in a background goroutine")
			}()
			return c, nil
		}
	}
	m, cmd := c.Model.Update(msg)
	c.Model = m
	return c, cmd
}
