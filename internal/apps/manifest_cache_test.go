package apps

import (
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
)

func TestManifestCacheLRU(t *testing.T) {
	var cache manifestCache
	first, second := uuid.New(), uuid.New()
	if _, ok := cache.get(first); ok {
		t.Fatal("empty cache hit")
	}
	cache.put(first, manifest{Name: "first"})
	cache.put(second, manifest{Name: "second"})
	for range manifestCacheEntries - 2 {
		cache.put(uuid.New(), manifest{})
	}
	if got, ok := cache.get(first); !ok || got.Name != "first" {
		t.Fatal("first entry missing")
	}
	cache.put(uuid.New(), manifest{})
	if _, ok := cache.get(second); ok {
		t.Fatal("least recently used entry was not evicted")
	}
	if _, ok := cache.get(first); !ok {
		t.Fatal("recently used entry was evicted")
	}
	cache.put(first, manifest{Name: "replacement"})
	if got, ok := cache.get(first); !ok || got.Name != "replacement" {
		t.Fatal("replacement missing")
	}
	if cache.lru.Len() != manifestCacheEntries || len(cache.entries) != manifestCacheEntries {
		t.Fatal("cache exceeded its entry limit")
	}
}

func TestManifestCacheByteBudget(t *testing.T) {
	var cache manifestCache
	first, second, oversized := uuid.New(), uuid.New(), uuid.New()
	m := manifest{Name: strings.Repeat("x", manifestCacheBytes/2)}
	cache.put(first, m)
	cache.put(second, m)
	if _, ok := cache.get(first); ok {
		t.Fatal("byte budget did not evict oldest entry")
	}
	if _, ok := cache.get(second); !ok {
		t.Fatal("new entry missing")
	}
	cache.put(oversized, manifest{Name: strings.Repeat("x", manifestCacheBytes)})
	if _, ok := cache.get(oversized); ok {
		t.Fatal("oversized manifest was cached")
	}
	if cache.weight > manifestCacheBytes {
		t.Fatal("cache exceeded its byte budget")
	}
}

func TestManifestCacheConcurrent(t *testing.T) {
	var cache manifestCache
	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			id := uuid.New()
			for range 32 {
				cache.put(id, manifest{Name: "app"})
				if got, ok := cache.get(id); !ok || got.Name != "app" {
					t.Error("concurrent cache entry missing")
				}
			}
		})
	}
	wg.Wait()
}
