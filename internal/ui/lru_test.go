package ui

import (
	"fmt"
	"testing"
)

func TestLRUEvictsTheLeastRecentlyUsed(t *testing.T) {
	c := newLRU[string, int](3)
	c.Put("a", 1)
	c.Put("b", 2)
	c.Put("c", 3)
	if _, ok := c.Get("a"); !ok { // a is now the most recent
		t.Fatal("a missing")
	}
	c.Put("d", 4) // evicts b
	if _, ok := c.Peek("b"); ok {
		t.Fatal("b should have been evicted")
	}
	for _, k := range []string{"a", "c", "d"} {
		if _, ok := c.Peek(k); !ok {
			t.Fatalf("%s evicted", k)
		}
	}
	if c.Len() != 3 {
		t.Fatalf("len %d", c.Len())
	}
}

func TestLRUPeekDoesNotRefresh(t *testing.T) {
	c := newLRU[string, int](2)
	c.Put("a", 1)
	c.Put("b", 2)
	c.Peek("a")
	c.Put("c", 3)
	if _, ok := c.Peek("a"); ok {
		t.Fatal("Peek must not count as a use")
	}
}

func TestLRUNeverEvictsPinned(t *testing.T) {
	c := newLRU[string, int](2)
	pinned := map[string]bool{"a": true, "b": true, "c": true}
	c.pinned = func(k string) bool { return pinned[k] }
	c.Put("a", 1)
	c.Put("b", 2)
	c.Put("c", 3)
	if c.Len() != 3 {
		t.Fatalf("pinned entries must survive past the cap, len %d", c.Len())
	}
	// Once unpinned, the next write trims back to the cap, oldest first.
	pinned = map[string]bool{"c": true}
	c.Put("d", 4)
	if c.Len() != 2 {
		t.Fatalf("len %d", c.Len())
	}
	if _, ok := c.Peek("c"); !ok {
		t.Fatal("pinned c evicted")
	}
	if _, ok := c.Peek("d"); !ok {
		t.Fatal("newest d evicted")
	}
}

func TestLRUDeleteFuncAndKeys(t *testing.T) {
	c := newLRU[string, int](10)
	for i := range 6 {
		c.Put(fmt.Sprint(i), i)
	}
	c.DeleteFunc(func(k string, v int) bool { return v%2 == 0 })
	if got := fmt.Sprint(c.Keys()); got != "[5 3 1]" {
		t.Fatalf("keys (newest first) %s", got)
	}
	c.Delete("3")
	if c.Len() != 2 {
		t.Fatalf("len %d", c.Len())
	}
}
