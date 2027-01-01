package layout

import "testing"

func sum(g Geometry) int { return g.SideW + g.CenterW + g.HomeW }

func TestComputeUsesPreferredWidthsAndFillsTotal(t *testing.T) {
	g := Compute(160, Columns{Sidebar: 28, Home: 36}, Flags{})
	if g.SideW != 28 || g.HomeW != 36 || g.CenterW != 96 || sum(g) != 160 {
		t.Fatalf("geometry: %+v", g)
	}
	if g.CenterX != 28 || g.HomeX != 124 {
		t.Fatalf("offsets: %+v", g)
	}
}

func TestComputeDefaultsWhenZero(t *testing.T) {
	g := Compute(160, Columns{}, Flags{})
	if g.SideW != DefaultSidebar || g.HomeW != DefaultHome {
		t.Fatalf("defaults not applied: %+v", g)
	}
}

func TestZoomGivesEverythingToCenter(t *testing.T) {
	g := Compute(120, Columns{Sidebar: 28, Home: 36}, Flags{Zoom: true})
	if g.SideW != 0 || g.HomeW != 0 || g.CenterW != 120 || g.CenterX != 0 {
		t.Fatalf("zoom: %+v", g)
	}
}

func TestCollapsedSidebarIsARail(t *testing.T) {
	g := Compute(120, Columns{Sidebar: 28, Home: 36}, Flags{SidebarCollapsed: true})
	if g.SideW != RailWidth || sum(g) != 120 {
		t.Fatalf("rail: %+v", g)
	}
}

func TestMinWidthsAreEnforced(t *testing.T) {
	g := Compute(160, Columns{Sidebar: 2, Home: 3}, Flags{})
	if g.SideW != MinSidebar || g.HomeW != MinHome {
		t.Fatalf("mins: %+v", g)
	}
	g = Compute(160, Columns{Sidebar: 100, Home: 100}, Flags{})
	if g.CenterW < MinCenter || sum(g) != 160 {
		t.Fatalf("center starved: %+v", g)
	}
}

func TestNarrowTerminalDropsHomeThenSidebar(t *testing.T) {
	g := Compute(MinSidebar+MinCenter+5, Columns{Sidebar: 28, Home: 36}, Flags{})
	if g.HomeW != 0 || g.SideW < MinSidebar || sum(g) != MinSidebar+MinCenter+5 {
		t.Fatalf("narrow: %+v", g)
	}
	g = Compute(MinCenter+2, Columns{Sidebar: 28, Home: 36}, Flags{})
	if g.HomeW != 0 || g.SideW != 0 || g.CenterW != MinCenter+2 {
		t.Fatalf("very narrow: %+v", g)
	}
}

func TestBorderHitTest(t *testing.T) {
	g := Compute(160, Columns{Sidebar: 28, Home: 36}, Flags{})
	for _, x := range []int{27, 28} {
		if BorderAt(g, x) != BorderLeft {
			t.Errorf("x=%d should hit the left border", x)
		}
	}
	for _, x := range []int{123, 124} {
		if BorderAt(g, x) != BorderRight {
			t.Errorf("x=%d should hit the right border", x)
		}
	}
	if BorderAt(g, 60) != BorderNone {
		t.Error("center is not a border")
	}
	zoomed := Compute(160, Columns{}, Flags{Zoom: true})
	if BorderAt(zoomed, 0) != BorderNone {
		t.Error("no borders while zoomed")
	}
}

func TestDragMovesTheRightColumnAndClamps(t *testing.T) {
	c := Columns{Sidebar: 28, Home: 36}
	c = Drag(c, 160, Flags{}, BorderLeft, 40)
	if c.Sidebar != 41 {
		t.Fatalf("left drag: %+v", c)
	}
	c = Drag(c, 160, Flags{}, BorderRight, 100)
	if c.Home != 60 {
		t.Fatalf("right drag: %+v", c)
	}
	c = Drag(c, 160, Flags{}, BorderLeft, 1)
	if c.Sidebar != MinSidebar {
		t.Fatalf("left drag must clamp to min: %+v", c)
	}
	c = Drag(c, 160, Flags{}, BorderRight, 10)
	if 160-c.Sidebar-c.Home < MinCenter {
		t.Fatalf("right drag must keep center min: %+v", c)
	}
}

func TestGrowFocusedPane(t *testing.T) {
	c := Columns{Sidebar: 28, Home: 36}
	if got := Grow(c, 160, Flags{}, PaneSidebar, 4); got.Sidebar != 32 || got.Home != 36 {
		t.Fatalf("grow sidebar: %+v", got)
	}
	if got := Grow(c, 160, Flags{}, PaneHome, -4); got.Home != 32 {
		t.Fatalf("shrink home: %+v", got)
	}
	got := Grow(c, 160, Flags{}, PaneCenter, 4)
	if got.Home != 32 || got.Sidebar != 28 {
		t.Fatalf("grow center takes from home first: %+v", got)
	}
	got = Grow(Columns{Sidebar: 28, Home: MinHome}, 160, Flags{}, PaneCenter, 4)
	if got.Sidebar != 24 || got.Home != MinHome {
		t.Fatalf("grow center takes from sidebar when home is at min: %+v", got)
	}
	got = Grow(c, 160, Flags{}, PaneCenter, -4)
	if got.Home != 40 {
		t.Fatalf("shrink center gives to home: %+v", got)
	}
}

func TestResetRestoresDefaults(t *testing.T) {
	if got := Reset(); got.Sidebar != DefaultSidebar || got.Home != DefaultHome {
		t.Fatalf("reset: %+v", got)
	}
}
