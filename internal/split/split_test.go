package split

import "testing"

var area = Rect{X: 0, Y: 0, W: 100, H: 40}

func chat(id string) Content { return Content{Kind: KindChat, ID: id} }

func TestNewTreeHasOneFocusedLeaf(t *testing.T) {
	tr := New(chat("c1"))
	if len(tr.Leaves()) != 1 || tr.Focused().Content.ID != "c1" {
		t.Fatalf("new tree: %+v", tr.Leaves())
	}
	if r := tr.Layout(area)[tr.Focused().ID]; r != area {
		t.Fatalf("single leaf should fill area: %+v", r)
	}
}

func TestSplitSideBySideFocusesNewEmptyLeaf(t *testing.T) {
	tr := New(chat("c1"))
	first := tr.Focused().ID
	n := tr.Split(SideBySide)
	if len(tr.Leaves()) != 2 || tr.Focused() != n || n.Content.Kind != KindEmpty {
		t.Fatalf("split: leaves=%d focused=%+v", len(tr.Leaves()), tr.Focused())
	}
	rects := tr.Layout(area)
	a, b := rects[first], rects[n.ID]
	if a.W+b.W != 100 || a.H != 40 || b.X != a.W || a.W != 50 {
		t.Fatalf("side by side rects: %+v %+v", a, b)
	}
}

func TestSplitStackedDividesHeight(t *testing.T) {
	tr := New(chat("c1"))
	first := tr.Focused().ID
	n := tr.Split(Stacked)
	rects := tr.Layout(area)
	a, b := rects[first], rects[n.ID]
	if a.H+b.H != 40 || a.W != 100 || b.Y != a.H {
		t.Fatalf("stacked rects: %+v %+v", a, b)
	}
}

func TestNestedSplitsTileTheArea(t *testing.T) {
	tr := New(chat("c1"))
	tr.Split(SideBySide)
	tr.Split(Stacked)
	rects := tr.Layout(area)
	if len(rects) != 3 {
		t.Fatalf("want 3 rects, got %d", len(rects))
	}
	total := 0
	for _, r := range rects {
		total += r.W * r.H
	}
	if total != area.W*area.H {
		t.Fatalf("rects do not tile the area: %d", total)
	}
}

func TestCloseCollapsesParentAndRefusesLastLeaf(t *testing.T) {
	tr := New(chat("c1"))
	if tr.Close() {
		t.Fatal("must not close the last leaf")
	}
	first := tr.Focused().ID
	tr.Split(SideBySide)
	if !tr.Close() {
		t.Fatal("close failed")
	}
	if len(tr.Leaves()) != 1 || tr.Focused().ID != first {
		t.Fatalf("after close: %+v", tr.Leaves())
	}
	if r := tr.Layout(area)[first]; r != area {
		t.Fatalf("survivor should fill area: %+v", r)
	}
}

func TestCloseInNestedTreeKeepsOtherBranch(t *testing.T) {
	tr := New(chat("left"))
	tr.Split(SideBySide)
	tr.Focused().Content = chat("right-top")
	tr.Split(Stacked)
	tr.Focused().Content = chat("right-bottom")
	tr.Close()
	ids := []string{}
	for _, l := range tr.Leaves() {
		ids = append(ids, l.Content.ID)
	}
	if len(ids) != 2 || ids[0] != "left" || ids[1] != "right-top" || tr.Focused().Content.ID != "right-top" {
		t.Fatalf("leaves after close: %v focused=%s", ids, tr.Focused().Content.ID)
	}
}

func TestMoveFocusGeometrically(t *testing.T) {
	// +------+------+
	// |      |  B   |
	// |  A   +------+
	// |      |  C   |
	// +------+------+
	tr := New(chat("A"))
	tr.Split(SideBySide)
	tr.Focused().Content = chat("B")
	tr.Split(Stacked)
	tr.Focused().Content = chat("C")

	if !tr.MoveFocus(Up, area) || tr.Focused().Content.ID != "B" {
		t.Fatalf("up from C should reach B, at %s", tr.Focused().Content.ID)
	}
	if !tr.MoveFocus(Left, area) || tr.Focused().Content.ID != "A" {
		t.Fatalf("left from B should reach A, at %s", tr.Focused().Content.ID)
	}
	if tr.MoveFocus(Left, area) {
		t.Fatal("nothing left of A")
	}
	if !tr.MoveFocus(Right, area) || tr.Focused().Content.ID != "B" {
		t.Fatalf("right from A should reach the top-most overlapping leaf B, at %s", tr.Focused().Content.ID)
	}
	if !tr.MoveFocus(Down, area) || tr.Focused().Content.ID != "C" {
		t.Fatalf("down from B should reach C, at %s", tr.Focused().Content.ID)
	}
}

func TestResizeMovesNearestMatchingDivider(t *testing.T) {
	tr := New(chat("A"))
	a := tr.Focused().ID
	tr.Split(SideBySide)
	tr.FocusID(a)
	tr.Resize(Right, 10, area)
	if w := tr.Layout(area)[a].W; w != 60 {
		t.Fatalf("A should be 60 wide after growing right by 10, got %d", w)
	}
	tr.Resize(Left, 20, area)
	if w := tr.Layout(area)[a].W; w != 40 {
		t.Fatalf("A should be 40 wide, got %d", w)
	}
	// No stacked split exists: vertical resize is a no-op.
	tr.Resize(Down, 5, area)
	if h := tr.Layout(area)[a].H; h != 40 {
		t.Fatalf("vertical resize changed height: %d", h)
	}
}

func TestResizeClampsToMinimum(t *testing.T) {
	tr := New(chat("A"))
	a := tr.Focused().ID
	tr.Split(SideBySide)
	tr.FocusID(a)
	tr.Resize(Left, 500, area)
	if w := tr.Layout(area)[a].W; w < MinW {
		t.Fatalf("A shrank below min: %d", w)
	}
}

func TestDividerHitTestAndDrag(t *testing.T) {
	tr := New(chat("A"))
	a := tr.Focused().ID
	tr.Split(SideBySide)
	d, ok := tr.DividerAt(area, 49, 10)
	if !ok || d.Dir != SideBySide {
		t.Fatalf("x=49 should hit the vertical divider: %+v %v", d, ok)
	}
	if _, ok := tr.DividerAt(area, 20, 10); ok {
		t.Fatal("x=20 is inside A")
	}
	tr.Drag(d, 69, 10, area)
	if w := tr.Layout(area)[a].W; w != 70 {
		t.Fatalf("drag to x=69 should make A 70 wide, got %d", w)
	}
}

func TestStackedDividerHitTest(t *testing.T) {
	tr := New(chat("A"))
	tr.Split(Stacked)
	d, ok := tr.DividerAt(area, 30, 19)
	if !ok || d.Dir != Stacked {
		t.Fatalf("y=19 should hit the horizontal divider: %+v %v", d, ok)
	}
}

func TestFindLeafAt(t *testing.T) {
	tr := New(chat("A"))
	a := tr.Focused().ID
	b := tr.Split(SideBySide).ID
	if n := tr.LeafAt(area, 10, 10); n == nil || n.ID != a {
		t.Fatal("x=10 is in A")
	}
	if n := tr.LeafAt(area, 80, 10); n == nil || n.ID != b {
		t.Fatal("x=80 is in B")
	}
}
