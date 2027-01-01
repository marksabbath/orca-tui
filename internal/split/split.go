// Package split is the tmux-like split tree of the center area. Leaves show
// a bot chat, an Orca terminal, or nothing yet. All geometry is pure so it
// can be tested without a terminal.
package split

import "math"

// Minimum leaf size in cells.
const (
	MinW = 12
	MinH = 4
)

// Dir is how a split arranges its two children.
type Dir int

const (
	// Stacked puts children top/bottom (tmux `prefix "`).
	Stacked Dir = iota
	// SideBySide puts children left/right (tmux `prefix %`).
	SideBySide
)

// Direction is a focus/resize direction.
type Direction int

const (
	Left Direction = iota
	Right
	Up
	Down
)

// Kind is what a leaf shows.
type Kind int

const (
	KindEmpty Kind = iota
	KindChat
	KindTerminal
	KindWorker // a worker's output, read-only
	KindLocal  // a local terminal (the user's shell on a PTY), by ui id
)

// Content describes a leaf.
type Content struct {
	Kind  Kind
	ID    string // chat session id or terminal handle
	BotID string // owning bot, for chats
	Title string
}

// Rect is a cell rectangle.
type Rect struct{ X, Y, W, H int }

func (r Rect) contains(x, y int) bool {
	return x >= r.X && x < r.X+r.W && y >= r.Y && y < r.Y+r.H
}

// Node is a leaf (A == nil) or a split with children A (left/top) and B.
type Node struct {
	ID      int
	Content Content
	Dir     Dir
	Ratio   float64 // share of A
	A, B    *Node
	parent  *Node
}

// IsLeaf reports whether n is a leaf.
func (n *Node) IsLeaf() bool { return n.A == nil }

// Tree is the split tree plus the focused leaf.
type Tree struct {
	Root   *Node
	focus  *Node
	nextID int
}

// New returns a tree with one leaf.
func New(c Content) *Tree {
	t := &Tree{}
	t.Root = t.newLeaf(c)
	t.focus = t.Root
	return t
}

func (t *Tree) newLeaf(c Content) *Node {
	t.nextID++
	return &Node{ID: t.nextID, Content: c}
}

// Focused returns the focused leaf.
func (t *Tree) Focused() *Node { return t.focus }

// FocusID focuses the leaf with the given id; it reports success.
func (t *Tree) FocusID(id int) bool {
	for _, l := range t.Leaves() {
		if l.ID == id {
			t.focus = l
			return true
		}
	}
	return false
}

// Leaves returns leaves in visual order (left/top first).
func (t *Tree) Leaves() []*Node {
	var out []*Node
	var walk func(n *Node)
	walk = func(n *Node) {
		if n == nil {
			return
		}
		if n.IsLeaf() {
			out = append(out, n)
			return
		}
		walk(n.A)
		walk(n.B)
	}
	walk(t.Root)
	return out
}

// Split turns the focused leaf into a split; the old content goes to A and
// a new empty leaf (returned and focused) to B.
func (t *Tree) Split(d Dir) *Node {
	f := t.focus
	old := t.newLeaf(f.Content)
	nw := t.newLeaf(Content{})
	// f becomes the split node in place, so its parent link stays valid.
	keepID := f.ID
	old.ID, f.ID = keepID, old.ID
	f.Content = Content{}
	f.Dir, f.Ratio, f.A, f.B = d, 0.5, old, nw
	old.parent, nw.parent = f, f
	t.focus = nw
	return nw
}

// Close removes the focused leaf; its sibling takes the parent's place.
// The last leaf cannot be closed.
func (t *Tree) Close() bool {
	f := t.focus
	p := f.parent
	if p == nil {
		return false
	}
	sib := p.A
	if sib == f {
		sib = p.B
	}
	// Replace p with sib in p's parent.
	sib.parent = p.parent
	switch {
	case p.parent == nil:
		t.Root = sib
	case p.parent.A == p:
		p.parent.A = sib
	default:
		p.parent.B = sib
	}
	t.focus = firstLeaf(sib)
	return true
}

func firstLeaf(n *Node) *Node {
	for !n.IsLeaf() {
		n = n.A
	}
	return n
}

// splitRects divides r for a split node.
func splitRects(n *Node, r Rect) (Rect, Rect) {
	if n.Dir == SideBySide {
		aw := share(r.W, n.Ratio, MinW)
		return Rect{r.X, r.Y, aw, r.H}, Rect{r.X + aw, r.Y, r.W - aw, r.H}
	}
	ah := share(r.H, n.Ratio, MinH)
	return Rect{r.X, r.Y, r.W, ah}, Rect{r.X, r.Y + ah, r.W, r.H - ah}
}

func share(total int, ratio float64, minSize int) int {
	a := int(math.Round(float64(total) * ratio))
	if total >= 2*minSize {
		a = max(minSize, min(a, total-minSize))
	}
	return max(0, min(a, total))
}

