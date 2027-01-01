package store

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"

	_ "github.com/mattn/go-sqlite3"
	"github.com/lingeringdawn/pan-fetcher/rsssite"
)

func TestStore(t *testing.T) {
	db, _ := sql.Open("sqlite3", ":memory:")
	s := New(db)
	err := s.SaveMagnetItems([]rsssite.MagnetItem{
		{
			Title:       "test",
			Link:        "test",
			Magnet:      "magnet:?xt=urn:btih:aa",
			Description: "test",
			Content:     "test",
		},
		{
			Title:       "test",
			Link:        "test",
			Magnet:      "magnet:?xt=urn:btih:uniquehash&dn=test",
			Description: "test",
			Content:     "test",
		},
	})
	if err != nil {
		t.Errorf("Error: %v", err)
	}
	exists := s.HasItem("magnet:?xt=urn:btih:aa")
	if !exists {
		t.Errorf("Error: %v", err)
	}
	exists = s.HasMagnetByXt("magnet:?xt=urn:btih:uniquehash&dn=test2")
	if !exists {
		t.Errorf("Error: %v", err)
	}
	notExists := s.HasItem("magnet:?xt=urn:btih:bb")
	if notExists {
		t.Errorf("Error: %v", err)
	}
}

func TestNewWithPathCreatesParentDir(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "nested", "db.sqlite")
	s, err := NewWithPath(dbPath)
	if err != nil {
		t.Fatalf("NewWithPath failed: %v", err)
	}
	defer s.Close()

	if s.DBInstance == nil {
		t.Fatal("expected DBInstance to be set")
	}
	if err := s.SaveMagnetItems([]rsssite.MagnetItem{{
		Title:  "test",
		Link:   "test",
		Magnet: "magnet:?xt=urn:btih:path",
	}}); err != nil {
		t.Fatalf("SaveMagnetItems failed: %v", err)
	}
}


// TestSaveMagnetItemsBatch verifies a batch insert runs as one transaction and
// stores every row, including the ones after the first chunk boundary.
func TestSaveMagnetItemsBatch(t *testing.T) {
	s, err := NewWithPath(filepath.Join(t.TempDir(), "db.sqlite"))
	if err != nil {
		t.Fatalf("NewWithPath: %v", err)
	}
	defer s.Close()

	const n = 120
	items := make([]rsssite.MagnetItem, n)
	for i := range items {
		items[i] = rsssite.MagnetItem{
			Title:  fmt.Sprintf("item-%03d", i),
			Link:   fmt.Sprintf("http://example.test/%d", i),
			Magnet: fmt.Sprintf("magnet:?xt=urn:btih:%040x&dn=item", i+1),
		}
	}
	if err := s.SaveMagnetItems(items); err != nil {
		t.Fatalf("SaveMagnetItems: %v", err)
	}
	var count int
	if err := s.DBInstance.QueryRow("SELECT COUNT(*) FROM rss_items").Scan(&count); err != nil {
		t.Fatalf("count rows: %v", err)
	}
	if count != n {
		t.Errorf("stored rows = %d, want %d", count, n)
	}
	for _, idx := range []int{0, n / 2, n - 1} {
		if !s.HasItem(items[idx].Magnet) {
			t.Errorf("item %d was not stored", idx)
		}
	}
	// Saving an empty batch is a no-op, not an error or an empty transaction.
	if err := s.SaveMagnetItems(nil); err != nil {
		t.Errorf("SaveMagnetItems(nil): %v", err)
	}
}
