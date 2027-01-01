package media

import (
	"fmt"
	"testing"
	"time"
)

func TestTMDBCacheIsBoundedAndExpires(t *testing.T) {
	c := &tmdbResultCache{}
	for i := 0; i < tmdbCacheMaxSize+50; i++ {
		c.store(fmt.Sprintf("key-%d", i), &TMDBResult{TMDBID: i})
	}
	c.mu.Lock()
	n := len(c.entries)
	c.mu.Unlock()
	if n > tmdbCacheMaxSize {
		t.Fatalf("cache grew to %d entries, want <= %d", n, tmdbCacheMaxSize)
	}

	c.mu.Lock()
	c.entries["expired"] = tmdbCacheEntry{result: &TMDBResult{TMDBID: 9}, expires: time.Now().Add(-time.Second)}
	c.mu.Unlock()
	if _, ok := c.load("expired"); ok {
		t.Error("expired cache entry was returned")
	}
	c.mu.Lock()
	_, stillThere := c.entries["expired"]
	c.mu.Unlock()
	if stillThere {
		t.Error("expired cache entry should be evicted on access")
	}
}