// Layout returns each leaf's rectangle within r.
func (t *Tree) Layout(r Rect) map[int]Rect {
	out := map[int]Rect{}
	var walk func(n *Node, r Rect)
	walk = func(n *Node, r Rect) {
		if n.IsLeaf() {
			out[n.ID] = r
			return
		}
		a, b := splitRects(n, r)
		walk(n.A, a)
		walk(n.B, b)
	}
	walk(t.Root, r)
	return out
}

// LeafAt returns the leaf under (x, y).
func (t *Tree) LeafAt(r Rect, x, y int) *Node {
	rects := t.Layout(r)
	for _, l := range t.Leaves() {
		if rects[l.ID].contains(x, y) {
			return l
		}
	}
	return nil
}

// MoveFocus moves focus to the adjacent leaf in direction d; it picks the
// neighbour with the largest shared edge (ties: top/left-most).
func (t *Tree) MoveFocus(d Direction, r Rect) bool {
	rects := t.Layout(r)
	cur := rects[t.focus.ID]
	var best *Node
	bestOverlap := 0
	for _, l := range t.Leaves() {
		if l == t.focus {
			continue
		}
		c := rects[l.ID]
		var adjacent bool
		var overlap int
		switch d {
		case Left:
			adjacent, overlap = c.X+c.W == cur.X, overlapLen(c.Y, c.H, cur.Y, cur.H)
		case Right:
			adjacent, overlap = cur.X+cur.W == c.X, overlapLen(c.Y, c.H, cur.Y, cur.H)
		case Up:
			adjacent, overlap = c.Y+c.H == cur.Y, overlapLen(c.X, c.W, cur.X, cur.W)
		case Down:
			adjacent, overlap = cur.Y+cur.H == c.Y, overlapLen(c.X, c.W, cur.X, cur.W)
		}
		if adjacent && overlap > bestOverlap {
			best, bestOverlap = l, overlap
		}
	}
	if best == nil {
		return false
	}
	t.focus = best
	return true
}

func overlapLen(a, al, b, bl int) int {
	return max(0, min(a+al, b+bl)-max(a, b))
}

// nodeRect finds the rectangle of any node.
func (t *Tree) nodeRect(target *Node, r Rect) (Rect, bool) {
	var found Rect
	ok := false
	var walk func(n *Node, r Rect)
	walk = func(n *Node, r Rect) {
		if ok {
			return
		}
		if n == target {
			found, ok = r, true
			return
		}
		if n.IsLeaf() {
			return
		}
		a, b := splitRects(n, r)
		walk(n.A, a)
		walk(n.B, b)
	}
	walk(t.Root, r)
	return found, ok
}

// Resize moves the divider of the focused leaf's nearest ancestor split on
// the matching axis by cells (Right/Down move it right/down).
func (t *Tree) Resize(d Direction, cells int, r Rect) {
	want := SideBySide
	if d == Up || d == Down {
		want = Stacked
	}
	n := t.focus.parent
	for n != nil && n.Dir != want {
		n = n.parent
	}
	if n == nil {
		return
	}
	nr, _ := t.nodeRect(n, r)
	a, _ := splitRects(n, nr)
	delta := cells
	if d == Left || d == Up {
		delta = -cells
	}
	if want == SideBySide {
		setRatio(n, a.W+delta, nr.W, MinW)
	} else {
		setRatio(n, a.H+delta, nr.H, MinH)
	}
}

func setRatio(n *Node, aSize, total, minSize int) {
	if total <= 0 {
		return
	}
	if total >= 2*minSize {
		aSize = max(minSize, min(aSize, total-minSize))
	}
	n.Ratio = float64(aSize) / float64(total)
}

// Divider is a draggable boundary between the children of a split.
type Divider struct {
	Node *Node
	Dir  Dir
}

// DividerAt reports the divider under (x, y), preferring the deepest split.
// A divider is two cells wide: the last cell of A and the first of B.
func (t *Tree) DividerAt(r Rect, x, y int) (Divider, bool) {
	var hit Divider
	ok := false
	var walk func(n *Node, r Rect)
	walk = func(n *Node, r Rect) {
		if n.IsLeaf() || !r.contains(x, y) {
			return
		}
		a, b := splitRects(n, r)
		if n.Dir == SideBySide && (x == a.X+a.W-1 || x == b.X) {
			hit, ok = Divider{n, n.Dir}, true
		}
		if n.Dir == Stacked && (y == a.Y+a.H-1 || y == b.Y) {
			hit, ok = Divider{n, n.Dir}, true
		}
		walk(n.A, a)
		walk(n.B, b)
	}
	walk(t.Root, r)
	return hit, ok
}

// Drag moves a divider so that A ends at the mouse position.
func (t *Tree) Drag(d Divider, x, y int, r Rect) {
	nr, ok := t.nodeRect(d.Node, r)
	if !ok {
		return
	}
	if d.Dir == SideBySide {
		setRatio(d.Node, x-nr.X+1, nr.W, MinW)
	} else {
		setRatio(d.Node, y-nr.Y+1, nr.H, MinH)
	}
}
