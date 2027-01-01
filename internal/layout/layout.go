// Package layout is the pure math of the three columns (bots sidebar,
// center, home): widths, min sizes, border hit-testing and resizing.
package layout

// Width limits in terminal cells.
const (
	DefaultSidebar = 28
	DefaultHome    = 38
	MinSidebar     = 16
	MinHome        = 24
	MinCenter      = 30
	RailWidth      = 5
)

// Pane identifies a top-level column.
type Pane int

const (
	PaneSidebar Pane = iota
	PaneCenter
	PaneHome
)

// Columns are the user's preferred side widths; zero means default.
type Columns struct {
	Sidebar int
	Home    int
}

// Flags alter the layout.
type Flags struct {
	Zoom             bool
	SidebarCollapsed bool
}

// Geometry is the resolved column placement for a given total width.
type Geometry struct {
	SideX, SideW     int
	CenterX, CenterW int
	HomeX, HomeW     int
}

// Reset returns the default columns.
func Reset() Columns { return Columns{Sidebar: DefaultSidebar, Home: DefaultHome} }

func (c Columns) withDefaults() Columns {
	if c.Sidebar <= 0 {
		c.Sidebar = DefaultSidebar
	}
	if c.Home <= 0 {
		c.Home = DefaultHome
	}
	return c
}

func clamp(v, lo, hi int) int {
	if hi < lo {
		hi = lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// Compute resolves column widths. The center always keeps MinCenter; when
// space runs out, home shrinks to its min, then the sidebar, then home is
// hidden, then the sidebar.
func Compute(total int, c Columns, f Flags) Geometry {
	if total < 0 {
		total = 0
	}
	if f.Zoom {
		return Geometry{CenterW: total}
	}
	c = c.withDefaults()
	side := clamp(c.Sidebar, MinSidebar, c.Sidebar)
	minSide := MinSidebar
	if f.SidebarCollapsed {
		side, minSide = RailWidth, RailWidth
	}
	home := clamp(c.Home, MinHome, c.Home)
	avail := total - MinCenter

	if side+home > avail {
		home = clamp(avail-side, MinHome, home)
	}
	if side+home > avail {
		side = clamp(avail-home, minSide, side)
	}
	if side+home > avail {
		home = 0
		side = clamp(c.Sidebar, minSide, avail)
		if f.SidebarCollapsed {
			side = RailWidth
		}
	}
	if side > avail {
		side = 0
	}
	g := Geometry{SideW: side, HomeW: home}
	g.CenterX = side
	g.CenterW = total - side - home
	g.HomeX = g.CenterX + g.CenterW
	return g
}

// Border identifies a draggable column boundary.
type Border int

const (
	BorderNone Border = iota
	BorderLeft
	BorderRight
)

// BorderAt reports which boundary column x is on. Each boundary is two
// cells wide (the right edge of one pane and the left edge of the next).
func BorderAt(g Geometry, x int) Border {
	if g.SideW > 0 && g.CenterW > 0 && (x == g.SideW-1 || x == g.SideW) {
		return BorderLeft
	}
	if g.HomeW > 0 && (x == g.HomeX-1 || x == g.HomeX) {
		return BorderRight
	}
	return BorderNone
}

// clampColumns keeps both sides within their mins and the center ≥ MinCenter.
func clampColumns(c Columns, total int, f Flags) Columns {
	c = c.withDefaults()
	side := c.Sidebar
	if f.SidebarCollapsed {
		side = RailWidth
	}
	c.Home = clamp(c.Home, MinHome, total-MinCenter-side)
	if !f.SidebarCollapsed {
		c.Sidebar = clamp(c.Sidebar, MinSidebar, total-MinCenter-c.Home)
	}
	return c
}

// Drag moves a boundary to column x (the mouse position).
func Drag(c Columns, total int, f Flags, b Border, x int) Columns {
	c = c.withDefaults()
	switch b {
	case BorderLeft:
		if f.SidebarCollapsed {
			return c
		}
		c.Sidebar = clamp(x+1, MinSidebar, total-MinCenter-c.Home)
	case BorderRight:
		side := c.Sidebar
		if f.SidebarCollapsed {
			side = RailWidth
		}
		c.Home = clamp(total-x, MinHome, total-MinCenter-side)
	}
	return c
}

// Grow grows (delta > 0) or shrinks the given pane, tmux-style. Growing the
// center takes from home first, then from the sidebar.
func Grow(c Columns, total int, f Flags, p Pane, delta int) Columns {
	c = clampColumns(c, total, f)
	switch p {
	case PaneSidebar:
		if !f.SidebarCollapsed {
			c.Sidebar += delta
		}
	case PaneHome:
		c.Home += delta
	case PaneCenter:
		if delta < 0 {
			c.Home -= delta
			break
		}
		fromHome := min(delta, c.Home-MinHome)
		c.Home -= fromHome
		if rest := delta - fromHome; rest > 0 && !f.SidebarCollapsed {
			c.Sidebar -= min(rest, c.Sidebar-MinSidebar)
		}
	}
	return clampColumns(c, total, f)
}
