package ui

import (
	tea "github.com/charmbracelet/bubbletea"

	"github.com/marksabbath/orca-tui/internal/layout"
	"github.com/marksabbath/orca-tui/internal/split"
)

func (m *Model) handleMouse(e tea.MouseMsg) tea.Cmd {
	if m.confirm != nil || m.themePicker.open || m.modelPicker.open || m.picker.open || m.help {
		return nil
	}
	switch e.Action {
	case tea.MouseActionPress:
		switch e.Button {
		case tea.MouseButtonLeft:
			return m.mousePress(e.X, e.Y)
		case tea.MouseButtonWheelUp:
			m.wheel(e.X, e.Y, -1)
		case tea.MouseButtonWheelDown:
			m.wheel(e.X, e.Y, 1)
		}
	case tea.MouseActionMotion:
		if m.selecting {
			m.selectionDrag(e.X, e.Y)
			return nil
		}
		if m.drag == dragNone {
			m.updateHover(e.X, e.Y)
			return nil
		}
		m.mouseDrag(e.X, e.Y)
	case tea.MouseActionRelease:
		if m.selecting {
			return m.selectionRelease(e.X, e.Y)
		}
		if m.drag != dragNone {
			m.mouseDrag(e.X, e.Y)
			m.drag = dragNone
			m.saveState()
		}
	}
	return nil
}

func (m *Model) mousePress(x, y int) tea.Cmd {
	if y >= m.columnsHeight() {
		return nil
	}
	if cmd, ok := m.cardClick(x, y); ok {
		return cmd
	}
	g := m.geometry()
	if b := layout.BorderAt(g, x); b != layout.BorderNone {
		m.drag, m.dragBorder = dragColumn, b
		return nil
	}
	cr := m.centerRect()
	if x >= g.CenterX && x < g.CenterX+g.CenterW {
		if d, ok := m.tree.DividerAt(cr, x, y); ok {
			m.drag, m.dragDivider = dragSplit, d
			return nil
		}
		m.copyMode.on = false
		m.sel = nil
		if leaf := m.tree.LeafAt(cr, x, y); leaf != nil {
			m.tree.FocusID(leaf.ID)
			m.selectionPress(leaf, x, y)
		}
		m.focus = layout.PaneCenter
		return nil
	}
	if g.SideW > 0 && x < g.SideW {
		m.focus = layout.PaneSidebar
		// Row 0 is the border; rows start at y=1.
		if !m.flags.SidebarCollapsed {
			idx := y - 1 + m.sideScroll
			if idx >= 0 && idx < len(m.sidebarRows()) {
				m.sideCursor = idx
			}
		}
		return nil
	}
	if g.HomeW > 0 && x >= g.HomeX {
		return m.homeClick(x, y)
	}
	return nil
}

func (m *Model) mouseDrag(x, y int) {
	switch m.drag {
	case dragColumn:
		m.cols = layout.Drag(m.cols, m.width, m.flags, m.dragBorder, x)
	case dragSplit:
		m.tree.Drag(m.dragDivider, x, y, m.centerRect())
	}
}

func (m *Model) wheel(x, y, dir int) {
	g := m.geometry()
	switch {
	case x >= g.CenterX && x < g.CenterX+g.CenterW:
		if leaf := m.tree.LeafAt(m.centerRect(), x, y); leaf != nil && leaf.Content.Kind != split.KindEmpty {
			if lt := m.locals[leaf.Content.ID]; lt != nil && leaf.Content.Kind == split.KindLocal {
				m.wheelLocal(leaf, lt, x, y, dir)
				return
			}
			m.scroll[leaf.ID] = max(0, m.scroll[leaf.ID]-dir*3)
		}
	case g.SideW > 0 && x < g.SideW:
		n := len(m.sidebarRows())
		m.sideCursor = max(0, min(n-1, m.sideCursor+dir))
	case g.HomeW > 0 && x >= g.HomeX:
		n := len(m.homeSelectable())
		m.homeCursor = max(0, min(n-1, m.homeCursor+dir))
	}
}
