package ui

import "container/list"

// lru is a small least-recently-used cache. Get and Put count as a use,
// Peek does not. Entries for which pinned reports true (what a visible pane
// shows) are never evicted, even when that leaves the cache over its cap.
type lru[K comparable, V any] struct {
	limit  int
	ll     *list.List // front = most recently used
	items  map[K]*list.Element
	pinned func(K) bool
}

type lruEntry[K comparable, V any] struct {
	key K
	val V
}

func newLRU[K comparable, V any](limit int) *lru[K, V] {
	return &lru[K, V]{limit: limit, ll: list.New(), items: map[K]*list.Element{}}
}

// Get returns the value and marks it as just used.
func (c *lru[K, V]) Get(k K) (V, bool) {
	if e, ok := c.items[k]; ok {
		c.ll.MoveToFront(e)
		return e.Value.(*lruEntry[K, V]).val, true
	}
	var zero V
	return zero, false
}

// Peek returns the value without marking it as used.
func (c *lru[K, V]) Peek(k K) (V, bool) {
	if e, ok := c.items[k]; ok {
		return e.Value.(*lruEntry[K, V]).val, true
	}
	var zero V
	return zero, false
}

// Put stores the value as the most recently used and trims the cache.
func (c *lru[K, V]) Put(k K, v V) {
	if e, ok := c.items[k]; ok {
		e.Value.(*lruEntry[K, V]).val = v
		c.ll.MoveToFront(e)
	} else {
		c.items[k] = c.ll.PushFront(&lruEntry[K, V]{key: k, val: v})
	}
	c.trim()
}

func (c *lru[K, V]) Delete(k K) {
	if e, ok := c.items[k]; ok {
		c.ll.Remove(e)
		delete(c.items, k)
	}
}

// DeleteFunc removes every entry for which drop reports true.
func (c *lru[K, V]) DeleteFunc(drop func(K, V) bool) {
	for e := c.ll.Front(); e != nil; {
		next := e.Next()
		en := e.Value.(*lruEntry[K, V])
		if drop(en.key, en.val) {
			c.ll.Remove(e)
			delete(c.items, en.key)
		}
		e = next
	}
}

func (c *lru[K, V]) Len() int { return c.ll.Len() }

// Keys lists the keys, most recently used first.
func (c *lru[K, V]) Keys() []K {
	out := make([]K, 0, c.ll.Len())
	for e := c.ll.Front(); e != nil; e = e.Next() {
		out = append(out, e.Value.(*lruEntry[K, V]).key)
	}
	return out
}

// trim evicts from the least recently used end, skipping pinned entries.
func (c *lru[K, V]) trim() {
	if c.limit <= 0 {
		return
	}
	for e := c.ll.Back(); e != nil && c.ll.Len() > c.limit; {
		prev := e.Prev()
		en := e.Value.(*lruEntry[K, V])
		if c.pinned == nil || !c.pinned(en.key) {
			c.ll.Remove(e)
			delete(c.items, en.key)
		}
		e = prev
	}
}
