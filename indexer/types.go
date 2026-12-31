// Package indexer holds the shared search-result model used by the Web UI.
//
// It previously contained a full Cardigann YAML search engine for built-in
// indexers. That engine has been removed: all searching now goes through
// Jackett, which owns indexer definitions and their maintenance. What remains
// here are the display types the UI and the search cache are built around, so
// that results from Jackett have a single stable representation.
package indexer

import (
	"sort"
	"strings"
	"time"
)

// SearchResult is a unified search result shown in the UI and cached to disk.
type SearchResult struct {
	Title       string    `json:"title"`
	MagnetURL   string    `json:"magnet_url"`
	TorrentURL  string    `json:"torrent_url,omitempty"`
	Size        int64     `json:"size"`
	SizeFmt     string    `json:"-"` // pre-formatted size string for display
	DateFmt     string    `json:"-"` // pre-formatted date string for display
	Seeders     int       `json:"seeders"`
	Leechers    int       `json:"leechers"`
	PublishDate time.Time `json:"publish_date"`
	Category    string    `json:"category"`
	IndexerID   string    `json:"indexer_id"`
	IndexerName string    `json:"indexer_name"`
	InfoHash    string    `json:"info_hash,omitempty"`
	PageURL     string    `json:"page_url,omitempty"`
	Group       string    `json:"group,omitempty"` // fansub group from first [...] tag
}

// IndexerInfo is the runtime info for an activated indexer, as rendered by the
// indexer management page and the search filter list.
type IndexerInfo struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Type      string `json:"type"`
	Language  string `json:"language"`
	SiteLink  string `json:"site_link"`
	Enabled   bool   `json:"enabled"`
	Healthy   bool   `json:"healthy"`
	HasLogin  bool   `json:"has_login"`
	LastError string `json:"last_error,omitempty"`
	LastTest  string `json:"last_test,omitempty"`
	Source    string `json:"source,omitempty"` // "local" or "jackett"

	// Passive upstream status from the last query made against this indexer
	// (search, subscription feed or the manual test button).
	Status        string `json:"status,omitempty"` // ok / slow / failed / unknown
	LastSuccess   string `json:"last_success,omitempty"`
	LastLatencyMs int64  `json:"last_latency_ms,omitempty"`
}

// SearchAllErrors bundles search results with any per-source error messages.
//
// With Jackett as the only backend there is normally at most one entry in
// Errors, but the shape is kept so the UI can keep rendering a list of failures
// without special-casing a single backend.
type SearchAllErrors struct {
	Results []SearchResult
	Errors  map[string]string // source name → error message
}

// SortResults orders results in place by the given key.
//
// Supported keys are "size", "date" and anything else (treated as "seeds").
// The seeders sort falls back to publish date so that equally-seeded results
// stay in a deterministic, newest-first order.
//
// This is the original descending-only helper, kept for callers that predate
// direction-aware sorting. New code should use SortResultsDir.
func SortResults(results []SearchResult, sortBy string) {
	sort.Slice(results, func(i, j int) bool {
		switch sortBy {
		case "size":
			return results[i].Size > results[j].Size
		case "date":
			return results[i].PublishDate.After(results[j].PublishDate)
		default: // "seeds"
			if results[i].Seeders != results[j].Seeders {
				return results[i].Seeders > results[j].Seeders
			}
			return results[i].PublishDate.After(results[j].PublishDate)
		}
	})
}

// IsSortField reports whether field names a sortable search column.
func IsSortField(field string) bool {
	switch strings.ToLower(strings.TrimSpace(field)) {
	case "name", "size", "seeds", "date", "indexer":
		return true
	}
	return false
}

// SortResultsDir orders results in place by field in the given direction.
//
// field is one of "name", "size", "seeds", "date", "indexer". An empty or
// unknown field means "no sort" and leaves results untouched — the caller
// passes the original merge order in that state. dir is "asc" or "desc";
// anything else is treated as descending.
//
// Ties keep their incoming order (stable sort), so cycling a column back to
// "no sort" and sorting again does not shuffle equally-ranked results.
func SortResultsDir(results []SearchResult, field, dir string) {
	field = strings.ToLower(strings.TrimSpace(field))
	if !IsSortField(field) {
		return
	}
	asc := strings.EqualFold(strings.TrimSpace(dir), "asc")
	sort.SliceStable(results, func(i, j int) bool {
		a, b := results[i], results[j]
		var cmp int
		switch field {
		case "size":
			cmp = compareInt64(a.Size, b.Size)
		case "date":
			cmp = compareTime(a.PublishDate, b.PublishDate)
		case "seeds":
			cmp = compareInt64(int64(a.Seeders), int64(b.Seeders))
		case "name":
			cmp = strings.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title))
		case "indexer":
			cmp = strings.Compare(strings.ToLower(a.IndexerName), strings.ToLower(b.IndexerName))
			if cmp == 0 {
				// Within one indexer keep a deterministic order too.
				cmp = compareInt64(int64(a.Seeders), int64(b.Seeders))
			}
		}
		if cmp == 0 {
			return false // stable: keep the incoming order for ties
		}
		if asc {
			return cmp < 0
		}
		return cmp > 0
	})
}

func compareInt64(a, b int64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

func compareTime(a, b time.Time) int {
	switch {
	case a.Before(b):
		return -1
	case a.After(b):
		return 1
	}
	return 0
}
