package apps

import (
	"container/list"
	"sync"

	"github.com/google/uuid"
)

const (
	manifestCacheEntries = 128
	manifestCacheBytes   = 8 << 20
)

type cachedManifest struct {
	id     uuid.UUID
	value  manifest
	weight int
}

type manifestCache struct {
	mu      sync.Mutex
	entries map[uuid.UUID]*list.Element
	lru     list.List
	weight  int
}

func (c *manifestCache) get(id uuid.UUID) (manifest, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[id]
	if !ok {
		return manifest{}, false
	}
	c.lru.MoveToFront(e)
	return e.Value.(cachedManifest).value, true
}

func (c *manifestCache) put(id uuid.UUID, m manifest) {
	// Count retained strings and tool-slice capacity, not the compressed ZIP.
	weight := 64 + len(m.Name) + len(m.Entry) + cap(m.Tools)*32
	for _, tool := range m.Tools {
		weight += len(tool.Server) + len(tool.Tool)
	}
	if weight > manifestCacheBytes {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = make(map[uuid.UUID]*list.Element)
	}
	if e, ok := c.entries[id]; ok {
		c.weight -= e.Value.(cachedManifest).weight
		c.lru.Remove(e)
	}
	c.entries[id] = c.lru.PushFront(cachedManifest{id: id, value: m, weight: weight})
	c.weight += weight
	for c.lru.Len() > manifestCacheEntries || c.weight > manifestCacheBytes {
		e := c.lru.Back()
		entry := e.Value.(cachedManifest)
		c.weight -= entry.weight
		delete(c.entries, entry.id)
		c.lru.Remove(e)
	}
}
