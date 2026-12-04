package fakeresend

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"sync"
)

// Collection is an in-memory store of objects keyed by id, in insertion
// order. Every method locks, as Terraform creates resources in parallel.
type Collection[T any] struct {
	mu    sync.Mutex
	order []string
	items map[string]T
	// prepare copies a value before it is stored and stamps it with its id.
	prepare func(id string, v T) T
	// clone copies a stored value before it is returned.
	clone func(T) T
}

// NewCollection returns an empty collection of value types, stored and
// returned as given. Server.Collection instead deep-copies JSON-shaped maps
// and sets their "id".
func NewCollection[T any]() *Collection[T] {
	return &Collection[T]{
		items:   map[string]T{},
		prepare: func(_ string, v T) T { return v },
		clone:   func(v T) T { return v },
	}
}

func newMapCollection() *Collection[map[string]any] {
	return &Collection[map[string]any]{
		items: map[string]map[string]any{},
		prepare: func(id string, v map[string]any) map[string]any {
			v = cloneMap(v)
			if v == nil {
				v = map[string]any{}
			}
			v["id"] = id
			return v
		},
		clone: cloneMap,
	}
}

// Create stores v under a new UUIDv4 id and returns the id. In map
// collections the stored copy's "id" is set to it.
func (c *Collection[T]) Create(v T) string {
	id := NewID()
	c.Put(id, v)
	return id
}

// Get returns the object with the given id.
func (c *Collection[T]) Get(id string) (T, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.items[id]
	if !ok {
		var zero T
		return zero, false
	}
	return c.clone(v), true
}

// Put stores v under id, replacing in place or appending a new id, so
// handlers can choose ids. In map collections the copy's "id" is set.
func (c *Collection[T]) Put(id string, v T) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.items[id]; !ok {
		c.order = append(c.order, id)
	}
	c.items[id] = c.prepare(id, v)
}

// Delete removes the object with the given id and reports whether it existed.
func (c *Collection[T]) Delete(id string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.items[id]; !ok {
		return false
	}
	delete(c.items, id)
	for i, o := range c.order {
		if o == id {
			c.order = append(c.order[:i:i], c.order[i+1:]...)
			break
		}
	}
	return true
}

// List returns copies of every object in insertion order.
func (c *Collection[T]) List() []T {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]T, 0, len(c.order))
	for _, id := range c.order {
		out = append(out, c.clone(c.items[id]))
	}
	return out
}

// Find returns the first object, in insertion order, for which match is true.
// match sees copies, so it cannot change stored objects.
func (c *Collection[T]) Find(match func(T) bool) (id string, v T, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, id := range c.order {
		if v := c.clone(c.items[id]); match(v) {
			return id, v, true
		}
	}
	var zero T
	return "", zero, false
}

// NewID returns a random UUIDv4 string, the format Resend uses for ids.
func NewID() string {
	var b [16]byte
	_, _ = rand.Read(b[:]) // crypto/rand.Read never fails.
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// cloneMap deep-copies a JSON-shaped map; immutable scalars are shared.
//
// Handlers must store only map[string]any, []any, []map[string]any,
// []string, strings, numbers, booleans and nil. cloneValue panics on anything
// else rather than share it with the store.
func cloneMap(m map[string]any) map[string]any {
	if m == nil {
		return nil
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = cloneValue(v)
	}
	return out
}

// cloneValue deep-copies one JSON-shaped value; see cloneMap for the types
// handlers may store.
func cloneValue(v any) any {
	switch v := v.(type) {
	case map[string]any:
		return cloneMap(v)
	case []any:
		out := make([]any, len(v))
		for i, e := range v {
			out[i] = cloneValue(e)
		}
		return out
	case []map[string]any:
		out := make([]map[string]any, len(v))
		for i, e := range v {
			out[i] = cloneMap(e)
		}
		return out
	case []string:
		return append([]string(nil), v...)
	case nil, string, bool, json.Number,
		int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64,
		float32, float64:
		return v
	default:
		panic(fmt.Sprintf("fakeresend: cannot store a %T; use JSON-shaped values (see cloneMap)", v))
	}
}
